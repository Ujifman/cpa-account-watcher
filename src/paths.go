package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const dataDirEnv = "ACCOUNT_WATCHER_DATA_DIR"
const dataFolder = pluginID

// A Go shared library may have an empty os.Args. Read the host's Linux
// command line to locate the same configuration as CPA.
func cpaConfigPath() string {
	args := os.Args
	if raw, err := os.ReadFile("/proc/self/cmdline"); err == nil && len(raw) != 0 {
		args = strings.Split(string(bytes.TrimSuffix(raw, []byte{0})), "\x00")
	}
	return configFromArgs(args)
}

func configFromArgs(args []string) string {
	path := "config.yaml"
	for i := 1; i < len(args); i++ {
		flag, value, inline := strings.Cut(args[i], "=")
		if flag == "--" {
			break
		}
		if flag != "-config" && flag != "--config" {
			continue
		}
		if !inline && i+1 < len(args) {
			i++
			value = args[i]
		}
		if value != "" {
			path = value
		}
	}
	return path
}

// CPA sends only plugins.configs.<id> in config_yaml at registration.
func dataDirectory(config string, raw json.RawMessage) (string, error) {
	if dir := os.Getenv(dataDirEnv); dir != "" {
		return filepath.Abs(dir)
	}
	var request struct {
		Config []byte `json:"config_yaml"`
	}
	var instance struct {
		DataDir string `yaml:"data-dir"`
	}
	if len(raw) != 0 && json.Unmarshal(raw, &request) != nil ||
		yaml.Unmarshal(request.Config, &instance) != nil {
		return "", errors.New("invalid plugin configuration")
	}
	if dir := strings.TrimSpace(instance.DataDir); dir != "" {
		return absolutePath(dir)
	}

	var cfg struct {
		Plugins struct {
			Dir string `yaml:"dir"`
		} `yaml:"plugins"`
	}
	content, err := os.ReadFile(config)
	if err != nil {
		return "", err
	}
	if yaml.Unmarshal(content, &cfg) != nil {
		return "", errors.New("invalid CPA configuration")
	}
	root := strings.TrimSpace(cfg.Plugins.Dir)
	if root == "" {
		root = "plugins"
	}
	root, err = absolutePath(root)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "data", dataFolder), nil
}

// Match CPA's ResolvePluginsDir, including service HOME and relative paths.
func absolutePath(path string) (string, error) {
	if strings.HasPrefix(path, "~") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, strings.ReplaceAll(strings.TrimLeft(path[1:], "/\\"), "\\", "/"))
	}
	return filepath.Abs(path)
}
