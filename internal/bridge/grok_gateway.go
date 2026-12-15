package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

var grokModelID = regexp.MustCompile(`(?i)^(?:x[.-]?ai/)?grok(?:[-.][a-z0-9][a-z0-9._-]*)?$`)
var grokVendor = regexp.MustCompile(`(?i)^x[ .-]?ai$`)

func grokEndpoints(model object) []string {
	value, ok := model["supported_endpoints"]
	if !ok || value == nil {
		return []string{"/chat/completions"}
	}
	out := []string{}
	for _, path := range stringsOf(value) {
		if contains([]string{"/v1/chat/completions", "/chat/completions", "/v1/responses", "/responses"}, path) && !contains(out, path) {
			out = append(out, path)
		}
	}
	return out
}
func selectGrokModels(raw []object) []object {
	out := []object{}
	seen := map[string]bool{}
	for _, model := range raw {
		id := str(model["id"])
		if seen[id] || !grokModelID.MatchString(id) {
			continue
		}
		owner := str(model["vendor"])
		if owner == "" {
			owner = strings.SplitN(id, "/", 2)[0]
		}
		if !grokVendor.MatchString(strings.TrimSpace(owner)) {
			continue
		}
		if nested(model, "capabilities", "type") != "chat" || nested(model, "capabilities", "supports", "streaming") == false || nested(model, "capabilities", "supports", "tool_calls") == false || len(grokEndpoints(model)) == 0 {
			continue
		}
		if value, ok := model["model_picker_enabled"]; ok && value != true {
			continue
		}
		if state := str(nested(model, "policy", "state")); state != "" && state != "enabled" {
			continue
		}
		if internalModel.MatchString(id + " " + str(model["name"]) + " " + str(model["description"])) {
			continue
		}
		seen[id] = true
		out = append(out, model)
	}
	return out
}
func listGrokModels(raw []object) object {
	data := []any{}
	for _, model := range selectGrokModels(raw) {
		id := str(model["id"])
		name := str(model["name"])
		if name == "" {
			name = id
		}
		row := object{"id": id, "object": "model", "created": number(model["created"]), "owned_by": "xai", "display_name": name, "supported_endpoints": grokEndpoints(model)}
		if vision, ok := nested(model, "capabilities", "supports", "vision").(bool); ok {
			row["supports_vision"] = vision
		}
		if value := advertisedEfforts(model); arr(value) != nil {
			efforts := []string{}
			for _, e := range stringsOf(value) {
				if e != "" && !contains(efforts, e) {
					efforts = append(efforts, e)
				}
			}
			row["reasoning_efforts"] = efforts
		}
		if n := copilotTokenLimit(model, false, "max_context_window_tokens", "max_prompt_tokens"); n > 0 {
			row["context_window"] = n
		}
		data = append(data, row)
	}
	return object{"object": "list", "data": data}
}
func (a *App) GrokGatewayKey() (string, error) { return a.localGatewayKey("grok-gateway.key", true) }
func (a *App) prepareGrok() error              { _, err := a.GrokGatewayKey(); return err }
func grokRequestHeaders(token string, body object, path string) http.Header {
	h := headers(token)
	h.Set("X-GitHub-Api-Version", "2025-10-01")
	h.Set("Accept", "application/json")
	if body["stream"] == true {
		h.Set("Accept", "text/event-stream")
	}
	turns := arr(body["messages"])
	responses := path == "/v1/responses" || path == "/responses"
	if responses {
		turns = arr(body["input"])
	}
	h.Set("X-Initiator", "user")
	if len(turns) > 0 {
		last := obj(turns[len(turns)-1])
		if last["role"] == "tool" || last["role"] == "assistant" || last["type"] == "function_call_output" {
			h.Set("X-Initiator", "agent")
		}
	}
	for _, t := range turns {
		item := obj(t)
		parts := arr(item["content"])
		if responses && item["type"] == "function_call_output" {
			parts = arr(item["output"])
		}
		if responses && item["type"] == "input_image" {
			h.Set("Copilot-Vision-Request", "true")
		}
		for _, p := range parts {
			if obj(p)["type"] == "image_url" || obj(p)["type"] == "input_image" {
				h.Set("Copilot-Vision-Request", "true")
			}
		}
	}
	return h
}
func (a *App) grokGateway(w http.ResponseWriter, r *http.Request) {
	state := a.snapshot()
	if state.Token == "" || !state.Grok || !a.active("grok") {
		grokError(w, 401, "Grok bridge not active")
		return
	}
	ctx, cancel, stale := a.bindSession(r.Context(), "grok")
	defer cancel()
	stopBody := context.AfterFunc(ctx, func() { _ = r.Body.Close() })
	defer stopBody()
	valid := func() bool {
		live := a.snapshot()
		return !stale() && live.Token == state.Token && live.Grok && live.GrokRevision == state.GrokRevision
	}
	fail := func(err error) {
		status := 502
		var g *gatewayError
		if errors.As(err, &g) {
			status = g.Status
		}
		if !valid() {
			status = 401
			err = errors.New("Grok bridge session changed")
		}
		grokError(w, status, err.Error())
	}
	key, err := a.GrokGatewayKey()
	if err != nil {
		fail(err)
		return
	}
	if !validGatewayToken(r.Header.Get("Authorization"), key) {
		grokError(w, 401, "Invalid Grok gateway token")
		return
	}
	if !valid() {
		fail(gatewayFailure(401, "Grok bridge session changed"))
		return
	}
	path := r.URL.Path
	if r.Method == "GET" && path == "/v1/models" {
		raw, e := a.discoverStrict(ctx, false)
		if e != nil {
			fail(e)
			return
		}
		if !valid() {
			fail(gatewayFailure(401, "Grok bridge session changed"))
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		respond(w, 200, listGrokModels(raw))
		return
	}
	if r.Method != "POST" || (path != "/v1/chat/completions" && path != "/v1/responses") {
		grokError(w, 404, "Unknown Grok gateway endpoint")
		return
	}
	wire, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<20))
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			grokError(w, 413, "Request exceeds 256 MiB")
		} else {
			fail(gatewayFailure(400, "Unable to read Grok request"))
		}
		return
	}
	body, err := decodeObject(wire)
	if err != nil {
		grokError(w, 400, "Invalid request JSON")
		return
	}
	if strings.TrimSpace(str(body["model"])) == "" {
		grokError(w, 400, "A model ID is required")
		return
	}
	timingCatalog(ctx)
	raw, err := a.discoverStrict(ctx, false)
	if err != nil {
		fail(err)
		return
	}
	if !valid() {
		fail(gatewayFailure(401, "Grok bridge session changed"))
		return
	}
	var model object
	for _, m := range selectGrokModels(raw) {
		if m["id"] == body["model"] {
			model = m
			break
		}
	}
	if model == nil {
		grokError(w, 404, "This Grok model is unavailable on the connected Copilot account")
		return
	}
	upstreamPath := ""
	for _, p := range grokEndpoints(model) {
		if p == path || "/v1"+p == path {
			upstreamPath = p
			break
		}
	}
	if upstreamPath == "" {
		grokError(w, 400, "This Copilot model does not support "+path)
		return
	}
	timingRoute(ctx, body)
	originalInitiator := grokRequestHeaders("", body, path).Get("X-Initiator")
	aliases := map[string]string{}
	if path == "/v1/chat/completions" {
		changed, e := convertInlineChatPDFs(ctx, body, model)
		if e != nil {
			fail(gatewayFailure(400, e.Error()))
			return
		}
		names, toolsChanged, e := normalizeChatTools(body)
		if e != nil {
			fail(gatewayFailure(400, e.Error()))
			return
		}
		aliases = names.aliases()
		if changed || toolsChanged {
			wire = jsonBytes(body)
		}
	} else {
		// Native Responses accepts input_file. Keep document bytes and let
		// the target model decide its supported input modalities.
		fields := responseToolFields(body)
		changed := false
		for _, field := range fields {
			if field["type"] == "function" && antigravityRootProperties(field) {
				changed = true
			}
		}
		mapping, e := normalizeToolFields(fields)
		if e != nil {
			fail(gatewayFailure(400, e.Error()))
			return
		}
		aliases = mapping.aliases()
		if changed || len(aliases) > 0 {
			wire = jsonBytes(body)
		}
	}
	for attempt := 0; attempt < 2; attempt++ {
		bearer, e := a.ensureToken(ctx)
		if e != nil {
			fail(e)
			return
		}
		if !valid() {
			fail(gatewayFailure(401, "Grok bridge session changed"))
			return
		}
		h := grokRequestHeaders(bearer, body, path)
		h.Set("X-Initiator", originalInitiator)
		response, e := a.request(ctx, "POST", "https://api.githubcopilot.com"+upstreamPath, wire, h)
		if e != nil {
			fail(e)
			return
		}
		if !valid() {
			response.Body.Close()
			fail(gatewayFailure(401, "Grok bridge session changed"))
			return
		}
		typ := response.Header.Get("Content-Type")
		if typ == "" {
			typ = "application/json"
			if body["stream"] == true && response.StatusCode == 200 {
				typ = "text/event-stream"
			}
		}
		stream := response.StatusCode == 200 && strings.Contains(typ, "text/event-stream")
		if stream {
			w.Header().Set("Content-Type", typ)
			w.Header().Set("Cache-Control", "no-store")
			if retry := response.Header.Get("Retry-After"); retry != "" {
				w.Header().Set("Retry-After", retry)
			}
			w.WriteHeader(response.StatusCode)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			reader := &sessionReader{Reader: response.Body, valid: valid}
			switch {
			case len(aliases) == 0:
				_, e = io.Copy(&flushingWriter{Writer: w}, reader)
			case path == "/v1/chat/completions":
				e = nativeAgyStream(reader, w, aliases)
			default:
				e = restoreGrokResponsesStream(reader, w, aliases)
			}
			response.Body.Close()
			if e != nil || !valid() {
				panic(http.ErrAbortHandler)
			}
			return
		}
		data, e := readResponse(response, 256<<20)
		if e != nil {
			fail(e)
			return
		}
		if !valid() {
			fail(gatewayFailure(401, "Grok bridge session changed"))
			return
		}
		if authFailure(response.StatusCode, data) {
			a.invalidateToken(bearer)
			if attempt == 0 {
				continue
			}
		}
		if response.StatusCode == 200 && len(aliases) > 0 {
			if path == "/v1/chat/completions" {
				data, e = nativeAgyResponse(data, aliases)
			} else {
				var value object
				value, e = decodeObject(data)
				if e == nil && restoreResponsesToolNames(value, aliases) {
					data = jsonBytes(value)
				}
			}
			if e != nil {
				fail(e)
				return
			}
		}
		w.Header().Set("Content-Type", typ)
		w.Header().Set("Cache-Control", "no-store")
		if retry := response.Header.Get("Retry-After"); retry != "" {
			w.Header().Set("Retry-After", retry)
		}
		w.WriteHeader(response.StatusCode)
		_, _ = w.Write(data)
		return
	}
}
func restoreGrokResponsesStream(r io.Reader, w http.ResponseWriter, aliases map[string]string) error {
	return readSSE(r, func(event sseEvent) error {
		value, _ := event.exactData()
		if restoreResponsesToolNames(value, aliases) {
			event = event.withData(value)
		}
		raw := event.raw
		if raw == "" {
			raw = strings.Join(event.lines, event.lineEnding) + event.suffix
		}
		if _, err := io.WriteString(w, raw); err != nil {
			return err
		}
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		return nil
	})
}
func grokError(w http.ResponseWriter, status int, message string) {
	typ := map[int]string{400: "invalid_request_error", 401: "authentication_error", 404: "not_found_error"}[status]
	if typ == "" {
		typ = "api_error"
	}
	w.Header().Set("Cache-Control", "no-store")
	respond(w, status, object{"error": object{"type": typ, "message": message}})
}
func (a *App) PrepareGrokProfile(ctx context.Context) (string, string, error) {
	ctx, cancel, stale := a.bindSession(ctx, "grok")
	defer cancel()
	if state := a.snapshot(); state.Token == "" || !state.Grok || stale() || ctx.Err() != nil {
		return "", "", gatewayFailure(401, "bridge_not_ready")
	}
	catalog, err := a.discoverStrict(ctx, false)
	// Discovery may wait for the network. A disable or account switch while it
	// is in flight must not write the previous account's catalog to this profile.
	a.mu.RLock()
	defer a.mu.RUnlock()
	if stale() || ctx.Err() != nil {
		return "", "", gatewayFailure(401, "bridge_not_ready")
	}
	if err != nil {
		return "", "", errors.New("catalog_unavailable")
	}
	key, err := a.GrokGatewayKey()
	if err != nil {
		return "", "", errors.New("profile_unavailable")
	}
	root, agentHome, err := ensureGrokProfile(a.path("grok-desktop"), listGrokModels(catalog), fmt.Sprintf("http://127.0.0.1:%d/v1", a.options.Ports.Grok), key)
	if err != nil && err.Error() != "no_grok_models" && err.Error() != "profile_conflict" {
		return "", "", errors.New("profile_unavailable")
	}
	return root, agentHome, err
}

// Keep JSON decoding strict when reading profile metadata generated by the app.
func decodeGrokSettings(data []byte) (object, error) {
	var value object
	if json.Unmarshal(data, &value) != nil || value == nil {
		return nil, errors.New("profile_conflict")
	}
	return value, nil
}
