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
	"strings"
	"time"
)

func workbuddyError(w http.ResponseWriter, status int, message string) {
	typ := "api_error"
	if status >= 400 && status < 500 {
		typ = "invalid_request_error"
	}
	if status == 401 {
		typ = "authentication_error"
	}
	respond(w, status, object{"error": object{"message": message, "type": typ, "code": status}})
}

// A schema example, a tool's returned JSON, or opaque metadata can itself
// contain {"type":"function","name":...}. Only protocol fields name tools.
func responseToolFields(body object) []object {
	var fields []object
	var addTool func(object)
	addTool = func(tool object) {
		switch tool["type"] {
		case "function":
			fields = append(fields, tool)
		case "allowed_tools", "namespace":
			for _, child := range arr(tool["tools"]) {
				addTool(obj(child))
			}
		}
	}
	for _, tool := range arr(body["tools"]) {
		addTool(obj(tool))
	}
	addTool(obj(body["tool_choice"]))
	for _, key := range []string{"input", "output"} {
		for _, raw := range arr(body[key]) {
			if item := obj(raw); item["type"] == "function_call" {
				fields = append(fields, item)
			}
		}
	}
	if item := obj(body["item"]); item["type"] == "function_call" {
		fields = append(fields, item)
	}
	return fields
}

// WorkBuddy 5.12.3's SessionTitleService explicitly requests effort "none"
// while retaining the conversation's selected model. For a model declared as
// reasoning-only, the request cannot be honored literally. Keep this repair at
// the WorkBuddy boundary and map only that single impossible value to the
// model's least expensive advertised effort. Other unsupported values remain
// errors so ordinary user requests and future client mistakes stay visible.
func workbuddyCompatibleEffort(requested string, available []string) (string, bool) {
	if requested != "none" || len(available) == 0 || contains(available, "none") {
		return requested, false
	}
	for _, candidate := range []string{"minimal", "low", "medium", "high", "xhigh", "max"} {
		if contains(available, candidate) {
			return candidate, true
		}
	}
	return requested, false
}

func prepareWorkBuddyRequest(raw []byte, body object, route workbuddyModel) ([]byte, antigravityToolNames, error) {
	var names antigravityToolNames
	if value, exists := body["stream"]; exists {
		if _, ok := value.(bool); !ok {
			return nil, names, errors.New("stream must be a boolean")
		}
	}
	changed := false
	if str(body["model"]) != route.ID {
		body["model"] = route.ID
		changed = true
	}
	if effort := str(nested(body, "reasoning", "effort")); effort != "" && !contains(route.Efforts, effort) {
		compatible, repaired := workbuddyCompatibleEffort(effort, route.Efforts)
		if !repaired {
			return nil, names, errors.New("unsupported reasoning effort for this Copilot model")
		}
		obj(body["reasoning"])["effort"] = compatible
		changed = true
	}
	fields := responseToolFields(body)
	for _, field := range fields {
		if field["type"] == "function" {
			if antigravityRootProperties(field) {
				changed = true
			}
			if parameters := field["parameters"]; parameters != nil {
				normalized := antigravitySchema(parameters)
				if !bytes.Equal(jsonBytes(parameters), jsonBytes(normalized)) {
					field["parameters"] = normalized
					changed = true
				}
			}
		}
	}
	var err error
	names, err = normalizeToolFields(fields)
	if err != nil {
		return nil, names, err
	}
	if changed || len(names.aliases()) > 0 {
		raw = jsonBytes(body)
	}
	return raw, names, nil
}

func restoreResponsesToolNames(value any, aliases map[string]string) bool {
	if len(aliases) == 0 {
		return false
	}
	body := obj(value)
	changed := false
	if body["type"] == "response.function_call_arguments.done" {
		if original, ok := aliases[str(body["name"])]; ok {
			body["name"] = original
			changed = true
		}
	}
	for _, container := range []object{body, obj(body["response"])} {
		for _, field := range responseToolFields(container) {
			if original, ok := aliases[str(field["name"])]; ok {
				field["name"] = original
				changed = true
			}
		}
	}
	return changed
}

