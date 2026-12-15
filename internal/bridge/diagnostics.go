package bridge

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// Opt-in timings are local to this listener. A sample never contains
// model IDs, URLs, prompts, error strings or any other caller-provided label.
const timingWindowSize = 64

type timingKey struct{}
type timingGroup struct {
	client, protocol          string
	cold, attachments, stream bool
}
type requestTiming struct {
	group                    timingGroup
	started, catalog, routed time.Time
	firstSent, sent, headers time.Time
	event, visible, terminal time.Time
	attempts                 int
	failed                   bool
	pdfCount, pdfHits        int
	pdfRender                time.Duration
}

func requestTimings(ctx context.Context) *requestTiming {
	trace, _ := ctx.Value(timingKey{}).(*requestTiming)
	return trace
}

func timingCatalog(ctx context.Context) {
	if trace := requestTimings(ctx); trace != nil {
		trace.catalog = time.Now()
	}
}

func timingCold(ctx context.Context) {
	if trace := requestTimings(ctx); trace != nil {
		trace.group.cold = true
	}
}

func timingRoute(ctx context.Context, body object) {
	if trace := requestTimings(ctx); trace != nil {
		trace.routed = time.Now()
		trace.group.attachments = hasTimingAttachment(body)
	}
}

// Only inspect content-bearing protocol fields. Never scan the contents
// of strings, arbitrary tool arguments, metadata or schema examples.
func hasTimingAttachment(value any) bool {
	switch v := value.(type) {
	case []any:
		for _, item := range v {
			if hasTimingAttachment(item) {
				return true
			}
		}
	case object:
		switch v["type"] {
		case "tool_use", "function_call":
			return false
		case "image", "document", "file", "image_url", "input_image", "input_file", "image_generation_call":
			return true
		}
		if v["inlineData"] != nil || v["fileData"] != nil {
			return true
		}
		for _, k := range [...]string{"input", "messages", "contents", "parts", "content", "output", "functionResponse"} {
			if v[k] != nil && hasTimingAttachment(v[k]) {
				return true
			}
		}
	}
	return false
}

func timingHandler(client string, next http.Handler) http.Handler {
	if os.Getenv("KOBASHI_TIMINGS") != "1" {
		return next
	}
	stats := &timingStats{windows: make(map[timingGroup]*timingWindow)}
	return stats.handler(client, next, func(line string) { log.Print(line) })
}

func (stats *timingStats) handler(client string, next http.Handler, emit func(string)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || strings.HasSuffix(r.URL.Path, ":countTokens") {
			next.ServeHTTP(w, r)
			return
		}
		label := client
		if client == "claude" && strings.HasPrefix(r.URL.Path, "/claude-desktop/") {
			label = "claude-desktop"
		}
		if client == "antigravity" && strings.HasPrefix(r.UserAgent(), "GeminiCLI-tui/"+geminiCLIReviewedVersion+"/") {
			label = "gemini-cli"
		}
		trace := &requestTiming{started: time.Now(), group: timingGroup{client: label, protocol: "unrouted"}}
		writer := &timingWriter{ResponseWriter: w, trace: trace}
		returned := false
		defer func() {
			if trace.catalog.IsZero() {
				return
			}
			result := "ok"
			switch {
			case r.Context().Err() != nil:
				result = "cancelled"
			case !returned:
				result = "aborted"
			case writer.status >= 500 || trace.failed:
				result = "failed"
			case writer.status >= 400:
				result = "rejected"
			case trace.group.stream && trace.terminal.IsZero():
				result = "no_terminal"
			}
			emit(stats.record(trace, time.Now(), result))
		}()
		next.ServeHTTP(writer, r.WithContext(context.WithValue(r.Context(), timingKey{}, trace)))
		returned = true
	})
}

