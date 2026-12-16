package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

func antigravityError(w http.ResponseWriter, status int, message string) {
	code := map[int]string{400: "INVALID_ARGUMENT", 401: "UNAUTHENTICATED", 403: "PERMISSION_DENIED", 404: "NOT_FOUND", 413: "RESOURCE_EXHAUSTED", 429: "RESOURCE_EXHAUSTED", 503: "UNAVAILABLE", 504: "DEADLINE_EXCEEDED"}[status]
	if code == "" {
		code = "INTERNAL"
	}
	w.Header().Set("Cache-Control", "no-store")
	respond(w, status, object{"error": object{"code": status, "status": code, "message": message}})
}

// Upstreams may wrap a Google error in a JSON array, emit an SSE error even
// for a non-2xx response, or send a short plain-text validation diagnostic.
// Only the client sees that text. Logs use the content-free context below.
func agyErrorDetail(data []byte) (detail object, message string) {
	raw := bytes.TrimSpace(data)
	if len(raw) == 0 {
		return nil, ""
	}
	var value any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&value); err == nil {
		if items, ok := value.([]any); ok && len(items) > 0 {
			value = items[0]
		}
		if s, ok := value.(string); ok {
			return nil, s
		}
		root := obj(value)
		if detail = parseError(root); detail == nil {
			detail = root
		}
		message = str(detail["message"])
		if message == "" {
			message = str(root["message"])
		}
		if message == "" {
			message = str(root["error"])
		}
		return detail, message
	}
	if bytes.HasPrefix(raw, []byte("data:")) || bytes.HasPrefix(raw, []byte("event:")) {
		_ = readSSE(bytes.NewReader(raw), func(e sseEvent) error {
			v, _ := e.data()
			if v != nil {
				if detail, message = agyErrorDetail(jsonBytes(v)); message != "" || len(detail) > 0 {
					return io.EOF
				}
			}
			return nil
		})
		return detail, message
	}
	// No raw HTML, JSON fragments, full proxy dumps or arbitrary binary.
	if len(raw) <= 1024 && utf8.Valid(raw) && !bytes.ContainsAny(raw, "<>{}\x00") {
		return nil, strings.TrimSpace(string(raw))
	}
	return nil, ""
}

func copilotGatewayError(data []byte, status int) string {
	detail, message := agyErrorDetail(data)
	code, param := str(detail["code"]), str(detail["param"])
	if code == "" {
		code = str(detail["status"])
	}
	context := []string{}
	if code != "" {
		context = append(context, "code "+code)
	}
	if param != "" {
		context = append(context, "parameter "+param)
	}
	if message == "" {
		message = fmt.Sprintf("Copilot returned HTTP %d", status)
	}
	message = strings.Join(strings.Fields(message), " ")
	if len(context) > 0 {
		message += " (" + strings.Join(context, ", ") + ")"
	}
	if runes := []rune(message); len(runes) > 800 {
		message = string(runes[:800]) + "…"
	}
	return message
}

var agyDiagnosticID = regexp.MustCompile(`^[a-zA-Z0-9_:.-]{1,128}$`)
var agyDiagnosticParam = regexp.MustCompile(`^(tools|messages|model|reasoning_effort|stream|stream_options|max_tokens|max_completion_tokens|tool_choice|parallel_tool_calls|response_format)(\[[0-9]{1,6}\]|\.(function|name|parameters|properties|required|items|type|description|content|role|tool_calls|minimum|maximum|minLength|maxLength|minItems|maxItems))*$`)

func agyLogID(s string) string {
	if agyDiagnosticID.MatchString(s) {
		return s
	}
	return ""
}

func copilotGatewayErrorContext(data []byte) string {
	detail, _ := agyErrorDetail(data)
	fields := []string{}
	param := str(detail["param"])
	if len(param) > 160 || !agyDiagnosticParam.MatchString(param) {
		param = ""
	}
	for _, pair := range [][2]string{{"type", agyLogID(str(detail["type"]))}, {"code", agyLogID(str(detail["code"]))}, {"param", param}} {
		if pair[1] != "" {
			fields = append(fields, pair[0]+"="+pair[1])
		}
	}
	if len(fields) == 0 {
		return "shape=unclassified"
	}
	return strings.Join(fields, " ")
}

