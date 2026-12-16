//go:build cpa_integration

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const storePath = "/v8/management/plugins/store"

func releaseStoreFixture(t *testing.T, dir string) *httptest.Server {
	t.Helper()
	suffix := "_" + runtime.GOOS + "_" + runtime.GOARCH + ".zip"
	packages, err := filepath.Glob(filepath.Join(dir, "account-watcher_*"+suffix))
	if err != nil || len(packages) != 1 {
		t.Fatalf("want exactly one release ZIP, got %v (%v)", packages, err)
	}
	name := filepath.Base(packages[0])
	version := strings.TrimSuffix(strings.TrimPrefix(name, "account-watcher_"), suffix)
	archive, err := os.ReadFile(packages[0])
	if err != nil {
		t.Fatal(err)
	}
	checksums, err := os.ReadFile(filepath.Join(dir, "checksums.txt"))
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(archive)
	hash := hex.EncodeToString(digest[:])
	if strings.TrimSpace(string(checksums)) != hash+"  "+name {
		t.Fatal("release checksum does not match the ZIP")
	}

	store := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/registry.json":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"schema_version": 2,
				"plugins": []any{map[string]any{
					"id": pluginID, "name": "Account Watcher", "author": "Release test",
					"description": "Local release fixture", "version": version,
					"install": map[string]any{"type": "direct", "artifacts": []any{map[string]any{
						"goos": runtime.GOOS, "goarch": runtime.GOARCH,
						"url": "https://" + r.Host + "/" + name, "sha256": hash, "size": len(archive),
					}}},
				}},
			})
		case "/" + name:
			http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(archive))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(store.Close)
	return store
}

func installReleaseFixture(t *testing.T, base, registryURL string) bool {
	t.Helper()
	if status, _ := cpaRequest(t, base, "GET", resourcePath, "", nil); status == http.StatusOK {
		t.Fatal("the plugin was already loaded before store installation")
	}

	status, body := waitForCPA(t, base, storePath)
	if status != http.StatusOK {
		t.Fatalf("store listing: %d %s", status, body)
	}
	var listing struct {
		Sources []struct{ ID, URL string }
	}
	if err := json.Unmarshal(body, &listing); err != nil {
		t.Fatal(err)
	}
	for _, source := range listing.Sources {
		if source.URL != registryURL {
			continue
		}
		path := storePath + "/" + pluginID + "/install?source=" + url.QueryEscape(source.ID)
		status, body = cpaRequest(t, base, "POST", path, "fixture-management", []byte(`{}`))
		if status != http.StatusOK {
			t.Fatalf("store install: %d %s", status, body)
		}
		var result struct {
			Status          string
			RestartRequired bool `json:"restart_required"`
		}
		if err := json.Unmarshal(body, &result); err != nil || result.Status != "installed" {
			t.Fatalf("unexpected store install response: %s (%v)", body, err)
		}
		t.Log("Installed the checksummed release ZIP through the CLIProxyAPI store")
		return result.RestartRequired
	}
	t.Fatalf("local registry missing from store listing: %s", body)
	return false
}