// Copilot Responses includes a cache_write_tokens_details object that is not
// part of the public Responses usage schema. WorkBuddy 5.12.3 accepts the
// surrounding input_tokens_details object, but its strict completion parser
// requires this extension to be a number; text is already rendered before the
// final snapshot then fails with client error 10000. Remove only the
// incompatible extension wherever it appears (including request_usage_entries)
// and retain all standard totals/cache reads. Strict Responses clients also
// require output_text.annotations to be an array.
func normalizeWorkBuddyUsage(value any) bool {
	changed := false
	switch usage := value.(type) {
	case object:
		if extension, present := usage["cache_write_tokens_details"]; present {
			switch extension.(type) {
			case float64, int, int64, json.Number:
			default:
				delete(usage, "cache_write_tokens_details")
				changed = true
			}
		}
		for _, child := range usage {
			changed = normalizeWorkBuddyUsage(child) || changed
		}
	case []any:
		for _, child := range usage {
			changed = normalizeWorkBuddyUsage(child) || changed
		}
	}
	return changed
}

func normalizeWorkBuddyResponse(value any) bool {
	frame := obj(value)
	response := frame
	if nestedResponse := obj(frame["response"]); nestedResponse != nil {
		response = nestedResponse
	}
	changed := normalizeWorkBuddyUsage(obj(response["usage"]))
	normalizePart := func(part object) {
		if part["type"] == "output_text" {
			if _, present := part["annotations"]; !present {
				part["annotations"] = []any{}
				changed = true
			}
		}
	}
	normalizePart(obj(frame["part"]))
	normalizeItem := func(item object) {
		if item["type"] == "message" {
			for _, part := range arr(item["content"]) {
				normalizePart(obj(part))
			}
		}
	}
	normalizeItem(obj(frame["item"]))
	for _, item := range arr(response["output"]) {
		normalizeItem(obj(item))
	}
	return changed
}

func workbuddyResponse(data []byte, aliases map[string]string, model modelAlias) ([]byte, error) {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, errors.New("unexpected data after WorkBuddy response")
	}
	changed := normalizeWorkBuddyResponse(value)
	changed = restoreResponsesToolNames(value, aliases) || changed
	if response := obj(value); model.From != "" && model.To != "" && model.From != model.To && response["model"] == model.From {
		response["model"] = model.To
		changed = true
	}
	if !changed {
		return data, nil
	}
	return jsonBytes(value), nil
}

func workbuddyStream(input io.Reader, output io.Writer, aliases map[string]string, model modelAlias, onEvent func(object)) error {
	ids := sseIDs{alias: model}
	return readSSE(input, func(event sseEvent) error {
		value, name := event.exactData()
		changed := false
		if value != nil {
			observed := value
			if value["type"] == nil && name != "" {
				observed = clone(value)
				observed["type"] = name
			}
			if onEvent != nil {
				onEvent(observed)
			}
			changed = ids.normalize(value)
			changed = normalizeWorkBuddyResponse(value) || changed
			changed = restoreResponsesToolNames(value, aliases) || changed
			if changed {
				event = event.withData(value)
			}
		}
		text := event.raw
		if text == "" {
			text = strings.Join(event.lines, event.lineEnding) + event.suffix
		}
		_, err := io.WriteString(output, text)
		if err == nil {
			if flusher, ok := output.(interface{ Flush() }); ok {
				flusher.Flush()
			}
		}
		return err
	})
}