func antigravityRequestSummary(payload object, size int) string {
	optional := []string{}
	for _, key := range []string{"temperature", "top_p", "stop", "seed", "response_format", "tool_choice", "parallel_tool_calls", "stream_options"} {
		if _, ok := payload[key]; ok {
			optional = append(optional, key)
		}
	}
	keywords := map[string]bool{}
	known := map[string]bool{"type": true, "properties": true, "required": true, "items": true, "prefixItems": true, "additionalProperties": true, "anyOf": true, "oneOf": true, "allOf": true, "not": true, "enum": true, "const": true, "$ref": true, "$defs": true, "definitions": true, "$schema": true, "$id": true, "$anchor": true, "$comment": true, "format": true, "default": true, "pattern": true, "minimum": true, "maximum": true, "minItems": true, "maxItems": true, "minLength": true, "maxLength": true}
	var scan func(any)
	scan = func(value any) {
		switch item := value.(type) {
		case object:
			for key, child := range item {
				if known[key] {
					keywords[key] = true
				}
				if key == "properties" || key == "$defs" || key == "definitions" {
					for _, schema := range obj(child) {
						scan(schema)
					}
				} else {
					scan(child)
				}
			}
		case []any:
			for _, child := range item {
				scan(child)
			}
		}
	}
	for _, tool := range arr(payload["tools"]) {
		scan(nested(tool, "function", "parameters"))
	}
	fields := []string{}
	for key := range keywords {
		fields = append(fields, key)
	}
	sort.Strings(fields)
	choice := payload["tool_choice"]
	choiceType := str(choice)
	if choiceType == "" {
		choiceType = str(obj(choice)["type"])
	}
	if !contains([]string{"auto", "none", "required", "function", "custom"}, choiceType) {
		choiceType = ""
	}
	effort := str(payload["reasoning_effort"])
	if !contains([]string{"minimal", "low", "medium", "high", "xhigh", "max"}, effort) {
		effort = ""
	}
	budget := payload["max_tokens"]
	if budget == nil {
		budget = payload["max_completion_tokens"]
	}
	return fmt.Sprintf("effort=%s stream=%v messages=%d tools=%d toolChoice=%s maxTokens=%g bytes=%d optional=%s schemaKeywords=%s", effort, payload["stream"] == true, len(arr(payload["messages"])), len(arr(payload["tools"])), choiceType, number(budget), size, strings.Join(optional, ","), strings.Join(fields, ","))
}

