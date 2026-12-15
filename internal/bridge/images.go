package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

const imageRequestLimit = 128 << 20
const imageResponseLimit = 64 << 20

var errImageResponseTooLarge = errors.New("image response exceeds limit")

func imageEndpoint(path string) string {
	path = strings.SplitN(path, "?", 2)[0]
	switch path {
	case "/images/generations", "/v1/images/generations":
		return "/v1/images/generations"
	case "/images/edits", "/v1/images/edits":
		return "/v1/images/edits"
	}
	return ""
}

func imageModels(catalog []object, endpoint string) []object {
	seen := map[string]bool{}
	var out []object
	for _, m := range catalog {
		id := strings.TrimSpace(str(m["id"]))
		family := str(nested(m, "capabilities", "family"))
		policy := strings.ToLower(str(nested(m, "policy", "state")))
		if id == "" || seen[id] || nested(m, "capabilities", "type") != "image" ||
			(!strings.HasPrefix(strings.ToLower(id), "gpt-image-") && !strings.HasPrefix(strings.ToLower(family), "gpt-image-")) ||
			(policy != "" && policy != "enabled") {
			continue
		}
		valid := false
		for _, e := range stringsOf(m["supported_endpoints"]) {
			if imageEndpoint(e) != "" && (endpoint == "" || e == endpoint) {
				valid = true
			}
		}
		if valid {
			seen[id] = true
			out = append(out, m)
		}
	}
	return out
}

func imageError(code, message string) object {
	var param any
	if code == "image_generation_unavailable" || code == "missing_required_parameter" || code == "model_not_supported" {
		param = "model"
	}
	return object{"type": "invalid_request_error", "code": code, "message": message, "param": param}
}

// Only the Images API owns the native client's fixed gpt-image-2 alias. The
// chat capability registry never sees image models or image failures.
func resolveImage(body object, catalog []object, endpoint string) (object, object) {
	if body == nil {
		return nil, imageError("invalid_request_body", "Image requests must use a JSON object body.")
	}
	models := imageModels(catalog, endpoint)
	if len(models) == 0 {
		return nil, imageError("image_generation_unavailable", "Image generation is not available through the current Copilot account.")
	}
	id := strings.TrimSpace(str(body["model"]))
	if id == "" {
		return nil, imageError("missing_required_parameter", "An image model is required.")
	}
	target := ""
	for _, m := range models {
		if m["id"] == id {
			target = id
			break
		}
	}
	if target == "" && id == "gpt-image-2" {
		for _, m := range models {
			if m["id"] == "gpt-image-2.5-flare" {
				target = str(m["id"])
				break
			}
		}
		if target == "" && len(models) == 1 {
			target = str(models[0]["id"])
		}
	}
	if target == "" {
		return nil, imageError("model_not_supported", "The requested image model is not available through the current Copilot account.")
	}
	out := clone(body)
	out["model"] = target
	return out, nil
}

// Called under a.mu on every account change and Codex off/on transition. Old
// requests are cancelled immediately, even if no upstream bytes arrive.
func (a *App) resetImagesLocked() {
	if a.imageCancel != nil {
		a.imageCancel()
	}
	a.imageCtx, a.imageCancel = context.WithCancel(a.ctx)
}