// Only time actual inference POSTs after route selection. Credential refresh,
// model discovery and background probes aren't attempts at this request.
func timedUpstream(client *http.Client, r *http.Request) (*http.Response, error) {
	trace := requestTimings(r.Context())
	if trace == nil || trace.routed.IsZero() || r.Method != "POST" || r.URL.Host != "api.githubcopilot.com" {
		return client.Do(r)
	}
	switch strings.TrimPrefix(r.URL.Path, "/v1") {
	case "/responses":
		trace.group.protocol = "responses"
	case "/chat/completions":
		trace.group.protocol = "chat"
	case "/messages":
		trace.group.protocol = "messages"
	default:
		return client.Do(r)
	}
	trace.sent = time.Now()
	if trace.firstSent.IsZero() {
		trace.firstSent = trace.sent
	}
	trace.attempts++
	trace.headers = time.Time{}
	response, err := client.Do(r)
	if err != nil {
		return response, err
	}
	trace.headers = time.Now()
	if response.StatusCode == http.StatusOK && strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "text/event-stream") {
		trace.group.stream = true
		response.Body = &timingBody{ReadCloser: response.Body, trace: trace}
	}
	return response, nil
}

type timingBody struct {
	io.ReadCloser
	trace  *requestTiming
	frames timingFrames
}

func (b *timingBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 && b.trace.terminal.IsZero() {
		b.frames.observe(p[:n], b.trace, true)
	}
	return n, err
}

type timingWriter struct {
	http.ResponseWriter
	trace  *requestTiming
	frames timingFrames
	status int
}

