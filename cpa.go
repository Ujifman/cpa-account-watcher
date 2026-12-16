package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/mail"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

type observedAccount struct {
	ID, Index, Name, Provider string
	Paused                    *bool
	QuotaPlugin               string
	CodexAccountID            string
	State                     reportState
	DisplayName, Email, Plan  string
	ActiveUntil               time.Time
	ActiveUntilDateOnly       bool
}

type observedQuota struct {
	Key, Name            string
	Remaining            float64
	MeasuredAt, ResetsAt time.Time
	RemainingUnknown     bool
}

type observedFailure struct {
	AccountID, AccountIndex, RequestID string
	At                                 time.Time
}

type cpaClient struct {
	baseURL     string
	listenerURL string // Set by the installer from CPA's server configuration, never by the UI.
	client      *http.Client
	envKey      string

	mu    sync.RWMutex
	saved connectionSettings
}

var localCPAHTTP = &http.Client{
	Transport:     &http.Transport{},
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func newCPA(baseURL, key string) *cpaClient {
	return &cpaClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		client:  localCPAHTTP,
		envKey:  strings.TrimSpace(key),
	}
}

func localInterfaceIP(ip netip.Addr) bool {
	if !ip.IsValid() || ip.Zone() != "" || ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, addr := range addrs {
		if network, ok := addr.(*net.IPNet); ok {
			if local, ok := netip.AddrFromSlice(network.IP); ok && local.Unmap() == ip {
				return true
			}
		}
	}
	return false
}

func (c *cpaClient) validateCPAURL(address string) error {
	base, err := url.Parse(address)
	if err != nil || base.User != nil || base.Path != "" || base.RawQuery != "" || base.ForceQuery ||
		strings.Contains(address, "#") || strings.HasSuffix(base.Host, ":") || (base.Scheme != "http" && base.Scheme != "https") {
		return errors.New("Укажите адрес HTTP или HTTPS без пути, параметров и данных пользователя.")
	}
	host := base.Hostname()
	addr, _ := netip.ParseAddr(host)
	if !strings.EqualFold(host, "localhost") && !addr.Unmap().IsLoopback() &&
		(address != c.listenerURL || !localInterfaceIP(addr.Unmap())) {
		return errors.New("Укажите localhost, loopback или точный адрес этого сервера из конфигурации CPA. После смены адреса CPA повторите установку через install.sh.")
	}
	if base.Port() != "" {
		port, err := strconv.ParseUint(base.Port(), 10, 16)
		if err != nil || port == 0 {
			return errors.New("Укажите порт от 1 до 65535.")
		}
	}
	return nil
}

func (c *cpaClient) getJSON(ctx context.Context, method, path string, body io.Reader, out any) (int, error) {
	conn, _ := c.connection()
	if err := c.validateCPAURL(conn.URL); err != nil {
		return 0, err
	}
	if conn.Key == "" {
		return 0, errors.New("CPA Management API key is required")
	}
	req, err := http.NewRequestWithContext(ctx, method, conn.URL+path, body)
	if err != nil {
		return 0, errors.New("cannot create CPA Management API request")
	}
	req.Header.Set("Authorization", "Bearer "+conn.Key)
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
	Status      json.RawMessage `json:"status"`
	Disabled    json.RawMessage `json:"disabled"`
	Unavailable json.RawMessage `json:"unavailable"`
	Email       json.RawMessage `json:"email"`
	CodexClaims cpaCodexClaims  `json:"id_token"`
}

type cpaCodexClaims struct {
	AccountID   json.RawMessage `json:"chatgpt_account_id"`
	Plan        json.RawMessage `json:"plan_type"`
	ActiveUntil json.RawMessage `json:"chatgpt_subscription_active_until"`
}

func (c *cpaCodexClaims) UnmarshalJSON(data []byte) error {
	// Management API уже проецирует claims. Строку с сырым ID-токеном не декодируем.
	if len(data) > 0 && data[0] == '{' {
		type projection cpaCodexClaims
		_ = json.Unmarshal(data, (*projection)(c))
	}
	return nil
}

