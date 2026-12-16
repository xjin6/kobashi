package bridge

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

type gatewayError struct {
	Status                   int
	Message, Parameter, Code string
}

func (e *gatewayError) Error() string { return e.Message }
func gatewayFailure(status int, message string) error {
	return &gatewayError{Status: status, Message: message}
}
func validGatewayToken(header, key string) bool {
	if key == "" {
		return false
	}
	parts := regexp.MustCompile(`(?i)^Bearer ([^\s]+)$`).FindStringSubmatch(header)
	return len(parts) == 2 && subtle.ConstantTimeCompare([]byte(parts[1]), []byte(key)) == 1
}
func validClaudeToken(r *http.Request, key string) bool {
	if validGatewayToken(r.Header.Get("Authorization"), key) {
		return true
	}
	return key != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("x-api-key")), []byte(key)) == 1
}

func (a *App) claudeSessionCheck() func() bool {
	a.mu.RLock()
	gen, token, enabled := a.accountGeneration, a.state.Token, a.activeLocked("claude")
	a.mu.RUnlock()
	return func() bool {
		a.mu.RLock()
		defer a.mu.RUnlock()
		return enabled && token != "" && a.state.Claude && a.accountGeneration == gen && a.state.Token == token
	}
}
func claudeContentHasImages(parts []any) bool {
	for _, raw := range parts {
		part := obj(raw)
		switch part["type"] {
		case "image", "image_url", "input_image":
			return true
		case "tool_result":
			if claudeContentHasImages(arr(part["content"])) {
				return true
			}
		case "document":
			if nested(part, "source", "type") == "content" && claudeContentHasImages(arr(nested(part, "source", "content"))) {
				return true
			}
		}
	}
	return false
}

// Messages combines consecutive turns of the same role. Claude Code's Read
// returns the PDF/image as a sibling of its tool_result, rather than nesting
// it in the result. A new user prompt (even with a tool result) stays user.
func claudeAgentTurn(messages []any) bool {
	if len(messages) == 0 {
		return false
	}
	last := obj(messages[len(messages)-1])
	if last["role"] == "assistant" {
		return true
	}
	if last["role"] != "user" {
		return false
	}
	first := len(messages) - 1
	for first > 0 && obj(messages[first-1])["role"] == "user" {
		first--
	}
	if first == 0 || obj(messages[first-1])["role"] != "assistant" {
		return false
	}
	calls := map[string]bool{}
	for _, raw := range arr(obj(messages[first-1])["content"]) {
		call := obj(raw)
		if id := str(call["id"]); call["type"] == "tool_use" && id != "" {
			calls[id] = true
		}
	}
	matched := false
	for _, message := range messages[first:] {
		blocks := arr(obj(message)["content"])
		if len(blocks) == 0 {
			return false
		}
		for _, raw := range blocks {
			b := obj(raw)
			switch b["type"] {
			case "tool_result":
				id := str(b["tool_use_id"])
				if !calls[id] {
					return false
				}
				delete(calls, id)
				matched = true
			case "document", "image":
				if !matched {
					return false
				}
			default:
				return false
			}
		}
	}
	return matched
}

