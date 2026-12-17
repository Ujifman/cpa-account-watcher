package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestListenerFromCPAConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "custom.yaml")
	t.Setenv(dataDirEnv, dir)
	for _, tc := range []struct{ config, want string }{
		{"plugins: {}", "http://127.0.0.1:8317"},
		{"server: {host: 0.0.0.0, port: 9417}", "http://127.0.0.1:9417"},
		{"server: {host: '::', port: 9417, tls: {enable: true}}", "https://[::1]:9417"},
		{"server: {host: '2001:db8::1', port: 9191}", "http://[2001:db8::1]:9191"},
		{"host: localhost\nport: 9000\ntls: {enable: true}", "https://localhost:9000"},
		{"host: 192.0.2.1\ntls: {enable: true}\nserver: {port: 9100}", "https://192.0.2.1:9100"},
		{"host: 192.0.2.1\nport: 9999\ntls: {enable: true}\nserver: {host: '', port: 8080, tls: {enable: false}}", "http://127.0.0.1:8080"},
		{"server: {host: external.invalid}", ""},
		{"server: {host: 'fe80::ab%eth0'}", ""},
		{"server: {port: 0}", ""},
		{"server: {port: 65536}", ""},
	} {
		if err := os.WriteFile(path, []byte(tc.config), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := loadRuntimeConfig(path, nil)
		if err != nil || got.listenerURL != tc.want || got.dataDir != dir {
			t.Errorf("%s: got %+v, %v, want %q", tc.config, got, err, tc.want)
		}
	}
}

func TestPluginDetectsListenerWithoutInstaller(t *testing.T) {
	pluginShutdown()
	t.Cleanup(pluginShutdown)
	t.Chdir(t.TempDir())
	t.Setenv(dataDirEnv, "")
	t.Setenv("MANAGEMENT_PASSWORD", "")
	t.Setenv("ACCOUNT_WATCHER_CPA_KEY", "")
	t.Setenv("ACCOUNT_WATCHER_DEFAULT_URL", "http://127.0.0.1:1")
	if err := os.WriteFile("config.yaml", []byte("server: {host: '::1', port: 8181, tls: {enable: true}}\nplugins: {dir: custom}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, override := range []string{"", "http://127.0.0.1:9000"} {
		t.Setenv("ACCOUNT_WATCHER_CPA_URL", override)
		if _, err := pluginCall("plugin.register", nil); err != nil {
			t.Fatal(err)
		}
		client := currentWatcher().cpa.(*cpaClient)
		const listener = "https://[::1]:8181"
		want := listener
		if override != "" {
			want = override
		}
		if conn, src := client.connection(); conn.URL != want || client.listenerURL != listener || src != "missing" {
			t.Fatalf("listener %q, URL %q, source %q", client.listenerURL, conn.URL, src)
		}
		pluginShutdown()
	}
}