func cpaDisplayString(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

var reportTokenLike = regexp.MustCompile(`(?i)(^|[[:space:]])(bearer[[:space:]]|sk-|gh[pousr]_|eyJ[a-z0-9_-]+\.)`)

func safeReportLabel(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxRunes || strings.ContainsAny(s, "/\\") ||
		reportTokenLike.MatchString(s) || strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	}) {
		return ""
	}
	return s
}

func (c cpaCredential) reportState() reportState {
	var status string
	var disabled, unavailable bool
	// Некорректные поля, используемые только в сводке, не ломают чтение для алертов.
	_ = json.Unmarshal(c.Status, &status)
	_ = json.Unmarshal(c.Disabled, &disabled)
	_ = json.Unmarshal(c.Unavailable, &unavailable)
	status = strings.ToLower(strings.TrimSpace(status))
	switch {
	case disabled || status == "disabled":
		return reportDisabled
	case unavailable || status == "error":
		return reportUnavailable
	case status == "active":
		return reportAvailable
	default:
		return reportUnknown
	}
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
		a.State = file.reportState()
		if a.Name == "" {
			a.Name = a.ID
		}
		if a.Name == "" {
			a.Name = a.Index
		}
		if a.Provider == "" {
			a.Provider = strings.TrimSpace(file.Type)
		}
		for _, label := range []string{file.Label, file.Name} {
			label = safeReportLabel(label, 512)
			if label != "" && label != a.ID && label != a.Index {
				a.DisplayName = label
				break
			}
		}
		email := safeReportLabel(cpaDisplayString(file.Email), 320)
		if addr, err := mail.ParseAddress(email); err == nil && addr.Address == email && strings.Contains(email, "@") {
			a.Email = email
		}
		if strings.EqualFold(a.Provider, "codex") {
			a.CodexAccountID = strings.TrimSpace(cpaDisplayString(file.CodexClaims.AccountID))
			a.Plan = safeReportLabel(cpaDisplayString(file.CodexClaims.Plan), 48)
			until := cpaDisplayString(file.CodexClaims.ActiveUntil)
			a.ActiveUntil, _ = time.Parse(time.RFC3339Nano, until)
			if a.ActiveUntil.IsZero() {
				a.ActiveUntil, _ = time.Parse(time.DateOnly, until)
				a.ActiveUntilDateOnly = !a.ActiveUntil.IsZero()
			}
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
	result, err := c.readQuotas(ctx, a, false)
	return result.Windows, err
}

func (c *cpaClient) reportQuotas(ctx context.Context, a observedAccount) (reportQuotaData, error) {
	if a.Index == "" || a.State == reportDisabled {
		return reportQuotaData{}, nil
	}
	if a.QuotaPlugin == "" {
		switch strings.ToLower(a.Provider) {
		case "codex":
			return c.codexReportQuotas(ctx, a)
		case "claude":
			return c.claudeReportQuotas(ctx, a)
		}
	}
	data, err := c.readQuotas(ctx, a, true)
	if !strings.EqualFold(a.Provider, "codex") || ctx.Err() != nil || data.hasCurrentQuota() {
		return data, err
	}
	// A registered provider can return only the plan, without any usage windows.
	fresh, fallbackErr := c.codexReportQuotas(ctx, a)
	if fallbackErr != nil || !fresh.hasCurrentQuota() {
		return data, err
	}
	fresh.Plan = data.Plan
	return fresh, nil
}

type reportQuotaData struct {
	Windows []observedQuota
	Plan    string
}

func (d reportQuotaData) hasCurrentQuota() bool {
	now := time.Now()
	for _, w := range d.Windows {
		if !w.RemainingUnknown && (w.ResetsAt.IsZero() || w.ResetsAt.After(now)) {
			return true
		}
	}
	return false
}

func reportWindowAlias(window string) string {
	switch strings.ToLower(window) {
	case "5h":
		return messageText("fiveHours")
	case "daily", "24h":
		return messageText("daily")
	case "weekly", "7d":
		return messageText("weekly")
	default:
		return ""
	}
}

func (c *cpaClient) readQuotas(ctx context.Context, a observedAccount, forReport bool) (reportQuotaData, error) {
	var result reportQuotaData
	if a.Index == "" || (a.QuotaPlugin == "" && !forReport) {
		return result, nil
	}
	// CPA exposes declarative probes and legacy providers only via v0.
	path := "/v0/management/quota/fetch"
	if a.QuotaPlugin != "" {
		if !cpaPluginID.MatchString(a.QuotaPlugin) {
			return result, errors.New("invalid CPA quota provider ID")
		}
		path = "/v8/management/plugins/" + a.QuotaPlugin + "/quota"
	}
	var response struct {
		ServerTimeOffsetMs int64           `json:"serverTimeOffsetMs"`
		Subscription       json.RawMessage `json:"subscription"`
		Groups             []struct {
			DisplayName string `json:"displayName"`
			Buckets     []struct {
				Window      string          `json:"window"`
				Remaining   json.RawMessage `json:"remainingFraction"`
				ResetTime   json.RawMessage `json:"resetTime"`
				Description string          `json:"description"`
			} `json:"buckets"`
		} `json:"groups"`
	}
	request, _ := json.Marshal(map[string]string{"auth_index": a.Index})
	if _, err := c.getJSON(ctx, http.MethodPost, path, strings.NewReader(string(request)), &response); err != nil {
		return result, err
	}
	if response.ServerTimeOffsetMs > math.MaxInt64/int64(time.Millisecond) ||
		response.ServerTimeOffsetMs < -math.MaxInt64/int64(time.Millisecond) {
		return result, errors.New("invalid CPA quota server time offset")
	}
	offset := time.Duration(response.ServerTimeOffsetMs) * time.Millisecond
	now := time.Now().UTC()
	if forReport {
		var plan struct {
			Plan     json.RawMessage `json:"plan"`
			TierName json.RawMessage `json:"tierName"`
		}
		_ = json.Unmarshal(response.Subscription, &plan)
		result.Plan = safeReportLabel(cpaDisplayString(plan.TierName), 48)
		if result.Plan == "" {
			result.Plan = safeReportLabel(cpaDisplayString(plan.Plan), 48)
		}
	}
	for g, group := range response.Groups {
		var seen map[string]bool
		if forReport {
			seen = make(map[string]bool)
		}
		for i, bucket := range group.Buckets {
			var resetText string
			if len(bucket.ResetTime) != 0 && json.Unmarshal(bucket.ResetTime, &resetText) != nil && !forReport {
				return reportQuotaData{}, errors.New("invalid CPA Management API response")
			}
			var fraction *float64
			window := strings.TrimSpace(bucket.Window)
			known := json.Unmarshal(bucket.Remaining, &fraction) == nil &&
				fraction != nil && *fraction >= 0 && *fraction <= 1
			if !forReport && (window == "" || !known) {
				continue
			}
			var reset time.Time
			if resetText != "" {
				parsed, err := time.Parse(time.RFC3339Nano, resetText)
				if err == nil {
					reset = parsed.Add(-offset).UTC()
				}
				if !forReport && (err != nil || !reset.After(now)) {
					continue
				}
			}
			var name, key string
			if forReport {
				// Произвольный текст QuotaProvider может содержать секрет без узнаваемого формата.
				alias := reportWindowAlias(window)
				switch {
				case alias == "":
					name = fmt.Sprintf(messageText("window"), i+1)
				case seen[alias]:
					name = fmt.Sprintf(messageText("aliasWindow"), alias, i+1)
				default:
					name = alias
					seen[alias] = true
				}
				if len(response.Groups) > 1 {
					name = fmt.Sprintf(messageText("group"), g+1, name)
				}
			} else {
				name = strings.TrimSpace(bucket.Description)
				if name == "" {
					name = window
				}
				key = strconv.Quote(group.DisplayName) + "/" + strconv.Quote(window)
			}
			if !known {
				result.Windows = append(result.Windows, observedQuota{Key: key, Name: name, MeasuredAt: now, ResetsAt: reset, RemainingUnknown: true})
				continue
			}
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
			result.Windows = append(result.Windows, observedQuota{Key: key, Name: name, Remaining: remaining, MeasuredAt: now, ResetsAt: reset})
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