func (w *timingWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *timingWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
func (w *timingWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *timingWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	if err != nil {
		w.trace.failed = true
	}
	if n > 0 && w.trace.group.stream {
		w.frames.observe(p[:n], w.trace, false)
	}
	return n, err
}

// Observe bytes already read/written, never fetching any ahead of the relay.
// Oversized observations are skipped. No event data survives the request.
type timingFrames struct {
	data        []byte
	lineContent bool
	oversized   bool
}

func (f *timingFrames) observe(p []byte, t *requestTiming, upstream bool) {
	for len(p) > 0 {
		pos := bytes.IndexByte(p, '\n')
		count := len(p)
		if pos >= 0 {
			count = pos + 1
		}
		part := p[:count]
		p = p[count:]
		if !f.oversized {
			remaining := (64 << 10) - len(f.data)
			f.data = append(f.data, part[:min(remaining, len(part))]...)
			f.oversized = len(part) > remaining
		}
		f.lineContent = f.lineContent || len(bytes.Trim(part, "\r\n")) > 0
		if pos < 0 {
			return
		}
		if f.lineContent {
			f.lineContent = false
			continue
		}
		if f.oversized {
			// A large Responses final snapshot often repeats the full reply.
			// Its explicit event header is sufficient to timestamp completion.
			if head, _, ok := bytes.Cut(f.data, []byte("\n")); ok && bytes.HasPrefix(head, []byte("event:")) {
				t.markEvent(strings.TrimSpace(string(head[len("event:"):])), nil, false, upstream)
			}
		} else if timingFrameNeeded(f.data, t, upstream) {
			frame := sseEvent{lines: strings.Split(strings.ReplaceAll(string(f.data), "\r\n", "\n"), "\n")}
			t.observe(frame, upstream)
		}
		clear(f.data)
		f.data = f.data[:0]
		f.oversized = false
	}
}

// After the first event, avoid decoding the bulk of the answer again.
func timingFrameNeeded(data []byte, t *requestTiming, upstream bool) bool {
	if (upstream && t.event.IsZero()) || (!upstream && t.visible.IsZero()) {
		return true
	}
	for _, marker := range [...]string{"error", "response.failed", "response.cancelled", "[DONE]", "message_stop", "response.completed", "response.incomplete"} {
		if bytes.Contains(data, []byte(marker)) {
			return true
		}
	}
	return false
}

func (t *requestTiming) observe(frame sseEvent, upstream bool) {
	payload, name := frame.payload()
	if payload == "" {
		return
	}
	marker := strings.TrimSpace(payload) == "[DONE]"
	var event object
	if !marker {
		event, _ = frame.data()
		if event == nil {
			return
		}
		if typ := str(event["type"]); typ != "" && name != "error" {
			name = typ
		}
	}
	t.markEvent(name, event, marker, upstream)
}

func (t *requestTiming) markEvent(name string, event object, marker, upstream bool) {
	failed := name == "error" || name == "response.failed" || name == "response.cancelled" || event["error"] != nil
	t.failed = t.failed || failed
	now := time.Now()
	if upstream {
		if !marker && t.event.IsZero() {
			t.event = now
		}
		if t.terminal.IsZero() && (marker || failed || name == "message_stop" || name == "response.completed" || name == "response.incomplete") {
			t.terminal = now
		}
	} else if t.visible.IsZero() && visibleOutput(name, event) {
		t.visible = now
	}
}

func visibleOutput(name string, event object) bool {
	switch name {
	case "response.output_text.delta", "response.refusal.delta":
		return str(event["delta"]) != ""
	case "response.output_item.added", "response.output_item.done":
		item := obj(event["item"])
		return item["type"] == "function_call" || item["type"] == "custom_tool_call" || item["type"] == "web_search_call"
	case "content_block_start":
		block := obj(event["content_block"])
		return block["type"] == "tool_use" || block["type"] == "server_tool_use" || (block["type"] == "text" && str(block["text"]) != "")
	case "content_block_delta":
		delta := obj(event["delta"])
		return delta["type"] == "text_delta" && str(delta["text"]) != ""
	}
	for _, choice := range arr(event["choices"]) {
		delta := obj(obj(choice)["delta"])
		if str(delta["content"]) != "" || str(delta["refusal"]) != "" {
			return true
		}
		for _, call := range arr(delta["tool_calls"]) {
			if str(nested(call, "function", "name")) != "" {
				return true
			}
		}
	}
	for _, candidate := range arr(event["candidates"]) {
		for _, p := range arr(nested(candidate, "content", "parts")) {
			part := obj(p)
			if part["thought"] != true && (str(part["text"]) != "" || part["functionCall"] != nil) {
				return true
			}
		}
	}
	return false
}

var timingStages = [...]string{"ingress", "catalog_route", "prepare", "retry", "headers", "first_event", "first_visible", "finish", "total", "pdf_wait_render"}

type timingSample [len(timingStages)]time.Duration
type timingWindow struct {
	samples     [timingWindowSize]timingSample
	next, count int
}
type timingStats struct {
	mu      sync.Mutex
	windows map[timingGroup]*timingWindow
}

func timedInterval(start, end time.Time) time.Duration {
	if start.IsZero() || end.IsZero() {
		return -1
	}
	return end.Sub(start)
}

func (stats *timingStats) record(t *requestTiming, end time.Time, result string) string {
	routed := t.routed
	if routed.IsZero() {
		routed = end
	}
	pdf := -time.Nanosecond
	if t.pdfCount > 0 {
		pdf = t.pdfRender
	}
	sample := timingSample{
		timedInterval(t.started, t.catalog), timedInterval(t.catalog, routed),
		timedInterval(t.routed, t.firstSent), timedInterval(t.firstSent, t.sent),
		timedInterval(t.sent, t.headers), timedInterval(t.headers, t.event),
		timedInterval(t.event, t.visible), timedInterval(t.terminal, end), timedInterval(t.started, end), pdf,
	}
	group := t.group
	stats.mu.Lock()
	window := stats.windows[group]
	if window == nil {
		window = &timingWindow{}
		stats.windows[group] = window
	}
	window.samples[window.next] = sample
	window.next = (window.next + 1) % timingWindowSize
	window.count = min(window.count+1, timingWindowSize)
	snapshot := *window
	stats.mu.Unlock()
	var line strings.Builder
	fmt.Fprintf(&line, "timings client=%s upstream=%s cold=%t attachments=%t stream=%t result=%s attempts=%d pdf=%d pdf_hits=%d window=%d ms(p50/p95)", group.client, group.protocol, group.cold, group.attachments, group.stream, result, t.attempts, t.pdfCount, t.pdfHits, snapshot.count)
	var values [timingWindowSize]time.Duration
	for i, stage := range timingStages {
		n := 0
		for _, row := range snapshot.samples[:snapshot.count] {
			if row[i] >= 0 {
				values[n] = row[i]
				n++
			}
		}
		if n == 0 {
			continue
		}
		slices.Sort(values[:n])
		fmt.Fprintf(&line, " %s=%.2f/%.2f", stage, float64(values[(n-1)/2])/float64(time.Millisecond), float64(values[(n*95+99)/100-1])/float64(time.Millisecond))
	}
	return line.String()
}
