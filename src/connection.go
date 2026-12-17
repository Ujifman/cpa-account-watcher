package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const connectionRoute = managementBase + "/connection"
const connectionFile = "connection.json"

type connectionSettings struct {
	URL string `json:"url,omitempty"`
	Key string `json:"key"`
}

func (c *cpaClient) loadConnection(path string) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var saved connectionSettings
	if err != nil || decodeJSON(raw, &saved) != nil || strings.TrimSpace(saved.Key) == "" {
		return errors.New("cannot read Account Watcher connection settings")
	}
	saved.Key = strings.TrimSpace(saved.Key)
	saved.URL = strings.TrimRight(strings.TrimSpace(saved.URL), "/")
	c.saved = saved
	return nil
}

func (c *cpaClient) connection() (connectionSettings, string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	conn := c.saved
	if conn.URL == "" {
		conn.URL = c.baseURL
	}
	if conn.Key != "" {
		return conn, "settings"
	}
	if c.envKey != "" {
		conn.Key = c.envKey
		return conn, "environment"
	}
	return conn, "missing"
}

func (w *watcher) manageConnection(req managementRequest) managementResponse {
	cpa, ok := w.cpa.(*cpaClient)
	if !ok {
		return apiError(503, "CPA client unavailable")
	}
	switch req.Method {
	case "GET":
	case "PUT":
		var input struct {
			URL   *string `json:"url"`
			Key   string  `json:"key"`
			Clear bool    `json:"clear"`
		}
		if decodeJSON(req.Body, &input) != nil {
			return apiError(400, "Некорректные настройки подключения.")
		}
		key := strings.TrimSpace(input.Key)
		if (input.Clear && (key != "" || input.URL != nil)) || (!input.Clear && key == "") {
			return apiError(400, "Укажите ключ управления или выберите удаление.")
		}
		var next connectionSettings
		if !input.Clear {
			current, _ := cpa.connection()
			next = connectionSettings{Key: key, URL: current.URL}
			if input.URL != nil {
				next.URL = strings.TrimRight(strings.TrimSpace(*input.URL), "/")
			}
			if err := cpa.validateCPAURL(next.URL); err != nil {
				return apiError(400, err.Error())
			}
			// Validate with an isolated client so a rejected key never reaches polling or scheduled reports.
			candidate := newCPA(next.URL, next.Key)
			candidate.listenerURL = cpa.listenerURL
			candidate.client = cpa.client
			ctx, cancel := context.WithTimeout(w.ctx, 10*time.Second)
			_, err := candidate.accounts(ctx)
			cancel()
			if err != nil {
				return apiError(400, "Не удалось прочитать аккаунты CPA по адресу "+next.URL+". Проверьте ключ, порт и протокол.")
			}
			// The UI echoes the displayed URL even when only the key changes.
			// Keep following the service address unless a custom URL was chosen.
			if next.URL == cpa.baseURL {
				next.URL = ""
			}
		}

		w.saveMu.Lock()
		defer w.saveMu.Unlock()
		if w.ctx.Err() != nil {
			return apiError(503, "Account Watcher is stopping")
		}
		path := filepath.Join(filepath.Dir(w.path), connectionFile)
		if input.Clear {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return apiError(500, "Не удалось удалить сохранённый ключ.")
			}
		} else if err := savePrivateJSON(path, next); err != nil {
			return apiError(500, "Не удалось сохранить ключ. Проверьте права на каталог данных.")
		}
		cpa.mu.Lock()
		cpa.saved = next
		cpa.mu.Unlock()
	default:
		return apiError(405, "method not allowed")
	}
	conn, source := cpa.connection()
	if cpa.validateCPAURL(conn.URL) != nil {
		conn.URL = ""
	}
	return apiJSON(200, map[string]string{"source": source, "url": conn.URL, "dataDir": filepath.Dir(w.path)})
}