func (a *App) imageGateway(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { respond(w, status, object{"error": imageError(code, message)}) }
	endpoint := imageEndpoint(r.URL.Path)
	if endpoint == "" {
		fail(404, "not_found", "Image endpoint not found.")
		return
	}
	if r.Method != "POST" {
		w.Header().Set("Allow", "POST")
		fail(405, "method_not_allowed", "Image endpoints require POST.")
		return
	}
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		fail(415, "unsupported_media_type", "Codex image requests must use application/json.")
		return
	}
	a.mu.RLock()
	active := a.state.Codex && a.state.Token != ""
	sessionCtx := a.imageCtx
	a.mu.RUnlock()
	if !active {
		fail(401, "image_gateway_inactive", "Codex image generation is not active.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	stop := context.AfterFunc(sessionCtx, cancel)
	defer stop()
	stopBody := context.AfterFunc(ctx, func() { r.Body.Close() })
	defer stopBody()
	var body object
	reader := http.MaxBytesReader(w, r.Body, imageRequestLimit)
	b, err := io.ReadAll(reader)
	if err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			fail(413, "request_too_large", "Image request exceeds the local size limit.")
		} else {
			fail(400, "invalid_request_body", "Unable to read the image request.")
		}
		return
	}
	// Decode with UseNumber so future fields and large numeric values survive.
	body, err = readObject(bytes.NewReader(b), imageRequestLimit)
	if err != nil {
		fail(400, "invalid_request_body", "Image request body must be a JSON object.")
		return
	}
	catalog, err := a.discoverStrict(ctx, false)
	if sessionCtx.Err() != nil {
		fail(409, "image_session_changed", "The account or image bridge changed.")
		return
	}
	if err != nil {
		fail(503, "image_catalog_unavailable", "Unable to read image availability.")
		return
	}
	out, resolutionError := resolveImage(body, catalog, endpoint)
	if resolutionError != nil {
		respond(w, 400, object{"error": resolutionError})
		return
	}
	upstream, err := json.Marshal(out)
	if err != nil {
		fail(400, "invalid_request_body", "Invalid image request.")
		return
	}
	for attempt := 0; attempt < 2; attempt++ {
		bearer, err := a.ensureToken(ctx)
		if sessionCtx.Err() != nil {
			fail(409, "image_session_changed", "The account or image bridge changed.")
			return
		}
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				fail(504, "image_request_timeout", "Image generation timed out.")
			}
			return
		}
		if err != nil {
			fail(502, "image_gateway_error", "Unable to authenticate image generation.")
			return
		}
		h := headers(bearer)
		if turn := r.Header.Get("X-Codex-Image-Turn-Id"); turn != "" {
			h.Set("X-Codex-Image-Turn-Id", turn)
		}
		request, err := http.NewRequestWithContext(ctx, "POST", "https://api.githubcopilot.com"+endpoint, bytes.NewReader(upstream))
		if err != nil {
			fail(502, "image_gateway_error", err.Error())
			return
		}
		request.Header = h
		client := *a.client
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		if sessionCtx.Err() != nil {
			fail(409, "image_session_changed", "The account or image bridge changed.")
			return
		}
		response, err := client.Do(request)
		var data []byte
		if err == nil {
			if response.ContentLength > imageResponseLimit {
				response.Body.Close()
				err = errImageResponseTooLarge
			} else {
				data, err = io.ReadAll(io.LimitReader(response.Body, imageResponseLimit+1))
				response.Body.Close()
				if err == nil && int64(len(data)) > imageResponseLimit {
					err = errImageResponseTooLarge
				}
			}
		}
		if sessionCtx.Err() != nil {
			fail(409, "image_session_changed", "The account or image bridge changed.")
			return
		}
		if r.Context().Err() != nil {
			return
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			fail(504, "image_request_timeout", "Image generation timed out.")
			return
		}
		if err != nil {
			if errors.Is(err, errImageResponseTooLarge) {
				fail(502, "image_response_too_large", "The image response exceeded the local size limit.")
			} else {
				fail(502, "image_gateway_error", "Unable to complete image generation.")
			}
			return
		}
		if authFailure(response.StatusCode, data) {
			a.invalidateToken(bearer)
			if attempt == 0 {
				continue
			}
		}
		for _, k := range []string{"Content-Type", "Retry-After", "X-Codex-Imagegen-Request-Id"} {
			if v := response.Header.Get(k); v != "" {
				w.Header().Set(k, v)
			}
		}
		if w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", "application/json")
		}
		w.Header().Set("X-Kobashi-Image-Model", str(out["model"]))
		w.WriteHeader(response.StatusCode)
		_, _ = w.Write(data)
		return
	}
}
