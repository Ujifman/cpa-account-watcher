package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type observedAccount struct {
	ID, Index, Name, Provider string
	Paused                    *bool
	QuotaPlugin               string
}

type observedQuota struct {
	Key, Name            string
	Remaining            float64
	MeasuredAt, ResetsAt time.Time
}

type observedFailure struct {
	AccountID, AccountIndex, RequestID string
	At                                 time.Time
}

type cpaClient struct {
	baseURL, key string
	client       *http.Client
}

var localCPAHTTP = &http.Client{
	Transport:     &http.Transport{},
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func newCPA(baseURL, key string) *cpaClient {
	return &cpaClient{strings.TrimRight(strings.TrimSpace(baseURL), "/"), strings.TrimSpace(key), localCPAHTTP}
}

func (c *cpaClient) getJSON(ctx context.Context, method, path string, body io.Reader, out any) (int, error) {
	base, err := url.Parse(c.baseURL)
	if err != nil || base.User != nil || base.Path != "" || base.RawQuery != "" || base.ForceQuery ||
		base.Fragment != "" || (base.Scheme != "http" && base.Scheme != "https") {
		return 0, errors.New("invalid CPA Management API URL")
	}
	host := base.Hostname()
	addr, _ := netip.ParseAddr(host)
	if !strings.EqualFold(host, "localhost") && !addr.Unmap().IsLoopback() {
		return 0, errors.New("CPA Management API URL must use loopback")
	}
	if c.key == "" {
		return 0, errors.New("CPA Management API key is required")
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return 0, errors.New("cannot create CPA Management API request")
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, errors.New("CPA Management API request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("CPA Management API returned HTTP %d", resp.StatusCode)
	}
	const maxBody = 16 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(raw) > maxBody || json.Unmarshal(raw, out) != nil {
		return resp.StatusCode, errors.New("invalid CPA Management API response")
	}
	return resp.StatusCode, nil
}

type cpaCredential struct {
	ID          string          `json:"id"`
	Index       string          `json:"auth_index"`
	Name        string          `json:"name"`
	Label       string          `json:"label"`
	Provider    string          `json:"provider"`
	Type        string          `json:"type"`
	Cooldowns   json.RawMessage `json:"cooldowns"`
	QuotaPlugin string          `json:"quota_plugin_id"`
}

func (c *cpaClient) accounts(ctx context.Context) ([]observedAccount, error) {
	var snapshot struct {
		Files []cpaCredential `json:"files"`
	}
	code, err := c.getJSON(ctx, http.MethodGet, "/v8/management/credentials", nil, &snapshot)
	if code == http.StatusNotFound || code == http.StatusMethodNotAllowed {
		_, err = c.getJSON(ctx, http.MethodGet, "/v0/management/auth-files", nil, &snapshot)
	}
	if err != nil {
		return nil, err
	}
	if snapshot.Files == nil {
		return nil, errors.New("CPA credential snapshot is unavailable")
	}
	now := time.Now()
	result := make([]observedAccount, 0, len(snapshot.Files))
	for _, file := range snapshot.Files {
		a := observedAccount{
			ID:          strings.TrimSpace(file.ID),
			Index:       strings.TrimSpace(file.Index),
			Name:        strings.TrimSpace(file.Label),
			Provider:    strings.TrimSpace(file.Provider),
			Paused:      modelPaused(file.Cooldowns, now),
			QuotaPlugin: strings.TrimSpace(file.QuotaPlugin),
		}
		if a.Name == "" {
			a.Name = strings.TrimSpace(file.Name)
		}
		if a.Name == "" {
			a.Name = a.ID
		}
		if a.Name == "" {
			a.Name = a.Index
		}
		if a.Provider == "" {
			a.Provider = strings.TrimSpace(file.Type)
		}
		if a.Name == "" {
			continue
		}
		result = append(result, a)
	}
	if len(snapshot.Files) > 0 && len(result) == 0 {
		return nil, errors.New("CPA credential snapshot has no valid entries")
	}
	return result, nil
}

func modelPaused(raw json.RawMessage, now time.Time) *bool {
	var entries []struct {
		Scope   string          `json:"scope"`
		RetryAt json.RawMessage `json:"retry_at"`
	}
	if json.Unmarshal(raw, &entries) != nil || entries == nil {
		return nil
	}
	unknown := false
	for _, entry := range entries {
		switch entry.Scope {
		case "credential":
			continue
		case "model":
			var retryAt time.Time
			if json.Unmarshal(entry.RetryAt, &retryAt) != nil || retryAt.IsZero() {
				unknown = true
				continue
			}
			if retryAt.After(now) {
				paused := true
				return &paused
			}
		default:
			unknown = true
		}
	}
	if unknown {
		return nil
	}
	paused := false
	return &paused
}

var cpaPluginID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func (c *cpaClient) quotas(ctx context.Context, a observedAccount) ([]observedQuota, error) {
	if a.QuotaPlugin == "" || a.Index == "" {
		return nil, nil
	}
	if !cpaPluginID.MatchString(a.QuotaPlugin) {
		return nil, errors.New("invalid CPA quota provider ID")
	}
	var response struct {
		ServerTimeOffsetMs int64 `json:"serverTimeOffsetMs"`
		Groups             []struct {
			DisplayName string `json:"displayName"`
			Buckets     []struct {
				Window      string          `json:"window"`
				Remaining   json.RawMessage `json:"remainingFraction"`
				ResetTime   string          `json:"resetTime"`
				Description string          `json:"description"`
			} `json:"buckets"`
		} `json:"groups"`
	}
	request, _ := json.Marshal(map[string]string{"auth_index": a.Index})
	path := "/v8/management/plugins/" + a.QuotaPlugin + "/quota"
	if _, err := c.getJSON(ctx, http.MethodPost, path, strings.NewReader(string(request)), &response); err != nil {
		return nil, err
	}
	if response.ServerTimeOffsetMs > math.MaxInt64/int64(time.Millisecond) ||
		response.ServerTimeOffsetMs < -math.MaxInt64/int64(time.Millisecond) {
		return nil, errors.New("invalid CPA quota server time offset")
	}
	offset := time.Duration(response.ServerTimeOffsetMs) * time.Millisecond
	now := time.Now().UTC()
	var result []observedQuota
	for _, group := range response.Groups {
		for _, bucket := range group.Buckets {
			var fraction *float64
			window := strings.TrimSpace(bucket.Window)
			if window == "" || json.Unmarshal(bucket.Remaining, &fraction) != nil ||
				fraction == nil || *fraction < 0 || *fraction > 1 {
				continue
			}
			var reset time.Time
			if bucket.ResetTime != "" {
				parsed, err := time.Parse(time.RFC3339Nano, bucket.ResetTime)
				if err != nil {
					continue
				}
				reset = parsed.Add(-offset).UTC()
				if !reset.After(now) {
					continue
				}
			}
			name := strings.TrimSpace(bucket.Description)
			if name == "" {
				name = window
			}
			key := strconv.Quote(group.DisplayName) + "/" + strconv.Quote(window)
			remaining := *fraction * 100
			// Preserve the side of any integer boundary in the original fraction.
			rounded := math.Round(remaining)
			switch boundary := rounded / 100; {
			case *fraction == boundary:
				remaining = rounded
			case remaining == rounded && *fraction > boundary:
				remaining = math.Nextafter(rounded, math.Inf(1))
			case remaining == rounded && *fraction < boundary:
				remaining = math.Nextafter(rounded, math.Inf(-1))
			}
			result = append(result, observedQuota{key, name, remaining, now, reset})
		}
	}
	return result, nil
}

func decodeUsage(raw json.RawMessage) (observedFailure, bool) {
	// В v8.1.20 UsageFailure не содержит внутренний Code хоста.
	var record struct {
		RequestID   string
		AuthID      string
		AuthIndex   string
		RequestedAt time.Time
		Latency     time.Duration
		Failed      bool
		Failure     struct {
			StatusCode int
			Body       string
		}
	}
	if json.Unmarshal(raw, &record) != nil || !record.Failed || record.RequestedAt.IsZero() ||
		!isAccountFailure(record.Failure.StatusCode, record.Failure.Body) {
		return observedFailure{}, false
	}
	failure := observedFailure{
		AccountID:    strings.TrimSpace(record.AuthID),
		AccountIndex: strings.TrimSpace(record.AuthIndex),
		RequestID:    strings.TrimSpace(record.RequestID),
		At:           record.RequestedAt.Add(max(0, record.Latency)),
	}
	if failure.RequestID == "" || (failure.AccountID == "" && failure.AccountIndex == "") {
		return observedFailure{}, false
	}
	return failure, true
}

func isAccountFailure(status int, body string) bool {
	if status < 400 || status == 499 {
		return false
	}
	// Принимаем только явные коды учётной записи, не выводим причину из статуса или текста.
	var detail struct {
		Error struct {
			Code string
			Type string
		}
	}
	if json.Unmarshal([]byte(body), &detail) != nil {
		return false
	}
	code := detail.Error.Code
	if code == "" {
		code = detail.Error.Type
	}
	switch code {
	case "rate_limit_exceeded", "rate_limit_error":
		return status == http.StatusTooManyRequests
	case "overloaded_error", "server_error", "service_unavailable",
		"invalid_api_key", "token_invalidated", "account_deactivated", "account_suspended",
		"credential_quota", "insufficient_quota", "billing_hard_limit_reached", "usage_limit_reached":
		return true
	default:
		return false
	}
}
