package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCodexReportRefreshWithoutQuotaPlugin(t *testing.T) {
	var calls atomic.Int32
	reset := time.Now().Add(time.Hour).Unix()
	client := newCPAWireTestClient(t, func(req *http.Request) (int, string) {
		if req.URL.Path == "/v8/management/credentials" {
			return 200, `{"files":[
				{"name":"off","disabled":true,"provider":"codex","auth_index":"skip1"},
				{"name":"active","status":"active","provider":"codex","auth_index":"idx","id_token":{"chatgpt_account_id":"workspace-42"},
				 "quota":{"signals":{"used_percent":"99"}}},
				{"name":"off-by-status","status":"disabled","auth_index":"skip2","quota_plugin_id":"mock"}
			]}`
		}
		var payload struct {
			Index  string            `json:"auth_index"`
			Header map[string]string `json:"header"`
		}
		if req.URL.Path != "/v8/management/requests/api-call" || json.NewDecoder(req.Body).Decode(&payload) != nil ||
			payload.Index != "idx" || payload.Header["Chatgpt-Account-Id"] != "workspace-42" {
			t.Error("disabled or wrong account queried")
			return 400, ""
		}
		n := calls.Add(1)
		if n == 3 {
			return 200, `{"status_code":429,"body":"private-response"}`
		}
		body := fmt.Sprintf(`{"rate_limit":{
			"primary_window":{"used_percent":%d,"limit_window_seconds":18000,"reset_at":%d},
			"secondary_window":{"used_percent":100,"limit_window_seconds":604800,"reset_after_seconds":7200}},
			"code_review_rate_limit":{"primary_window":{"used_percent":0,"limit_window_seconds":604800}},
			"additional_rate_limits":[{"limit_name":"private-text","rate_limit":{"primary_window":{"used_percent":null}}}]}`, n*20, reset)
		return 200, fmt.Sprintf(`{"status_code":200,"body":%q}`, body)
	})
	for i, want := range []float64{80, 60, 0} {
		s := collectReport(t.Context(), client)
		if calls.Load() != int32(i+1) || len(s.Accounts) != 1 || s.Accounts[0].Name != "active" ||
			strings.Contains(fmt.Sprint(s), "private") || strings.Contains(fmt.Sprint(s), "workspace-42") {
			t.Fatal("snapshot did not isolate the enabled account")
		}
		w := s.Accounts[0].Windows
		if i == 2 {
			if len(w) != 0 {
				t.Fatal("provider failure reused an earlier quota")
			}
			continue
		}
		if len(w) != 4 || w[0].Name != "Лимит на 5 часов" || w[0].Remaining == nil || *w[0].Remaining != want ||
			w[0].ResetsAt.Unix() != reset || w[1].Name != "Недельный лимит" || w[1].Remaining == nil ||
			*w[1].Remaining != 0 || !w[1].ResetsAt.After(s.At) || w[2].Remaining == nil || *w[2].Remaining != 100 || w[3].Remaining != nil {
			t.Fatalf("unexpected refreshed quota: %+v", w)
		}
	}
}

func TestCodexReportWithRegisteredProvider(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		body     string
		want     float64
		fallback bool
	}{
		{"empty", 200, `{"groups":[]}`, 82, true},
		{"failed", 502, "", 82, true},
		{"missing percentage", 200, `{"groups":[{"buckets":[{"window":"5h"}]}]}`, 82, true},
		{"expired", 200, `{"groups":[{"buckets":[{"remainingFraction":0.23,"resetTime":"2000-01-01T00:00:00Z"}]}]}`, 82, true},
		{"zero is known", 200, `{"groups":[{"buckets":[{"remainingFraction":0}]}]}`, 0, false},
		{"fresh", 200, `{"groups":[{"buckets":[{"remainingFraction":0.57}]}]}`, 57, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			c := newCPAWireTestClient(t, func(req *http.Request) (int, string) {
				calls = append(calls, req.URL.Path)
				switch req.URL.Path {
				case "/v8/management/plugins/fixture/quota":
					return tc.status, tc.body
				case "/v8/management/requests/api-call":
					return 200, fmt.Sprintf(`{"status_code":200,"body":%q}`, `{"rate_limit":{"primary_window":{"used_percent":18}}}`)
				default:
					t.Fatalf("unexpected path %s", req.URL.Path)
					return 404, ""
				}
			})
			data, err := c.reportQuotas(t.Context(), observedAccount{Index: "idx", Provider: "codex", QuotaPlugin: "fixture"})
			wantCalls := 1
			if tc.fallback {
				wantCalls++
			}
			if err != nil || len(calls) != wantCalls || calls[0] != "/v8/management/plugins/fixture/quota" ||
				len(data.Windows) != 1 || data.Windows[0].RemainingUnknown || data.Windows[0].Remaining != tc.want {
				t.Fatalf("quota %+v, error %v, requests %v", data, err, calls)
			}
		})
	}
}

func TestReportClaudeAndLegacyQuotaFetch(t *testing.T) {
	client := newCPAWireTestClient(t, func(req *http.Request) (int, string) {
		switch req.URL.Path {
		case "/v8/management/credentials":
			return 200, `{"files":[{"name":"Claude","provider":"claude","auth_index":"one"},
				{"name":"Other","auth_index":"two","unavailable":true}]}`
		case "/v8/management/requests/api-call":
			return 404, ""
		case "/v0/management/api-call":
			var body struct {
				URL string `json:"url"`
			}
			if json.NewDecoder(req.Body).Decode(&body) != nil || body.URL != "https://api.anthropic.com/api/oauth/usage" {
				t.Error("wrong Claude endpoint")
			}
			return 200, fmt.Sprintf(`{"status_code":200,"body":%q}`,
				`{"five_hour":{"utilization":71.5},"seven_day":{"utilization":0,"resets_at":"2000-01-01T00:00:00Z"},"seven_day_sonnet":null}`)
		case "/v0/management/quota/fetch":
			return 200, `{"groups":[{"buckets":[{"window":"daily","remainingFraction":0.44}]}]}`
		default:
			t.Errorf("unexpected path %s", req.URL.Path)
			return 404, ""
		}
	})
	s := collectReport(context.Background(), client)
	if len(s.Accounts) != 2 || len(s.Accounts[0].Windows) != 2 || len(s.Accounts[1].Windows) != 1 {
		t.Fatal("enabled accounts without quota_plugin_id were not refreshed")
	}
	a, b := s.Accounts[0].Windows, s.Accounts[1].Windows
	if a[0].Remaining == nil || *a[0].Remaining != 28.5 || a[1].Remaining != nil || b[0].Remaining == nil || *b[0].Remaining != 44 {
		t.Fatal("incorrect provider quota normalization or stale reset")
	}
}