func claudeRequestHeaders(token string, route claudeRoute, body, payload object, client http.Header) http.Header {
	h := headers(token)
	h.Set("X-GitHub-Api-Version", "2025-10-01")
	h.Set("Accept", "application/json")
	if payload["stream"] == true {
		h.Set("Accept", "text/event-stream")
	}
	h.Set("X-Initiator", "user")
	if claudeAgentTurn(arr(body["messages"])) {
		h.Set("X-Initiator", "agent")
	}
	items := arr(payload["messages"])
	if route.Format == "responses" {
		items = arr(payload["input"])
	}
	for _, item := range items {
		message := obj(item)
		content := arr(message["content"])
		if message["type"] == "function_call_output" {
			content = arr(message["output"])
		}
		if claudeContentHasImages(content) {
			h.Set("Copilot-Vision-Request", "true")
			break
		}
	}
	if route.Format == "messages" {
		version := client.Get("anthropic-version")
		if version == "" {
			version = "2023-06-01"
		}
		h.Set("anthropic-version", version)
		if beta := strings.Join(client.Values("anthropic-beta"), ","); beta != "" {
			h.Set("anthropic-beta", beta)
		}
	}
	return h
}
func (a *App) claudeForward(ctx context.Context, route claudeRoute, body, payload object, client http.Header, valid func() bool, retried *bool) (*http.Response, error) {
	effort := str(nested(payload, "reasoning", "effort"))
	if effort == "" {
		effort = str(payload["reasoning_effort"])
	}
	if effort == "" {
		effort = str(nested(payload, "output_config", "effort"))
	}
	requested := str(nested(body, "output_config", "effort"))
	source := str(nested(body, "thinking", "type"))
	if source == "" {
		source = "none"
	}
	if requested != "" {
		source = "output_config.effort"
	}
	last := object{"source": source, "effort": effort, "passthrough": requested != "" && requested == effort, "at": time.Now().UnixMilli()}
	if effort == "" {
		last["effort"] = "(model default)"
	}
	if requested != "" {
		last["requested"] = requested
	}
	a.mu.Lock()
	a.lastEffort = last
	a.mu.Unlock()
	bytes := jsonBytes(payload)
	for {
		bearer, err := a.ensureToken(ctx)
		if err != nil {
			return nil, err
		}
		if !valid() {
			return nil, gatewayFailure(401, "Claude bridge session changed")
		}
		response, err := a.request(ctx, "POST", "https://api.githubcopilot.com"+route.Path, bytes, claudeRequestHeaders(bearer, route, body, payload, client))
		if err != nil {
			return nil, err
		}
		if !valid() {
			response.Body.Close()
			return nil, gatewayFailure(401, "Claude bridge session changed")
		}
		if response.StatusCode == 200 {
			return response, nil
		}
		raw, err := readResponse(response, 16<<20)
		if err != nil {
			return nil, err
		}
		if !valid() {
			return nil, gatewayFailure(401, "Claude bridge session changed")
		}
		if authFailure(response.StatusCode, raw) {
			a.invalidateToken(bearer)
			if !*retried {
				*retried = true
				continue
			}
		}
		var value object
		_ = json.Unmarshal(raw, &value)
		message := str(nested(value, "error", "message"))
		if message == "" {
			message = str(value["message"])
		}
		if message == "" {
			message = string(raw)
		}
		if message == "" {
			message = fmt.Sprintf("Copilot returned HTTP %d", response.StatusCode)
		}
		return nil, &gatewayError{Status: response.StatusCode, Message: message, Parameter: str(nested(value, "error", "param"))}
	}
}
func (a *App) claudeGateway(w http.ResponseWriter, r *http.Request) {
	active := a.claudeSessionCheck()
	if !active() {
		claudeError(w, 401, "Claude bridge not active")
		return
	}
	ctx, cancel, stale := a.bindSession(r.Context(), "claude")
	defer cancel()
	valid := func() bool { return active() && !stale() }
	fail := func(err error) {
		status := 502
		var g *gatewayError
		if errors.As(err, &g) {
			status = g.Status
		}
		if !valid() {
			status = 401
			err = errors.New("Claude bridge session changed")
		}
		claudeError(w, status, err.Error())
	}
	path := r.URL.Path
	desktop := strings.HasPrefix(path, "/claude-desktop/")
	if desktop {
		key, err := a.claudeGatewayKey()
		if err != nil {
			fail(err)
			return
		}
		if !validClaudeToken(r, key) {
			claudeError(w, 401, "Invalid Claude Desktop gateway token")
			return
		}
		path = strings.TrimPrefix(path, "/claude-desktop")
	}
	id, lookup := strings.CutPrefix(path, "/v1/models/")
	if r.Method == "GET" && (path == "/v1/models" || (lookup && id != "" && !strings.Contains(id, "/"))) {
		raw, err := a.discover(ctx, false)
		if err != nil {
			fail(err)
			return
		}
		if !valid() {
			fail(gatewayFailure(401, "Claude bridge session changed"))
			return
		}
		catalog := listClaudeRouteModels(buildClaudeRoutes(raw), desktop)
		if !lookup {
			respond(w, 200, catalog)
			return
		}
		// SDKs can probe a picker ID before sending a message. Match only
		// IDs published to this client, without role-based inference fallback.
		for _, row := range arr(catalog["data"]) {
			if obj(row)["id"] == id {
				respond(w, 200, row)
				return
			}
		}
		claudeError(w, 404, "Claude model is unavailable")
		return
	}
	if r.Method != "POST" || (path != "/v1/messages" && path != "/v1/messages/count_tokens") {
		claudeError(w, 404, "Unknown Claude gateway endpoint")
		return
	}
	body, err := readObject(r.Body, 256<<20)
	if err != nil {
		claudeError(w, 400, "Invalid Messages JSON")
		return
	}
	if arr(body["messages"]) == nil {
		claudeError(w, 400, "Expected a Messages request with a messages array")
		return
	}
	if !valid() {
		fail(gatewayFailure(401, "Claude bridge session changed"))
		return
	}
	if strings.HasSuffix(path, "/count_tokens") {
		respond(w, 200, object{"input_tokens": estimateTokens(body)})
		return
	}
	if strings.TrimSpace(str(body["model"])) == "" {
		claudeError(w, 400, "Missing model")
		return
	}
	timingCatalog(ctx)
	raw, err := a.discoverStrict(ctx, false)
	if err != nil {
		fail(gatewayFailure(503, "Copilot model directory unavailable"))
		return
	}
	if !valid() {
		fail(gatewayFailure(401, "Claude bridge session changed"))
		return
	}
	catalog := buildClaudeRoutes(raw)
	route := resolveClaudeRoute(catalog, str(body["model"]))
	if route == nil {
		claudeError(w, 404, "Copilot model route is unavailable: "+str(body["model"]))
		return
	}
	timingRoute(ctx, body)
	var plan *claudeSearchPlan
	var payload object
	if route.Format != "messages" {
		plan, err = planClaudeSearch(body, *route, catalog, r.Header)
		if err != nil {
			claudeError(w, 400, err.Error())
			return
		}
	}
	if plan == nil {
		payload, err = translateClaudeRequest(ctx, route.Format, body, route.Model)
		if err != nil {
			claudeError(w, 400, err.Error())
			return
		}
	}
	retried := false
	var response *http.Response
	if plan == nil {
		response, err = a.claudeForward(ctx, *route, body, payload, r.Header, valid, &retried)
		if err != nil {
			if route.Format != "messages" || !modelLacksClaudeSearch(err) {
				fail(err)
				return
			}
			plan, _ = planClaudeSearch(body, *route, catalog, r.Header)
			if plan == nil {
				fail(err)
				return
			}
			if len(plan.Routes) > 1 {
				plan.Routes = plan.Routes[:1]
			}
		}
	}
	if plan != nil {
		answer, e := runClaudeSearch(plan, body, func(target claudeRoute, payload object) (object, error) {
			resp, e := a.claudeForward(ctx, target, body, payload, r.Header, valid, &retried)
			if e != nil {
				return nil, e
			}
			data, e := readResponse(resp, 64<<20)
			if e != nil {
				return nil, e
			}
			if !valid() {
				return nil, gatewayFailure(401, "Claude bridge session changed")
			}
			var result object
			if json.Unmarshal(data, &result) != nil || result == nil {
				return nil, errors.New("Invalid Copilot WebSearch response")
			}
			return result, nil
		})
		if e != nil {
			fail(e)
			return
		}
		if body["stream"] == true {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			w.WriteHeader(200)
			_ = writeClaudeSearchEvents(w, answer)
		} else {
			respond(w, 200, answer)
		}
		return
	}
	defer response.Body.Close()
	if body["stream"] != true {
		data, e := readResponse(response, 64<<20)
		if e != nil {
			fail(e)
			return
		}
		if !valid() {
			fail(gatewayFailure(401, "Claude bridge session changed"))
			return
		}
		if route.Format == "messages" {
			// Already in Anthropic's wire format. Decoding arbitrary tool input
			// through float64 here would round large integer identifiers.
			raw := bytes.TrimSpace(data)
			if len(raw) == 0 || raw[0] != '{' || !json.Valid(raw) {
				fail(errors.New("Invalid Copilot JSON response"))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
			return
		}
		upstream, e := decodeObject(data)
		if e != nil {
			fail(errors.New("Invalid Copilot JSON response"))
			return
		}
		upstream, e = translateClaudeResponse(route.Format, upstream, str(body["model"]), str(route.Model["id"]))
		if e != nil {
			fail(e)
			return
		}
		respond(w, 200, upstream)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(200)
	stream := &sessionReader{Reader: response.Body, valid: valid}
	if route.Format == "messages" {
		_, err = io.Copy(&flushingWriter{Writer: w}, stream)
		if err != nil {
			fmt.Fprintf(w, "event: error\ndata: %s\n\n", jsonBytes(object{"type": "error", "error": object{"type": "api_error", "message": err.Error()}}))
		}
	} else {
		_ = translateClaudeStream(route.Format, stream, w, str(body["model"]), str(route.Model["id"]), estimateTokens(body), arr(payload["tools"])...)
	}
}

type sessionReader struct {
	io.Reader
	valid func() bool
}

func (r *sessionReader) Read(p []byte) (int, error) {
	if !r.valid() {
		return 0, errors.New("bridge session changed")
	}
	n, e := r.Reader.Read(p)
	if !r.valid() {
		return 0, errors.New("bridge session changed")
	}
	return n, e
}

type flushingWriter struct{ io.Writer }

func (w *flushingWriter) Write(b []byte) (int, error) {
	n, e := w.Writer.Write(b)
	if f, ok := w.Writer.(interface{ Flush() }); ok {
		f.Flush()
	}
	return n, e
}
