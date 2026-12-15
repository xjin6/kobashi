package bridge

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTimingsOptInAtListenerStartup(t *testing.T) {
	for _, value := range []string{"", "0", "true", "1"} {
		t.Setenv("KOBASHI_TIMINGS", value)
		enabled := false
		handler := timingHandler("codex", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			enabled = requestTimings(r.Context()) != nil
			w.WriteHeader(204)
		}))
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/responses", nil))
		if enabled != (value == "1") {
			t.Fatalf("timings flag %q enabled=%t", value, enabled)
		}
	}
}

func TestTimingHandlerMeasuresRealGatewayWithoutContent(t *testing.T) {
	const private = "synthetic-sensitive-content"
	calls := 0
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path == "/models" {
			return response(200, object{"data": []any{serviceTestModel("gemini-4-neon", "Google", "/chat/completions")}}), nil
		}
		if r.URL.Path != "/chat/completions" {
			t.Fatalf("unexpected mock request %q", r.URL.Path)
		}
		stream := ": ping\r\n\r\ndata: {\"choices\":[{\"delta\":{\"reasoning_text\":\"thinking\"}}]}\r\n\r\n" +
			"data: {\"choices\":[{\"delta\":{\"content\":\"" + private + "\"}}]}\n\n" + chatFinishFrame + chatUsageFrame + chatDoneFrame
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(oneByteReader{strings.NewReader(stream)})}, nil
	})
	prepareServiceApp(a, nil)
	stats := &timingStats{windows: map[timingGroup]*timingWindow{}}
	var lines []string
	handler := stats.handler("claude", http.HandlerFunc(a.claudeGateway), func(line string) { lines = append(lines, line) })
	body := object{"model": claudePickerID(serviceTestModel("gemini-4-neon", "Google", "/chat/completions")), "stream": true, "messages": []any{object{"role": "user", "content": []any{object{"type": "text", "text": private}, object{"type": "image", "source": object{"type": "base64", "media_type": "image/png", "data": "AA=="}}}}}}
	for i := 0; i < 2; i++ {
		r := httptest.NewRequest("POST", "/v1/messages?private="+private, strings.NewReader(string(jsonBytes(body))))
		r.Header.Set("User-Agent", private)
		r.Header.Set("Authorization", "Bearer "+private)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), private) || !w.Flushed || len(lines) != i+1 {
			t.Fatal("timings changed response or missed request", w.Code, w.Body.String(), lines)
		}
		line := lines[i]
		for _, field := range []string{"client=claude ", "upstream=chat ", "attachments=true ", "stream=true ", "attempts=1 ", "result=ok ", "catalog_route=", "prepare=", "headers=", "first_event=", "first_visible=", "finish=", "total="} {
			if !strings.Contains(line, field) {
				t.Fatalf("missing %q in %q", field, line)
			}
		}
		for _, token := range []string{private, "gemini", "https://", "Authorization", "AA==", "thinking", "/v1/messages"} {
			if strings.Contains(line, token) {
				t.Fatal("timing exposed private or variable data", line)
			}
		}
		if strings.Contains(line, "cold=true") != (i == 0) {
			t.Fatal("wrong cold/ready group", line)
		}
	}
	if calls != 3 || len(stats.windows) != 2 {
		t.Fatal("unexpected inference count or grouping", calls, len(stats.windows))
	}
}

func TestTimingWindowIsBoundedAndSkipsAbsentStages(t *testing.T) {
	stats := &timingStats{windows: map[timingGroup]*timingWindow{}}
	start := time.Now()
	trace := &requestTiming{started: start, catalog: start, routed: start, group: timingGroup{client: "codex", protocol: "responses"}}
	var line string
	for i := 1; i <= 68; i++ {
		line = stats.record(trace, start.Add(time.Duration(i)*time.Millisecond), "ok")
	}
	if !strings.Contains(line, "window=64 ") || !strings.Contains(line, "total=36.00/65.00") || strings.Contains(line, "first_event=") {
		t.Fatal(line)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 16 {
				stats.record(trace, start.Add(time.Millisecond), "ok")
			}
		})
	}
	wg.Wait()
	if len(stats.windows) != 1 || stats.windows[trace.group].count != timingWindowSize {
		t.Fatal("unbounded timing history")
	}
}

func TestTimingFramesSplitAndOversized(t *testing.T) {
	var frames timingFrames
	trace := &requestTiming{}
	frames.observe([]byte("data: "+strings.Repeat("x", 70<<10)+"\r\n\r\n: ping\n\n"), trace, true)
	if !trace.event.IsZero() || len(frames.data) != 0 {
		t.Fatal("oversized event wasn't skipped")
	}
	large := &requestTiming{}
	frames.observe([]byte("event: response.completed\r\ndata: {\"output\":\""+strings.Repeat("x", 70<<10)+"\"}\r\n\r\n"), large, true)
	if large.terminal.IsZero() || large.failed {
		t.Fatal("large named terminal was missed")
	}
	for _, b := range []byte("data: {\"choices\":[]}\r\n\r\n") {
		frames.observe([]byte{b}, trace, true)
	}
	if trace.event.IsZero() {
		t.Fatal("first event lost across split CRLF")
	}
	frames.observe([]byte("event: response.reasoning_summary_text.delta\ndata: {\"delta\":\"hi\"}\n\n"), trace, false)
	if !trace.visible.IsZero() {
		t.Fatal("reasoning counted as visible text")
	}
	frames.observe([]byte("event: response.output_item.added\ndata: {\"item\":{\"type\":\"function_call\"}}\n\n"), trace, false)
	frames.observe([]byte("event: error\ndata: {\"message\":\"mock\"}\n\n"), trace, true)
	if trace.visible.IsZero() || trace.terminal.IsZero() || !trace.failed {
		t.Fatal("tool or error not detected")
	}
}

func TestTimingAttachmentScopeAndRetry(t *testing.T) {
	for _, v := range []object{
		{"input": []any{object{"type": "function_call_output", "output": []any{object{"type": "input_file"}}}}},
		{"contents": []any{object{"parts": []any{object{"functionResponse": object{"parts": []any{object{"inlineData": object{}}}}}}}}},
	} {
		if !hasTimingAttachment(v) {
			t.Fatal("tool attachment not detected")
		}
	}
	if hasTimingAttachment(object{"messages": []any{object{"content": []any{object{"type": "tool_use", "input": object{"type": "image"}}}}}}) {
		t.Fatal("tool argument interpreted as media")
	}
	trace := &requestTiming{}
	ctx := context.WithValue(t.Context(), timingKey{}, trace)
	timingCatalog(ctx)
	timingRoute(ctx, object{})
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) { return response(200, object{}), nil })}
	for _, path := range []string{"/models", "/chat/completions", "/v1/responses"} {
		r, err := http.NewRequestWithContext(ctx, "POST", "https://api.githubcopilot.com"+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := timedUpstream(client, r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	if trace.attempts != 2 || trace.group.protocol != "responses" || trace.sent.Before(trace.firstSent) {
		t.Fatal("catalog counted or retry timing lost", trace)
	}
}