func (a *App) workbuddyGateway(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimRight(r.URL.Path, "/")
	state := a.snapshot()
	if state.Token == "" || !state.WorkBuddy || !a.active("workbuddy") {
		workbuddyError(w, 401, "WorkBuddy bridge is not active")
		return
	}
	ctx, cancel, stale := a.bindSession(r.Context(), "workbuddy")
	defer cancel()
	ctx, timeout := context.WithTimeout(ctx, 10*time.Minute)
	defer timeout()
	stopBody := context.AfterFunc(ctx, func() { _ = r.Body.Close() })
	defer stopBody()
	valid := func() bool {
		live := a.snapshot()
		return ctx.Err() == nil && !stale() && live.Token == state.Token && live.WorkBuddy
	}
	fail := func(status int, err error) {
		if !valid() {
			status, err = 401, errors.New("WorkBuddy bridge session changed")
		}
		workbuddyError(w, status, err.Error())
	}
	key, err := a.WorkBuddyGatewayKey()
	if err != nil {
		fail(500, err)
		return
	}
	if !validGatewayToken(r.Header.Get("Authorization"), key) {
		workbuddyError(w, 401, "Invalid WorkBuddy gateway token")
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != fmt.Sprintf("http://127.0.0.1:%d", a.options.Ports.WorkBuddy) {
		workbuddyError(w, 403, "Foreign origin rejected")
		return
	}
	if r.Method == "GET" && (path == "/v1/models" || path == "/models") {
		raw, e := a.discoverStrict(ctx, false)
		if e != nil {
			fail(503, e)
			return
		}
		models, e := a.workbuddyCatalog(raw)
		if e != nil {
			fail(500, e)
			return
		}
		data := []any{}
		for _, model := range models {
			data = append(data, object{"id": workbuddyRouteClientID(model), "object": "model", "owned_by": "github-copilot", "display_name": workbuddyRouteClientID(model)})
		}
		w.Header().Set("Cache-Control", "no-store")
		respond(w, 200, object{"object": "list", "data": data})
		return
	}
	if r.Method != "POST" || (path != "/v1/responses" && path != "/responses") {
		workbuddyError(w, 404, "Unknown WorkBuddy gateway endpoint")
		return
	}
	wire, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<20))
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			workbuddyError(w, 413, "Request exceeds 256 MiB")
		} else {
			workbuddyError(w, 400, "Unable to read Responses request")
		}
		return
	}
	body, err := decodeObject(wire)
	if err != nil {
		workbuddyError(w, 400, "Invalid Responses JSON")
		return
	}
	timingCatalog(ctx)
	raw, err := a.discoverStrict(ctx, false)
	if err != nil {
		fail(503, err)
		return
	}
	models, err := a.workbuddyCatalog(raw)
	if err != nil {
		fail(500, err)
		return
	}
	route := resolveWorkBuddyModel(models, str(body["model"]))
	if route == nil {
		workbuddyError(w, 404, "This model is not available on the connected Copilot account")
		return
	}
	timingRoute(ctx, body)
	requestedEffort := str(nested(body, "reasoning", "effort"))
	wire, toolNames, err := prepareWorkBuddyRequest(wire, body, *route)
	if err != nil {
		workbuddyError(w, 400, err.Error())
		return
	}
	if requestedEffort == "none" && str(nested(body, "reasoning", "effort")) != "none" {
		a.mu.Lock()
		if !stale() {
			a.workbuddyEffortRepairs++
		}
		a.mu.Unlock()
	}
	aliases := map[string]string{}
	for upstream, local := range toolNames.wireToOriginal {
		if upstream != local {
			aliases[upstream] = local
		}
	}
	responseModel := modelAlias{From: route.ID, To: workbuddyRouteClientID(*route)}
	if responseModel.From == responseModel.To {
		responseModel = modelAlias{}
	}
	upstreamBody, upstreamPayload, upstreamPath := wire, body, "/v1/responses"
	var chatPlan *workbuddyChatPlan
	if route.Format == "chat" {
		var payload object
		payload, chatPlan, err = a.workbuddyChatRequest(ctx, body, *route, toolNames)
		if err != nil {
			workbuddyError(w, 400, err.Error())
			return
		}
		upstreamPayload = payload
		upstreamBody = jsonBytes(payload)
		upstreamPath = "/v1/chat/completions"
	}
	authRetried := false
	for attempt := 0; attempt < 4; attempt++ {
		bearer, e := a.ensureToken(ctx)
		if e != nil {
			fail(502, e)
			return
		}
		if !valid() {
			fail(401, errors.New("session changed"))
			return
		}
		requestHeaders := grokRequestHeaders(bearer, upstreamPayload, upstreamPath)
		if chatPlan != nil {
			// A tool result's media must have a user role on the Chat wire.
			// Its initiator still comes from WorkBuddy's original Responses turn.
			requestHeaders.Set("X-Initiator", grokRequestHeaders(bearer, body, "/v1/responses").Get("X-Initiator"))
		}
		response, e := a.request(ctx, "POST", "https://api.githubcopilot.com"+route.Endpoint, upstreamBody, requestHeaders)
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
			data, readErr := readResponse(response, 16<<20)
			if readErr != nil {
				fail(502, readErr)
				return
			}
			if authFailure(response.StatusCode, data) && !authRetried {
				authRetried = true
				a.invalidateToken(bearer)
				continue
			}
			var errorBody object
			_ = json.Unmarshal(data, &errorBody)
			if route.Format != "chat" && response.StatusCode == 400 && attempt < 3 {
				if repaired, _, changed := repairRequest(body, errorBody); changed {
					body = repaired
					wire = jsonBytes(repaired)
					upstreamBody, upstreamPayload = wire, body
					continue
				}
			}
			if retry := response.Header.Get("Retry-After"); retry != "" {
				w.Header().Set("Retry-After", retry)
			}
			contentType := response.Header.Get("Content-Type")
			if contentType == "" {
				contentType = "application/json"
			}
			requestID := response.Header.Get("X-GitHub-Request-Id")
			media, _, _ := mime.ParseMediaType(contentType)
			log.Printf("WorkBuddy Copilot rejection (HTTP %d, model %s, request %s, bytes %d, media %s)", response.StatusCode, route.ID, agyLogID(requestID), len(data), media)
			w.Header().Set("Content-Type", contentType)
			w.WriteHeader(response.StatusCode)
			_, _ = w.Write(data)
			return
		}
		stream := body["stream"] == true
		if stream {
			defer response.Body.Close()
			if !strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "text/event-stream") {
				fail(502, errors.New("Copilot did not return a streaming response"))
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(200)
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			reader := &sessionReader{Reader: response.Body, valid: valid}
			failureLogged := false
			if chatPlan != nil {
				err = a.workbuddyChatStream(reader, w, chatPlan)
			} else {
				err = workbuddyStream(reader, w, aliases, responseModel, func(event object) {
					if detail := parseError(event); detail != nil && !failureLogged {
						log.Printf("WorkBuddy upstream stream failure (model %s, code %s): %s", route.ID, str(detail["code"]), str(detail["message"]))
						failureLogged = true
					}
				})
			}
			if err != nil || !valid() {
				if err != nil && valid() {
					log.Printf("WorkBuddy upstream stream conversion (model %s): %v", route.ID, err)
				}
				panic(http.ErrAbortHandler)
			}
			return
		}
		data, readErr := readResponse(response, 64<<20)
		if readErr != nil {
			fail(502, readErr)
			return
		}
		if !valid() {
			fail(401, errors.New("session changed"))
			return
		}
		if chatPlan != nil {
			var chat object
			chat, err = decodeObject(data)
			if err == nil {
				var result object
				result, err = a.workbuddyChatResponse(chat, chatPlan)
				if err == nil {
					normalizeWorkBuddyResponse(result)
					data = jsonBytes(result)
				}
			}
		} else {
			data, err = workbuddyResponse(data, aliases, responseModel)
		}
		if err != nil {
			fail(502, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
		return
	}
	workbuddyError(w, 502, "WorkBuddy request retries exhausted")
}
