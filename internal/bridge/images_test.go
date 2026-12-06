package bridge

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func imageModel(id string) object {
	return object{"id": id, "model_picker_enabled": false, "policy": object{"state": "enabled"}, "capabilities": object{"type": "image", "family": "gpt-image"}, "supported_endpoints": []any{"/v1/images/generations", "/v1/images/edits"}}
}
func imageApp(t *testing.T, transport roundTripFunc) *App {
	a := testApp(t, transport)
	a.state = session{Token: "account", Codex: true}
	a.bearer = "copilot-bearer"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	a.rawModels = []object{imageModel("gpt-image-2.5-flare")}
	a.rawAt = time.Now()
	return a
}
func imageRequest(body string) *http.Request {
	r := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer client-chatgpt-secret")
	return r
}
func TestImageGatewayPreservesFieldsBytesAndCredentialBoundary(t *testing.T) {
	output := []byte(`{ "data": [{"b64_json":"AA==","future":{"x":1}}] }`)
	a := imageApp(t, func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Bearer copilot-bearer" {
			t.Fatal("client credentials escaped")
		}
		body, e := readObject(r.Body, imageRequestLimit)
		if e != nil {
			t.Fatal(e)
		}
		if body["model"] != "gpt-image-2.5-flare" || body["future"] == nil || body["quality"] != "high" || body["images"] == nil {
			t.Fatal(body)
		}
		if r.URL.Path != "/v1/images/generations" {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}, "X-Codex-Imagegen-Request-Id": []string{"trace"}}, Body: io.NopCloser(bytes.NewReader(output))}, nil
	})
	w := httptest.NewRecorder()
	a.imageGateway(w, imageRequest(`{"model":"gpt-image-2","quality":"high","future":{"n":9007199254740993},"images":[{"image_url":"original"}]}`))
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), output) || w.Header().Get("X-Codex-Imagegen-Request-Id") != "trace" {
		t.Fatal(w.Code, w.Body.String())
	}
	if len(a.models.records) != 0 {
		t.Fatal("image request polluted chat registry")
	}
}
func TestImageResolverPoliciesAndAmbiguousAliases(t *testing.T) {
	models := []object{imageModel("gpt-image-future-a"), imageModel("gpt-image-future-b")}
	if _, e := resolveImage(object{"model": "gpt-image-2"}, models, "/v1/images/generations"); e == nil {
		t.Fatal("ambiguous alias accepted")
	}
	if _, e := resolveImage(object{"model": "gpt-image-future-b"}, models, "/v1/images/generations"); e != nil {
		t.Fatal(e)
	}
	models[0]["policy"] = object{"state": "disabled"}
	out, e := resolveImage(object{"model": "gpt-image-2"}, models, "/v1/images/generations")
	if e != nil || out["model"] != "gpt-image-future-b" {
		t.Fatal(out, e)
	}
	models[1]["supported_endpoints"] = []any{"/v1/images/generations"}
	if _, e = resolveImage(object{"model": "gpt-image-2"}, models, "/v1/images/edits"); e == nil {
		t.Fatal("unsupported edit accepted")
	}
}
func TestImageAuthenticationReplayIsBounded(t *testing.T) {
	calls, refreshes := 0, 0
	a := imageApp(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "api.github.com" {
			refreshes++
			return response(200, object{"token": "fresh", "expires_at": time.Now().Add(time.Hour).Unix()}), nil
		}
		calls++
		return response(401, object{"error": object{"message": "expired"}}), nil
	})
	w := httptest.NewRecorder()
	a.imageGateway(w, imageRequest(`{"model":"gpt-image-2"}`))
	if calls != 2 || refreshes != 1 || w.Code != 401 || a.bearer != "" {
		t.Fatal(calls, refreshes, w.Code)
	}
}

type cancelledImageBody struct {
	ctx    context.Context
	once   sync.Once
	closed chan struct{}
}

func (b *cancelledImageBody) Read([]byte) (int, error) { <-b.ctx.Done(); return 0, b.ctx.Err() }
func (b *cancelledImageBody) Close() error             { b.once.Do(func() { close(b.closed) }); return nil }
func TestImageToggleCancelsSilentBodyAndRejectsOldAccount(t *testing.T) {
	entered := make(chan struct{})
	closed := make(chan struct{})
	a := imageApp(t, func(r *http.Request) (*http.Response, error) {
		close(entered)
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: &cancelledImageBody{ctx: r.Context(), closed: closed}}, nil
	})
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { a.imageGateway(w, imageRequest(`{"model":"gpt-image-2"}`)); close(done) }()
	<-entered
	a.mu.Lock()
	a.state.Codex = false
	a.resetImagesLocked()
	a.state.Codex = true
	a.resetImagesLocked()
	a.mu.Unlock()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("old image request did not cancel")
	}
	select {
	case <-closed:
	default:
		t.Fatal("upstream body was not closed")
	}
	if w.Code != 409 {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestImageInputValidationBeforeUpstream(t *testing.T) {
	a := imageApp(t, func(*http.Request) (*http.Response, error) { t.Fatal("unexpected upstream request"); return nil, nil })
	for _, tc := range []struct {
		body, kind string
		code       int
	}{{`[]`, "application/json", 400}, {`bad-json`, "application/json", 400}, {`{"model":"unknown"}`, "application/json", 400}, {`{}`, "multipart/form-data", 415}} {
		r := imageRequest(tc.body)
		r.Header.Set("Content-Type", tc.kind)
		w := httptest.NewRecorder()
		a.imageGateway(w, r)
		if w.Code != tc.code {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}

func TestImageCatalogFailureNeverUsesStalePermission(t *testing.T) {
	calls := 0
	a := imageApp(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path != "/models" {
			t.Fatal("image submitted with stale permissions")
		}
		return nil, errors.New("offline")
	})
	a.rawAt = time.Time{}
	w := httptest.NewRecorder()
	a.imageGateway(w, imageRequest(`{"model":"gpt-image-2"}`))
	if calls != 1 || w.Code != 503 || !strings.Contains(w.Body.String(), "image_catalog_unavailable") {
		t.Fatal(calls, w.Code, w.Body.String())
	}
}
func TestImageResponseLimitReportsSpecificError(t *testing.T) {
	a := imageApp(t, func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, ContentLength: imageResponseLimit + 1, Body: io.NopCloser(strings.NewReader("unused"))}, nil
	})
	w := httptest.NewRecorder()
	a.imageGateway(w, imageRequest(`{"model":"gpt-image-2"}`))
	if w.Code != 502 || !strings.Contains(w.Body.String(), `"code":"image_response_too_large"`) || !strings.Contains(w.Body.String(), `"param":null`) {
		t.Fatal(w.Code, w.Body.String())
	}
}