func (a *App) antigravityGateway(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	// GenAI v1 and OpenAI share a model-list URL. Preserve the existing
	// Bearer list, including when a client also sends a Google header.
	googleList := path == "/v1/models" && r.Header.Get("Authorization") == "" && r.Header.Get("X-Goog-Api-Key") != ""
	nativeChat := path == "/v1/chat/completions" || (path == "/v1/models" && !googleList)
	failHTTP := func(status int, message string) {
		if nativeChat {
			grokError(w, status, message)
			return
		}
		antigravityError(w, status, message)
	}
	state := a.snapshot()
	if state.Token == "" || !state.Antigravity || !a.active("antigravity") {
		failHTTP(401, "Antigravity bridge is not active")
		return
	}
	ctx, cancel, stale := a.bindSession(r.Context(), "antigravity")
	defer cancel()
	ctx, timeout := context.WithTimeout(ctx, 10*time.Minute)
	defer timeout()
	stopBody := context.AfterFunc(ctx, func() { r.Body.Close() })
	defer stopBody()
	valid := func() bool {
		live := a.snapshot()
		return ctx.Err() == nil && !stale() && live.Token == state.Token && live.Antigravity
	}
	fail := func(status int, err error) {
		if !valid() {
			status = 401
			err = errors.New("Antigravity bridge session changed")
		}
		failHTTP(status, err.Error())
	}
	key, err := a.localGatewayKey("antigravity-gateway.key", true)
	if err != nil {
		fail(500, err)
		return
	}
	if !validGatewayToken(r.Header.Get("Authorization"), key) && (nativeChat || !validGatewayToken("Bearer "+r.Header.Get("X-Goog-Api-Key"), key)) {
		failHTTP(401, "Invalid Antigravity gateway token")
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != fmt.Sprintf("http://127.0.0.1:%d", a.options.Ports.Antigravity) {
		failHTTP(403, "Foreign origin rejected")
		return
	}
	modelList := path == "/v1/models" || path == "/v1beta/models"
	resource, beta := strings.CutPrefix(path, "/v1beta/models/")
	if !beta {
		resource, _ = strings.CutPrefix(path, "/v1/models/")
	}
	if !nativeChat && !modelList && (resource == path || resource == "") {
		failHTTP(404, "Unknown Antigravity gateway endpoint")
		return
	}
	if (r.Method != "GET" && r.Method != "POST") || (path == "/v1/chat/completions" && r.Method != "POST") || (modelList && r.Method != "GET") {
		failHTTP(405, "Method not supported for this endpoint")
		return
	}
	timingCatalog(ctx)
	raw, err := a.discoverStrict(ctx, false)
	if err != nil {
		fail(503, err)
		return
	}
	if !valid() {
		fail(401, errors.New("session changed"))
		return
	}
	models := antigravityModels(raw)
	if modelList && nativeChat {
		list := []any{}
		for _, m := range models {
			list = append(list, object{"id": m.ID, "object": "model", "owned_by": "google", "display_name": m.Name})
		}
		w.Header().Set("Cache-Control", "no-store")
		respond(w, 200, object{"object": "list", "data": list})
		return
	}
	if modelList {
		list := []any{}
		for _, model := range models {
			list = append(list, antigravityPublicModel(model))
		}
		w.Header().Set("Cache-Control", "no-store")
		respond(w, 200, object{"models": list})
		return
	}
	var body object
	var wire []byte
	id, method, _ := strings.Cut(resource, ":")
	if nativeChat {
		wire, err = io.ReadAll(http.MaxBytesReader(w, r.Body, 128<<20))
		if err != nil {
			var limit *http.MaxBytesError
			if errors.As(err, &limit) {
				failHTTP(413, "Request exceeds 128 MiB")
			} else {
				failHTTP(400, "Unable to read Chat request")
			}
			return
		}
		body, err = decodeObject(wire)
		if err != nil {
			failHTTP(400, "Invalid Chat Completions JSON")
			return
		}
		id = str(body["model"])
	}
	var cliSearchQuery string
	// Only the observed beta utility endpoint may reinterpret the CLI's model.
	if sessionModel := geminiCLISearchSessionModel(r.UserAgent(), id, method); beta && r.Method == "POST" && sessionModel != "" {
		body, err = readObject(r.Body, 128<<20)
		if err != nil {
			fail(400, errors.New("Invalid GenAI request JSON"))
			return
		}
		if query, recognized := geminiCLISearchQuery(body); recognized {
			cliSearchQuery, id = query, sessionModel
		}
	}
	route := resolveAntigravityModel(models, id)
	if route == nil {
		failHTTP(404, "This Gemini model or effort is not available on the connected Copilot account")
		return
	}
	if r.Method == "GET" && method == "" {
		respond(w, 200, antigravityPublicModel(*route))
		return
	}
	if !nativeChat && (r.Method != "POST" || !contains([]string{"generateContent", "streamGenerateContent", "countTokens"}, method)) {
		antigravityError(w, 404, "Unsupported GenAI method")
		return
	}
	if !nativeChat && body == nil {
		body, err = readObject(r.Body, 128<<20)
		if err != nil {
			fail(400, errors.New("Invalid GenAI request JSON"))
			return
		}
	}
	if method == "countTokens" {
		// Copilot has no exact GenAI tokenizer endpoint. Match the existing
		// local Claude count_tokens contract: a rough text/image estimate, not
		// the upstream model's exact tokenizer result.
		respond(w, 200, object{"totalTokens": antigravityTokenEstimate(body)})
		return
	}
	timingRoute(ctx, body)
	var search *antigravitySearchPlan
	if cliSearchQuery != "" {
		search, err = planAntigravitySearchQuery(cliSearchQuery, *route, raw, false)
	} else {
		search, err = planAntigravitySearch(body, *route, raw, nativeChat, method)
	}
	if err != nil {
		failHTTP(400, err.Error())
		return
	}
	if search != nil {
		result, e := a.runAntigravitySearch(ctx, search, *route, valid)
		if e != nil {
			status := 502
			var gateway *gatewayError
			if errors.As(e, &gateway) && gateway.Status > 0 {
				status = gateway.Status
			}
			fail(status, e)
			return
		}
		respond(w, 200, result)
		return
	}
	stream := method == "streamGenerateContent" || (nativeChat && body["stream"] == true)
	var toolNames antigravityToolNames
	var payload object
	toolTurn := antigravityToolTurn(body, nativeChat)
	if nativeChat {
		payload = body
		wire, toolNames, err = nativeAgyPayload(ctx, wire, payload, *route)
	} else {
		payload, err = antigravityChatRequest(ctx, body, *route, stream)
		if err == nil {
			toolNames = takeAntigravityToolNames(payload)
			wire = jsonBytes(payload)
		}
	}
	if err != nil {
		fail(400, err)
		return
	}
	upstreamBody := wire
	aliases := map[string]string{}
	for upstream, local := range toolNames.wireToOriginal {
		if upstream != local {
			aliases[upstream] = local
		}
	}
	for attempt := 0; attempt < 2; attempt++ {
		bearer, e := a.ensureToken(ctx)
		if e != nil {
			fail(502, e)
			return
		}
		if !valid() {
			fail(401, errors.New("session changed"))
			return
		}
		headers := grokRequestHeaders(bearer, payload, "/v1/chat/completions")
		if toolTurn {
			headers.Set("X-Initiator", "agent")
		}
		response, e := a.request(ctx, "POST", "https://api.githubcopilot.com"+route.Endpoint, upstreamBody, headers)
		if e != nil {
			fail(502, e)
			return
		}
		if !valid() {
			response.Body.Close()
			fail(401, errors.New("session changed"))
			return
		}
		if response.StatusCode != 200 {
			data, e := readResponse(response, 16<<20)
			if e != nil {
				fail(502, e)
				return
			}
			if authFailure(response.StatusCode, data) {
				a.invalidateToken(bearer)
				if attempt == 0 {
					continue
				}
			}
			if retry := response.Header.Get("Retry-After"); retry != "" {
				w.Header().Set("Retry-After", retry)
			}
			message := copilotGatewayError(data, response.StatusCode)
			requestID := response.Header.Get("X-GitHub-Request-Id")
			if requestID == "" {
				requestID = response.Header.Get("X-Request-Id")
			}
			media, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
			log.Printf("Antigravity Copilot rejection (HTTP %d, endpoint %s, model %s, request %s, error bytes %d, media %s): %s; %s", response.StatusCode, path, route.Model["id"], agyLogID(requestID), len(data), media, copilotGatewayErrorContext(data), antigravityRequestSummary(payload, len(upstreamBody)))
			fail(response.StatusCode, errors.New(message))
			return
		}
		if stream {
			defer response.Body.Close()
			if !strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "text/event-stream") {
				fail(502, errors.New("Copilot did not return a streaming response"))
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(200)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			reader := &sessionReader{Reader: response.Body, valid: valid}
			if nativeChat {
				if err := nativeAgyStream(reader, w, aliases); err != nil || !valid() {
					panic(http.ErrAbortHandler)
				}
				return
			}
			err = antigravityChatStream(reader, w, *route, toolNames)
			if err != nil {
				if valid() {
					fmt.Fprintf(w, "data: %s\n\n", jsonBytes(object{"error": object{"code": 502, "status": "UNAVAILABLE", "message": err.Error()}}))
				}
				return
			}
			return
		}
		data, e := readResponse(response, 64<<20)
		if e != nil {
			fail(502, e)
			return
		}
		if !valid() {
			fail(401, errors.New("session changed"))
			return
		}
		if nativeChat {
			data, e = nativeAgyResponse(data, aliases)
			if e != nil {
				fail(502, e)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(data)
			return
		}
		value, e := readObject(bytes.NewReader(data), 64<<20)
		if e != nil {
			fail(502, errors.New("Invalid Copilot JSON response"))
			return
		}
		result, e := antigravityChatResponse(value, *route, toolNames)
		if e != nil {
			fail(502, e)
			return
		}
		respond(w, 200, result)
		return
	}
}

func antigravityTokenEstimate(body object) int {
	var count func(any) int
	count = func(v any) int {
		switch x := v.(type) {
		case object:
			if x["inlineData"] != nil || x["fileData"] != nil {
				return 4096
			}
			n := 0
			for k, value := range x {
				if k != "thoughtSignature" {
					n += count(value)
				}
			}
			return n
		case []any:
			n := 0
			for _, value := range x {
				n += count(value)
			}
			return n
		case string:
			return (len([]rune(x)) + 2) / 3
		default:
			return 1
		}
	}
	return max(1, count(body))
}
