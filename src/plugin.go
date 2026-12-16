package main

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const pluginID = "account-watcher"
const managementBase = "/plugins/" + pluginID
const resourcePath = "/v0/resource/plugins/" + pluginID + "/ui"

const watcherLogo = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="9" fill="#285ad8"/><g transform="translate(4 4)" fill="none" stroke="white" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="M2 12c2.4-4.3 5.9-7 10-7s7.6 2.7 10 7c-2.4 4.3-5.9 7-10 7S4.4 16.3 2 12Z"/><path d="M6.5 12h2.7l1.8-3.1 2.1 6.2 1.7-3.1h2.7"/></g></svg>`

//go:embed ui.html
var page []byte

// Release builds set this from the Git tag using -ldflags -X.
var pluginVersion = "0.0.0-dev"

var pluginMu sync.Mutex
var running *watcher

func pluginCall(method string, raw json.RawMessage) (any, error) {
	switch method {
	case "plugin.register", "plugin.reconfigure":
		pluginMu.Lock()
		defer pluginMu.Unlock()
		if running == nil {
			dir, err := dataDirectory(cpaConfigPath(), raw)
			if err != nil {
				return nil, err
			}
			if err := os.MkdirAll(dir, 0700); err != nil {
				return nil, err
			}
			listener := os.Getenv("ACCOUNT_WATCHER_DEFAULT_URL")
			base := os.Getenv("ACCOUNT_WATCHER_CPA_URL")
			if base == "" {
				base = listener
			}
			if base == "" {
				base = "http://127.0.0.1:8317"
			}
			key := os.Getenv("ACCOUNT_WATCHER_CPA_KEY")
			if key == "" {
				key = os.Getenv("MANAGEMENT_PASSWORD")
			}
			cpa, delivery := newCPA(base, key), newDelivery()
			cpa.listenerURL = listener
			if err := cpa.loadConnection(filepath.Join(dir, connectionFile)); err != nil {
				return nil, err
			}
			w, err := newWatcher(filepath.Join(dir, "settings.json"), cpa, delivery)
			if err != nil {
				return nil, err
			}
			w.reports = newScheduledReports(w.ctx, filepath.Join(dir, "reports.json"), cpa, delivery)
			w.start()
			running = w
		}
		return map[string]any{"schema_version": 12,
			"metadata": map[string]any{
				"Name": "Account Watcher", "Version": pluginVersion, "Author": "Ujifman",
				"GitHubRepository": "https://github.com/Ujifman/cpa-account-watcher",
				"Logo":             "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(watcherLogo)),
				"Description":      "Upstream account health alerts and scheduled quota reports",
			},
			"capabilities": map[string]bool{"management_api": true, "usage_plugin": true}}, nil

	case "plugin.quiesce":
		pluginShutdown()
		return struct{}{}, nil
	case "management.register":
		return map[string]any{
			"routes": []map[string]string{
				{"Method": "GET", "Path": connectionRoute},
				{"Method": "PUT", "Path": connectionRoute},
				{"Method": "GET", "Path": managementBase + "/settings"},
				{"Method": "PUT", "Path": managementBase + "/settings"},
				{"Method": "POST", "Path": managementBase + "/test-connection"},
				{"Method": "POST", "Path": reportSendRoute},
				{"Method": "GET", "Path": reportSettingsRoute},
				{"Method": "PUT", "Path": reportSettingsRoute}},
			"resources": []map[string]string{{"Path": "/ui", "Menu": "Account Watcher", "Description": "Account and quota alerts"}},
		}, nil

	case "management.handle":
		var req managementRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			return apiError(400, "invalid management request"), nil
		}
		if req.Method == "GET" && (req.Path == resourcePath || req.Path == "/ui") {
			return response(200, "text/html; charset=utf-8", page), nil
		}
		w := currentWatcher()
		if w == nil {
			return apiError(503, "Account Watcher is not running"), nil
		}
		return w.manage(req), nil

	case "usage.handle":
		if w := currentWatcher(); w != nil {
			if event, ok := decodeUsage(raw); ok {
				w.addFailure(event)
			}
		}
		return struct{}{}, nil
	default:
		return nil, errors.ErrUnsupported
	}
}

func currentWatcher() *watcher {
	pluginMu.Lock()
	defer pluginMu.Unlock()
	return running
}

func pluginShutdown() {
	pluginMu.Lock()
	defer pluginMu.Unlock()
	if running != nil {
		running.stop()
		running = nil
	}
}

type managementRequest struct {
	Method string
	Path   string
	Body   []byte
}

type managementResponse struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
}

func response(status int, contentType string, body []byte) managementResponse {
	h := make(http.Header)
	h.Set("Content-Type", contentType)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	return managementResponse{status, h, body}
}

func apiJSON(status int, data any) managementResponse {
	raw, err := json.Marshal(data)
	if err != nil {
		return apiError(500, "cannot encode response")
	}
	return response(status, "application/json; charset=utf-8", raw)
}

func apiError(status int, message string) managementResponse {
	raw, _ := json.Marshal(map[string]string{"error": message})
	return response(status, "application/json; charset=utf-8", raw)
}

func (w *watcher) manage(req managementRequest) managementResponse {
	switch req.Path {
	case connectionRoute, "/v0/management" + connectionRoute:
		return w.manageConnection(req)

	case reportSettingsRoute, "/v0/management" + reportSettingsRoute, reportSendRoute, "/v0/management" + reportSendRoute:
		if w.reports == nil {
			return apiError(503, "Account Watcher reports are not running")
		}
		if req.Path == reportSendRoute || req.Path == "/v0/management"+reportSendRoute {
			return w.reports.sendNow(req)
		}
		return w.reports.manage(req)

	case managementBase + "/settings", "/v0/management" + managementBase + "/settings":
		switch req.Method {
		case "GET":
			w.mu.Lock()
			data := w.cfg.public()
			w.mu.Unlock()
			return apiJSON(200, data)
		case "PUT":
			var s settings
			if err := decodeJSON(req.Body, &s); err != nil {
				return apiError(400, err.Error())
			}
			if s.QuotaRemainingThresholds == nil || s.Webhooks == nil {
				return apiError(400, "quotaRemainingThresholds and webhooks must be arrays")
			}
			data, status, err := w.replace(s)
			if err != nil {
				return apiError(status, err.Error())
			}
			return apiJSON(status, data)
		default:
			return apiError(405, "method not allowed")
		}

	case managementBase + "/test-connection", "/v0/management" + managementBase + "/test-connection":
		if req.Method != "POST" {
			return apiError(405, "method not allowed")
		}
		var input struct {
			WebhookID string `json:"webhookId"`
		}
		if err := decodeJSON(req.Body, &input); err != nil || input.WebhookID == "" {
			return apiError(400, "webhookId is required")
		}
		w.mu.Lock()
		found := slices.IndexFunc(w.cfg.Webhooks, func(r webhook) bool { return r.ID == input.WebhookID })
		var destination webhook
		if found >= 0 {
			destination = w.cfg.Webhooks[found]
		}
		w.mu.Unlock()
		if found < 0 {
			return apiError(404, "webhook not found")
		}
		return apiJSON(200, w.testConnection(destination))

	default:
		return apiError(404, "route not found")
	}
}

type accountReadResult struct {
	Status  string   `json:"status"`
	Names   []string `json:"names"`
	Message string   `json:"message,omitempty"`
}

type deliveryResult struct {
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

type testResult struct {
	AccountRead accountReadResult `json:"accountRead"`
	Delivery    deliveryResult    `json:"delivery"`
}

func (w *watcher) testConnection(destination webhook) testResult {
	ctx, cancel := context.WithTimeout(w.ctx, 10*time.Second)
	accounts, err := w.cpa.accounts(ctx)
	cancel()
	read := accountReadResult{Names: []string{}}
	lines := []string{}
	switch {
	case err != nil:
		read.Status = "error"
		read.Message = messageText("readFailed")
	case len(accounts) == 0:
		read.Status = "empty"
		read.Message = messageText("empty") + "."
	default:
		read.Status = "ok"
		for _, a := range accounts {
			read.Names = append(read.Names, a.Name)
		}
		slices.Sort(read.Names)
		lines = append([]string{messageText("found")}, read.Names...)
	}
	if len(lines) == 0 {
		lines = []string{read.Message}
	}
	ctx, cancel = context.WithTimeout(w.ctx, 35*time.Second)
	defer cancel()
	status, message := w.delivery.test(ctx, destination, lines)
	return testResult{read, deliveryResult{status, message}}
}
