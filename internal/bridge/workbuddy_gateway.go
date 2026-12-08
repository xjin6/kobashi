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

func visitWorkBuddyToolObjects(value any, visit func(object)) {
	switch value := value.(type) {
	case object:
		if typ := str(value["type"]); (typ == "function" || typ == "function_call") && str(value["name"]) != "" {
			visit(value)
		}
		for _, child := range value {
			visitWorkBuddyToolObjects(child, visit)
		}
	case []any:
		for _, child := range value {
			visitWorkBuddyToolObjects(child, visit)
		}
	}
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
		return nil, names, errors.New("unsupported reasoning effort for this Copilot model")
	}
	fields := []object{}
	visitWorkBuddyToolObjects(body, func(value object) { fields = append(fields, value) })
	list := []string{}
	for _, field := range fields {
		list = append(list, str(field["name"]))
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
	names, err = antigravityNameMap(list)
	if err != nil {
		return nil, names, err
	}
	for _, field := range fields {
		name := str(field["name"])
		if wire := names.wire(name); wire != name {
			field["name"] = wire
			changed = true
		}
	}
	if changed {
		raw = jsonBytes(body)
	}
	return raw, names, nil
}

func restoreWorkBuddyToolNames(value any, aliases map[string]string) bool {
	changed := false
	switch value := value.(type) {
	case object:
		if original, ok := aliases[str(value["name"])]; ok && (value["type"] == "function" || value["type"] == "function_call") {
			value["name"] = original
			changed = true
		}
		for _, child := range value {
			changed = restoreWorkBuddyToolNames(child, aliases) || changed
		}
	case []any:
		for _, child := range value {
			changed = restoreWorkBuddyToolNames(child, aliases) || changed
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
func normalizeWorkBuddyResponse(value any) bool {
	changed := false
	switch value := value.(type) {
	case object:
		if details, exists := value["cache_write_tokens_details"]; exists {
			switch details.(type) {
			case float64, int, int64, json.Number:
			default:
				delete(value, "cache_write_tokens_details")
				changed = true
			}
		}
		if value["type"] == "output_text" {
			if _, exists := value["annotations"]; !exists {
				value["annotations"] = []any{}
				changed = true
			}
		}
		for _, child := range value {
			changed = normalizeWorkBuddyResponse(child) || changed
		}
	case []any:
		for _, child := range value {
			changed = normalizeWorkBuddyResponse(child) || changed
		}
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
	changed = restoreWorkBuddyToolNames(value, aliases) || changed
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
		value, name := event.data()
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
			changed = restoreWorkBuddyToolNames(value, aliases) || changed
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
	if state.Token == "" || !state.WorkBuddy {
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
	wire, toolNames, err := prepareWorkBuddyRequest(wire, body, *route)
	if err != nil {
		workbuddyError(w, 400, err.Error())
		return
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
		payload, chatPlan, err = a.workbuddyChatRequest(body, *route, toolNames)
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
		response, e := a.request(ctx, "POST", "https://api.githubcopilot.com"+route.Endpoint, upstreamBody, grokRequestHeaders(bearer, upstreamPayload, upstreamPath))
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
