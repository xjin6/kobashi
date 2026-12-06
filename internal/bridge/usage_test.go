package bridge

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestUsageReadsActualCreditsAndCachesPerAccount(t *testing.T) {
	calls := 0
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path != "/copilot_internal/user" || r.Header.Get("Authorization") != "token account" {
			t.Fatal(r.URL, r.Header.Get("Authorization"))
		}
		return response(200, object{"quota_snapshots": object{"premium_interactions": object{"credits_used": 12345, "entitlement": 100000}}, "quota_reset_date_utc": "2030-01-01"}), nil
	})
	a.state.Token = "account"
	for i := 0; i < 3; i++ {
		usage := a.getUsage(context.Background())
		if number(usage["creditsUsed"]) != 12345 || number(usage["entitlement"]) != 100000 || usage["unlimited"] != false {
			t.Fatal(usage)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
	a.client = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("offline") })}
	a.usageAt = time.Time{}
	if usage := a.getUsage(context.Background()); number(usage["creditsUsed"]) != 12345 {
		t.Fatal("lost same-account snapshot", usage)
	}
	a.state.Token = ""
	if usage := a.getUsage(context.Background()); usage != nil {
		t.Fatal("usage leaked after logout")
	}
}
func TestUsageLateResponseCannotCrossAccounts(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	a := testApp(t, func(*http.Request) (*http.Response, error) {
		close(entered)
		<-release
		return response(200, object{"quota_snapshots": object{"premium_interactions": object{"credits_used": 25, "entitlement": 100}}}), nil
	})
	a.state.Token = "old"
	done := make(chan object, 1)
	go func() { done <- a.getUsage(context.Background()) }()
	<-entered
	a.mu.Lock()
	a.state.Token = "new"
	a.accountGeneration++
	a.mu.Unlock()
	close(release)
	if result := <-done; result != nil {
		t.Fatal("old usage leaked", result)
	}
}
