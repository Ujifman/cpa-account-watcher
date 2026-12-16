package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Use the same read-only usage endpoints as Management Center. CPA selects the
// credential and supplies its token. Neither the UI nor the credential sets the URL.
func (c *cpaClient) fetchReportUsage(ctx context.Context, a observedAccount, out any) error {
	headers := map[string]string{
		"Authorization": "Bearer $TOKEN$",
		"Accept":        "application/json",
		"Content-Type":  "application/json",
		"Cache-Control": "no-cache",
	}
	var endpoint string
	switch strings.ToLower(a.Provider) {
	case "codex":
		endpoint = "https://chatgpt.com/backend-api/wham/usage"
		headers["User-Agent"] = "codex-tui/0.149.1"
		if id := a.CodexAccountID; id != "" {
			if !cpaPluginID.MatchString(id) {
				return errors.New("invalid Codex account identifier")
			}
			headers["Chatgpt-Account-Id"] = id
		}
	case "claude":
		endpoint = "https://api.anthropic.com/api/oauth/usage"
		headers["anthropic-beta"] = "oauth-2025-04-20"
		headers["User-Agent"] = "claude-cli/2.1.280 (external, cli)"
	default:
		return errors.New("unsupported report usage provider")
	}
	body, err := json.Marshal(map[string]any{
		"auth_index": a.Index, "method": http.MethodGet, "url": endpoint, "header": headers,
	})
	if err != nil {
		return err
	}
	var response struct {
		Status int    `json:"status_code"`
		Body   string `json:"body"`
	}
	code, err := c.getJSON(ctx, http.MethodPost, "/v8/management/requests/api-call", bytes.NewReader(body), &response)
	if code == http.StatusNotFound || code == http.StatusMethodNotAllowed {
		_, err = c.getJSON(ctx, http.MethodPost, "/v0/management/api-call", bytes.NewReader(body), &response)
	}
	if err != nil {
		return err
	}
	if response.Status != http.StatusOK || json.Unmarshal([]byte(response.Body), out) != nil {
		return errors.New("provider usage unavailable")
	}
	return nil
}

func usageWindow(name string, used json.RawMessage, reset, now time.Time) observedQuota {
	q := observedQuota{Name: name, MeasuredAt: now, ResetsAt: reset, RemainingUnknown: true}
	var number json.Number
	if json.Unmarshal(used, &number) == nil {
		if percent, err := number.Float64(); err == nil && percent >= 0 && percent <= 100 {
			q.Remaining, q.RemainingUnknown = 100-percent, false
		}
	}
	return q
}

type codexUsageWindow struct {
	Used     json.RawMessage `json:"used_percent"`
	Duration int64           `json:"limit_window_seconds"`
	Reset    int64           `json:"reset_at"`
	After    *int64          `json:"reset_after_seconds"`
}

type codexUsageLimits struct {
	Primary   *codexUsageWindow `json:"primary_window"`
	Secondary *codexUsageWindow `json:"secondary_window"`
}

func (c *cpaClient) codexReportQuotas(ctx context.Context, a observedAccount) (reportQuotaData, error) {
	var usage struct {
		Primary    codexUsageLimits `json:"rate_limit"`
		Review     codexUsageLimits `json:"code_review_rate_limit"`
		Additional []struct {
			Limits codexUsageLimits `json:"rate_limit"`
		} `json:"additional_rate_limits"`
	}
	if err := c.fetchReportUsage(ctx, a, &usage); err != nil {
		return reportQuotaData{}, err
	}
	now := time.Now().UTC()
	var data reportQuotaData
	appendLimits := func(prefix string, limits codexUsageLimits) {
		for i, w := range []*codexUsageWindow{limits.Primary, limits.Secondary} {
			if w == nil {
				continue
			}
			var label string
			switch {
			case w.Duration == 5*3600:
				label = reportWindowAlias("5h")
			case w.Duration == 7*86400:
				label = reportWindowAlias("weekly")
			case w.Duration >= 28*86400 && w.Duration <= 31*86400:
				label = messageText("monthly")
			default:
				label = fmt.Sprintf(messageText("window"), i+1)
			}
			var reset time.Time
			if w.Reset > 0 {
				reset = time.Unix(w.Reset, 0).UTC()
			} else if w.After != nil && *w.After >= 0 && *w.After <= 366*86400 {
				reset = now.Add(time.Duration(*w.After) * time.Second)
			}
			data.Windows = append(data.Windows, usageWindow(prefix+label, w.Used, reset, now))
		}
	}
	appendLimits("", usage.Primary)
	appendLimits(messageText("review"), usage.Review)
	for i, group := range usage.Additional {
		appendLimits(fmt.Sprintf(messageText("extra"), i+1), group.Limits)
	}
	return data, nil
}

func (c *cpaClient) claudeReportQuotas(ctx context.Context, a observedAccount) (reportQuotaData, error) {
	var usage map[string]json.RawMessage
	if err := c.fetchReportUsage(ctx, a, &usage); err != nil {
		return reportQuotaData{}, err
	}
	now := time.Now().UTC()
	var data reportQuotaData
	for _, spec := range []struct{ field, label string }{
		{"five_hour", reportWindowAlias("5h")},
		{"seven_day", reportWindowAlias("weekly")},
		{"seven_day_opus", "Opus / " + messageText("weekly")},
		{"seven_day_sonnet", "Sonnet / " + messageText("weekly")},
		{"seven_day_oauth_apps", "OAuth / " + messageText("weekly")},
		{"seven_day_cowork", "Cowork / " + messageText("weekly")},
	} {
		var w *struct {
			Used  json.RawMessage `json:"utilization"`
			Reset string          `json:"resets_at"`
		}
		if json.Unmarshal(usage[spec.field], &w) != nil || w == nil {
			continue
		}
		reset, _ := time.Parse(time.RFC3339Nano, w.Reset)
		data.Windows = append(data.Windows, usageWindow(spec.label, w.Used, reset, now))
	}
	return data, nil
}
