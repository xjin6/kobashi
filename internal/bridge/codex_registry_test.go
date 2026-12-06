package bridge

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestModelTransientRevalidationKeepsSuccessfulSnapshot(t *testing.T) {
	old := compatibleModel("gpt-6-astra")
	obj(old["capabilities"])["limits"] = object{"max_context_window_tokens": 200000, "max_prompt_tokens": 180000}
	next := clone(old)
	obj(next["capabilities"])["limits"] = object{"max_context_window_tokens": 1048576, "max_prompt_tokens": 1000000}
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/models" {
			return response(200, object{"data": []any{next}}), nil
		}
		return nil, errors.New("temporary network failure")
	})
	a.state = session{Token: "account", Codex: true}
	a.bearer = "bearer"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	setVerifiedModels(a, []object{old})
	a.options.NativeCatalog = func(context.Context, string) ([]object, error) {
		native := fallbackModel("gpt-6-astra", "Astra", 1)
		native["supported_reasoning_levels"] = []any{object{"effort": "ultra"}}
		return []object{native}, nil
	}
	if err := a.models.beginRound(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	a.models.wg.Wait()
	visible := a.models.visible()
	if len(visible) != 1 || number(nested(visible[0], "capabilities", "limits", "max_prompt_tokens")) != 180000 {
		t.Fatal("transient error discarded prior capability snapshot", visible)
	}
	record := obj(arr(buildCatalog(a.models.bundled, visible)["models"])[0])
	if record["context_window"] != 180000 || nativeHasUltra(record) {
		t.Fatal("new unverified metadata escaped into picker", record)
	}
}
func TestModelProbeCannotOverwriteNewerRequestEvidence(t *testing.T) {
	for _, revoked := range []bool{false, true} {
		t.Run(map[bool]string{true: "permission", false: "constraint"}[revoked], func(t *testing.T) {
			model := compatibleModel("gpt-6-astra")
			started, release := make(chan struct{}), make(chan struct{})
			a := testApp(t, func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/models" {
					return response(200, object{"data": []any{model}}), nil
				}
				close(started)
				select {
				case <-release:
					return successfulProbe(), nil
				case <-r.Context().Done():
					return nil, r.Context().Err()
				}
			})
			a.state = session{Token: "account", Codex: true}
			a.bearer = "bearer"
			a.expiry = float64(time.Now().Add(time.Hour).Unix())
			a.options.NativeCatalog = func(context.Context, string) ([]object, error) { return nil, nil }
			setVerifiedModels(a, []object{model})
			if err := a.models.beginRound(context.Background(), false); err != nil {
				t.Fatal(err)
			}
			select {
			case <-started:
			case <-time.After(2 * time.Second):
				t.Fatal("probe failed to start")
			}
			_, token := a.models.requestRules("gpt-6-astra")
			if revoked {
				a.models.observe("gpt-6-astra", token, 403, object{"error": object{"code": "model_access_denied"}}, nil)
			} else {
				a.models.observe("gpt-6-astra", token, 400, object{"error": object{"message": "Unsupported value"}}, constraints{"reasoning.effort": []string{"low"}})
			}
			close(release)
			a.models.wg.Wait()
			visible := a.models.visible()
			if revoked {
				if len(visible) != 0 {
					t.Fatal("old in-flight success restored revoked access")
				}
			} else {
				if len(visible) != 1 || len(efforts(visible[0])) != 1 || efforts(visible[0])[0] != "low" {
					t.Fatal("old probe erased learned constraint", visible)
				}
			}
			a.models.observe("gpt-6-astra", "outdated-generation-token", 403, object{"error": object{"code": "model_access_denied"}}, nil)
			if !revoked && len(a.models.visible()) != 1 {
				t.Fatal("old generation failure affected current model")
			}
		})
	}
}

func TestStrictDiscoveryRejectsExpiredPermissionsOnRefreshFailure(t *testing.T) {
	calls := 0
	a := testApp(t, func(r *http.Request) (*http.Response, error) { calls++; return nil, errors.New("catalog unreachable") })
	a.state.Token, a.bearer = "account", "bearer"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	a.rawModels = []object{compatibleModel("gpt-6-astra")}
	a.rawAt = time.Now().Add(-2 * time.Minute)
	if models, err := a.discoverStrict(context.Background(), false); err == nil || models != nil || calls != 1 {
		t.Fatal("expired permission snapshot authorized request", models, err, calls)
	}
	if models, err := a.discover(context.Background(), false); err != nil || len(models) != 1 || calls != 2 {
		t.Fatal("Codex startup discarded prior snapshot", models, err, calls)
	}
	a.rawAt = time.Now()
	if models, err := a.discoverStrict(context.Background(), false); err != nil || len(models) != 1 || calls != 2 {
		t.Fatal("fresh account cache was not reused", models, err, calls)
	}
}
