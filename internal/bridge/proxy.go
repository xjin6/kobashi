package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
)

func (a *App) codex(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	active, epoch, account := a.state.Token != "" && a.activeLocked("codex"), a.imageCtx, a.codexAccount
	a.mu.RUnlock()
	if !active {
		respond(w, 401, object{"error": "Codex bridge not active"})
		return
	}
	if r.Method == "GET" && r.URL.Path == "/v1/models" {
		if err := a.models.ensureSession(r.Context()); err != nil {
			log.Printf("Codex model startup: %v", err)
		}
		out := []any{}
		for _, m := range a.models.visible() {
			if strings.HasSuffix(str(m["id"]), "-fast") {
				continue
			}
			vendor := strings.ToLower(str(m["vendor"]))
			if vendor == "" {
				vendor = "copilot"
			}
			vendor = strings.Join(strings.Fields(vendor), "-")
			out = append(out, object{"id": m["id"], "object": "model", "created": number(m["created"]), "owned_by": vendor})
		}
		respond(w, 200, object{"object": "list", "data": out})
		return
	}
	if r.URL.Path == "/v1/images/generations" || r.URL.Path == "/v1/images/edits" || r.URL.Path == "/images/generations" || r.URL.Path == "/images/edits" {
		a.imageGateway(w, r)
		return
	}
	// A pause allows an established stream to drain. The old epoch may
	// never start another attempt, even after an immediate re-enable.
	ctx, cancel := context.WithCancel(r.Context())
	stop := context.AfterFunc(account, cancel)
	defer func() { stop(); cancel() }()
	r = r.WithContext(ctx)
	body, err := io.ReadAll(io.LimitReader(r.Body, 256<<20+1))
	if err != nil {
		respond(w, 400, object{"error": err.Error()})
		return
	}
	if len(body) > 256<<20 {
		respond(w, 413, object{"error": "Request exceeds 256 MiB"})
		return
	}
	var requestBody object
	alias := modelAlias{}
	token := ""
	validResponsesRequest := false
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if r.Method == "POST" && strings.Contains(r.URL.Path, "/responses") && decoder.Decode(&requestBody) == nil && requestBody != nil && decoder.Decode(new(any)) == io.EOF {
		validResponsesRequest = true
		timingCatalog(ctx)
		if err := a.models.ensureSession(r.Context()); err != nil {
			log.Printf("Codex capability lookup: %v", err)
		}
		routed, routeAlias, routeError := resolveServiceTier(requestBody, a.models.visible())
		if routeError != nil {
			respond(w, 400, object{"error": routeError})
			return
		}
		timingRoute(ctx, requestBody)
		alias = routeAlias
		if _, hadTier := requestBody["service_tier"]; hadTier {
			body = jsonBytes(routed)
		}
		requestBody = routed
		rules, t := a.models.requestRules(str(requestBody["model"]))
		token = t
		if normalized, changed := applyConstraints(requestBody, rules); changed {
			requestBody = normalized
			body = jsonBytes(normalized)
		}
	}
	path := r.URL.RequestURI()
	if !strings.HasPrefix(path, "/v1") {
		path = "/v1" + path
	}
	authRetried := false
	for attempt := 0; attempt < 4; attempt++ {
		// Compact the final request after service-tier routing and compatibility
		// constraints, and repeat the check before a repaired retry. This keeps
		// every actual Copilot-bound Responses payload inside the safety budget.
		if validResponsesRequest {
			compacted, stats, compactErr := compactCodexResponsesRequest(requestBody, len(body))
			if compactErr != nil {
				if errors.Is(compactErr, errCodexResponsesRequestTooLarge) {
					respond(w, http.StatusRequestEntityTooLarge, codexResponsesRequestTooLargeBody())
				} else {
					respond(w, http.StatusBadRequest, object{"error": object{"type": "invalid_request_error", "code": "invalid_request_body", "param": "input", "message": "Unable to prepare the Codex Responses request."}})
				}
				return
			}
			if compacted != nil {
				body = compacted
				log.Printf("Codex image history compaction: images %d -> %d, bytes %d -> %d", stats.ImagesBefore, stats.ImagesKept, stats.InputBytes, stats.OutputBytes)
			}
		}
		if epoch.Err() != nil {
			respond(w, 409, object{"error": "Codex bridge changed"})
			return
		}
		response, err := a.copilotAttempt(ctx, r.Method, path, body, &authRetried, epoch)
		if err != nil {
			respond(w, 502, object{"error": err.Error()})
			return
		}
		if response.StatusCode == 400 || response.StatusCode == 403 || response.StatusCode == 404 || response.StatusCode == 410 {
			data, e := readResponse(response, 16<<20)
			if e != nil {
				respond(w, 502, object{"error": e.Error()})
				return
			}
			var errorBody object
			_ = json.Unmarshal(data, &errorBody)
			if validResponsesRequest && epoch.Err() == nil {
				a.models.observe(str(requestBody["model"]), token, response.StatusCode, errorBody, nil)
			}
			if response.StatusCode == 400 && attempt < 3 && validResponsesRequest && epoch.Err() == nil {
				next, rules, changed := repairRequest(requestBody, errorBody)
				if changed {
					log.Printf("Codex request compatibility (model %s): %v", str(requestBody["model"]), rules)
					a.models.observe(str(requestBody["model"]), token, response.StatusCode, errorBody, rules)
					requestBody = next
					body = jsonBytes(next)
					continue
				}
			}
			contentType := response.Header.Get("Content-Type")
			if contentType == "" {
				contentType = "application/json"
			}
			w.Header().Set("Content-Type", contentType)
			w.WriteHeader(response.StatusCode)
			_, _ = w.Write(data)
			return
		}
		normalize := response.StatusCode == 200 && strings.Contains(path, "/responses") && strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "text/event-stream") &&
			(response.Header.Get("Content-Encoding") == "" || response.Header.Get("Content-Encoding") == "identity")
		for key, values := range response.Header {
			if strings.EqualFold(key, "Connection") || strings.EqualFold(key, "Transfer-Encoding") || (normalize && strings.EqualFold(key, "Content-Length")) {
				continue
			}
			w.Header()[key] = values
		}
		if normalize && alias.From != "" && w.Header().Get("OpenAI-Model") == alias.From {
			w.Header().Set("OpenAI-Model", alias.To)
		}
		w.WriteHeader(response.StatusCode)
		if normalize {
			failureLogged := false
			err = normalizeSSEAlias(response.Body, w, func(event object) {
				detail := parseError(event)
				if detail == nil {
					return
				}
				if !failureLogged {
					log.Printf("Codex upstream failure (model %s, code %s): %s", str(requestBody["model"]), str(detail["code"]), str(detail["message"]))
					failureLogged = true
				}
				if !validResponsesRequest || epoch.Err() != nil {
					return
				}
				_, rules, _ := repairRequest(requestBody, event)
				a.models.observe(str(requestBody["model"]), token, 400, event, rules)
			}, alias)
		} else {
			_, err = io.Copy(w, response.Body)
		}
		response.Body.Close()
		if err != nil {
			log.Printf("Codex upstream stream: %v", err)
		}
		return
	}
}
func claudeError(w http.ResponseWriter, status int, message string) {
	typ := map[int]string{400: "invalid_request_error", 401: "authentication_error", 403: "permission_error", 404: "not_found_error", 429: "rate_limit_error"}[status]
	if typ == "" {
		typ = "api_error"
	}
	respond(w, status, object{"type": "error", "error": object{"type": typ, "message": message}})
}
