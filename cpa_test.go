package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type cpaRoundTrip func(*http.Request) (*http.Response, error)

func (fn cpaRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func newCPAWireTestClient(t *testing.T, respond func(*http.Request) (int, string)) *cpaClient {
	t.Helper()
	c := newCPA("http://127.0.0.1:8317/", "management-secret")
	client := *c.client
	client.Transport = cpaRoundTrip(func(req *http.Request) (*http.Response, error) {
		if got := req.Header.Get("Authorization"); got != "Bearer management-secret" {
			t.Fatalf("unexpected authorization %q", got)
		}
		status, body := respond(req)
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	c.client = &client
	return c
}

func TestCPAAccounts(t *testing.T) {
	c := newCPAWireTestClient(t, func(req *http.Request) (int, string) {
		if req.Method != "GET" || req.URL.Path != "/v8/management/credentials" {
			t.Fatalf("unexpected request %s %s", req.Method, req.URL.Path)
		}
		return 200, fmt.Sprintf(`{"files":[
			{"id":"a","auth_index":"i1","name":"a.json","label":"A","provider":"codex","quota_plugin_id":"provider-quota",
			 "cooldowns":[{"scope":"model","model_key":"one","retry_at":%q}]},
			{"id":"b","name":"b.json","type":"claude","cooldowns":[
			 {"scope":"model","retry_at":"2000-01-01T00:00:00Z"},{"scope":"credential","retry_at":%q}]},
			{"id":"c","cooldowns":[]},
			{"id":"d","cooldowns":null},
			{"id":"e"},
			{"id":"f","cooldowns":[{"scope":"model","retry_at":"not a timestamp"}]}
		]}`, time.Now().Add(time.Hour).Format(time.RFC3339), time.Now().Add(time.Hour).Format(time.RFC3339))
	})
	got, err := c.accounts(context.Background())
	if err != nil || len(got) != 6 {
		t.Fatalf("accounts = %#v, %v", got, err)
	}
	a := got[0]
	if a.ID != "a" || a.Index != "i1" || a.Name != "A" || a.Provider != "codex" || a.QuotaPlugin != "provider-quota" ||
		a.Paused == nil || !*a.Paused {
		t.Fatalf("active pause = %#v", a)
	}
	if got[1].Name != "b.json" || got[1].Provider != "claude" || got[1].Paused == nil || *got[1].Paused ||
		got[2].Paused == nil || *got[2].Paused {
		t.Fatalf("expired, credential and empty pauses = %#v", got[1:3])
	}
	for _, a := range got[3:] {
		if a.Paused != nil {
			t.Fatalf("unknown pause = %#v", a)
		}
	}
}

func TestCPAAccountsAvailability(t *testing.T) {
	for _, tt := range []struct {
		status              int
		body                string
		fallback, wantError bool
	}{
		{200, `{"files":[]}`, false, false},
		{200, `{"files":null}`, false, true},
		{200, `{}`, false, true},
		{200, `{"files":[]} {"files":[]}`, false, true},
		{404, `{"files":[]}`, true, false},
		{401, "secret response", false, true},
		{500, "secret response", false, true},
	} {
		t.Run(fmt.Sprint(tt.status, tt.body), func(t *testing.T) {
			var fallback bool
			c := newCPAWireTestClient(t, func(req *http.Request) (int, string) {
				if req.URL.Path == "/v0/management/auth-files" {
					fallback = true
					return 200, tt.body
				}
				return tt.status, tt.body
			})
			got, err := c.accounts(context.Background())
			if (err != nil) != tt.wantError || fallback != tt.fallback || len(got) != 0 ||
				(err == nil && got == nil) || (err != nil && strings.Contains(err.Error(), "secret")) {
				t.Fatalf("accounts = %#v, %v; fallback = %v", got, err, fallback)
			}
		})
	}
}

func TestCPAQuotas(t *testing.T) {
	reset := time.Now().UTC().Truncate(time.Second).Add(time.Hour)
	c := newCPAWireTestClient(t, func(req *http.Request) (int, string) {
		raw, err := io.ReadAll(req.Body)
		if req.Method != "POST" || req.URL.Path != "/v8/management/plugins/quota-plugin/quota" ||
			req.Header.Get("Content-Type") != "application/json" || err != nil || string(raw) != `{"auth_index":"idx"}` {
			t.Fatalf("unexpected quota request %s %s %s (%v)", req.Method, req.URL.Path, raw, err)
		}
		return 200, fmt.Sprintf(`{"serverTimeOffsetMs":5000,"groups":[
			{"displayName":"primary","buckets":[
			 {"window":"weekly","description":"weekly credits","remainingFraction":0.125,"resetTime":%q},
			 {"window":"daily","remainingFraction":0},
			 {"window":"unknown"},{"window":"null","remainingFraction":null},
			 {"window":"string","remainingFraction":"0.5"},{"window":"bad","remainingFraction":1.1},
			 {"window":"stale","remainingFraction":0,"resetTime":"2000-01-01T00:00:00Z"}]},
			{"displayName":"secondary","buckets":[{"window":"daily","remainingFraction":0.5}]}
		]}`, reset.Add(5*time.Second).Format(time.RFC3339))
	})
	got, err := c.quotas(context.Background(), observedAccount{Index: "idx", Provider: "codex", QuotaPlugin: "quota-plugin"})
	if err != nil || len(got) != 3 {
		t.Fatalf("quotas = %#v, %v", got, err)
	}
	if got[0].Name != "weekly credits" || got[0].Remaining != 12.5 || got[0].MeasuredAt.IsZero() ||
		!got[0].ResetsAt.Equal(reset) || got[1].Remaining != 0 || !got[1].ResetsAt.IsZero() ||
		got[2].Remaining != 50 || got[2].Key == got[1].Key {
		t.Fatalf("unexpected normalized quotas %#v", got)
	}
}

func TestCPARejectsExternalRequestsAndUnsafePluginID(t *testing.T) {
	c := newCPAWireTestClient(t, func(*http.Request) (int, string) {
		t.Fatal("unexpected network request")
		return 0, ""
	})
	if got, err := c.quotas(context.Background(), observedAccount{Index: "idx"}); got != nil || err != nil {
		t.Fatalf("unknown quota = %#v, %v", got, err)
	}
	if _, err := c.quotas(context.Background(), observedAccount{Index: "idx", QuotaPlugin: "../reset"}); err == nil {
		t.Fatal("accepted invalid quota provider ID")
	}
	c.baseURL = "https://example.invalid"
	if _, err := c.accounts(context.Background()); err == nil {
		t.Fatal("accepted non-local Management API")
	}
}

func TestCPARejectsRedirect(t *testing.T) {
	count := 0
	c := newCPAWireTestClient(t, func(req *http.Request) (int, string) {
		count++
		return 302, ""
	})
	rt := c.client.Transport
	c.client.Transport = cpaRoundTrip(func(req *http.Request) (*http.Response, error) {
		resp, err := rt.RoundTrip(req)
		resp.Header = http.Header{"Location": []string{"http://127.0.0.1:9000/private"}}
		return resp, err
	})
	if _, err := c.accounts(context.Background()); err == nil || count != 1 {
		t.Fatalf("redirect handling = %v, %d calls", err, count)
	}
}

func TestDecodeUsage(t *testing.T) {
	const at = "2026-12-10T12:00:00Z"
	for _, tt := range []struct {
		name, account, id string
		stream, failed    bool
		status            int
		body              string
		want              bool
	}{
		{"failed first attempt", "first", "attempt-1", false, true, 429, `{"error":{"type":"usage_limit_reached"}}`, true},
		{"successful fallback with the same trace", "second", "attempt-2", false, false, 200, "", false},
		{"streaming failure", "", "attempt-3", true, true, 401, `{"error":{"code":"token_invalidated"}}`, true},
		{"replay retains execution ID", "first", "attempt-1", false, true, 429, `{"error":{"type":"usage_limit_reached"}}`, true},
		{"request scoped", "first", "attempt-4", false, true, 403, `{"error":{"code":"request_scoped","type":"account_deactivated"}}`, false},
		{"client disconnect", "first", "attempt-5", true, true, 499, "context canceled", false},
		{"wrapped cancellation", "first", "attempt-6", true, true, 502, "upstream: context canceled", false},
		{"ambiguous status", "first", "attempt-7", false, true, 429, `{"error":{"message":"rate limit"}}`, false},
		{"cannot use trace as execution ID", "first", "", false, true, 401, `{"error":{"code":"invalid_api_key"}}`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			raw := fmt.Sprintf(`{"RequestID":%q,"TraceID":"one-trace","AuthID":%q,"AuthIndex":"index",
			 "Stream":%t,"RequestedAt":%q,"Failed":%t,"Failure":{"StatusCode":%d,"Body":%q},"APIKey":"hidden"}`,
				tt.id, tt.account, tt.stream, at, tt.failed, tt.status, tt.body)
			event, ok := decodeUsage(json.RawMessage(raw))
			if ok != tt.want || (ok && (event.AccountID != tt.account || event.AccountIndex != "index" ||
				event.RequestID != tt.id || event.At.Format(time.RFC3339) != at)) {
				t.Fatalf("decode = %#v, %v", event, ok)
			}
		})
	}
}
