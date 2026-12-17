package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestConfigFromArgs(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "config.yaml"},
		{[]string{"cpa", "-config", "/etc/cpa/server.yaml"}, "/etc/cpa/server.yaml"},
		{[]string{"cpa", "--config", "my config.yml"}, "my config.yml"},
		{[]string{"cpa", "-config=custom/a=b.yaml"}, "custom/a=b.yaml"},
		{[]string{"cpa", "-config", "first", "--config=last"}, "last"},
		{[]string{"cpa", "--", "-config", "ignored"}, "config.yaml"},
	} {
		if got := configFromArgs(tc.args); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.args, got, tc.want)
		}
	}
}

func TestStoragePaths(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)
	t.Setenv(dataDirEnv, "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := filepath.Join(home, "service.yaml")
	for _, tc := range []struct{ root, want string }{
		{"", filepath.Join(cwd, "plugins")},
		{"  ", filepath.Join(cwd, "plugins")},
		{"local plugins", filepath.Join(cwd, "local plugins")},
		{"~/library", filepath.Join(home, "library")},
		{"/srv/cpa/plugins", "/srv/cpa/plugins"},
	} {
		if err := os.WriteFile(cfg, []byte("plugins:\n  dir: '"+tc.root+"'\n"), 0600); err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(tc.want, "data", dataFolder)
		if got, err := loadRuntimeConfig(cfg, nil); err != nil || got.dataDir != want {
			t.Errorf("root %q: got %q, %v, want %q", tc.root, got.dataDir, err, want)
		}
	}
	raw, err := json.Marshal(map[string][]byte{"config_yaml": []byte("enabled: true\ndata-dir: chosen")})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := loadRuntimeConfig(cfg, raw); err != nil || got.dataDir != filepath.Join(cwd, "chosen") {
		t.Fatalf("instance data-dir: %q, %v", got.dataDir, err)
	}
	t.Setenv(dataDirEnv, "env directory")
	if got, err := loadRuntimeConfig(cfg, raw); err != nil || got.dataDir != filepath.Join(cwd, "env directory") {
		t.Fatalf("environment override: %q, %v", got.dataDir, err)
	}
}

func TestBrokenConfigDoesNotRedirectData(t *testing.T) {
	t.Setenv(dataDirEnv, "")
	cfg := filepath.Join(t.TempDir(), "broken.yaml")
	if _, err := loadRuntimeConfig(cfg, nil); err == nil {
		t.Fatal("missing configuration was ignored")
	}
	if err := os.WriteFile(cfg, []byte("plugins: ["), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadRuntimeConfig(cfg, nil); err == nil {
		t.Fatal("invalid configuration was ignored")
	}
}
