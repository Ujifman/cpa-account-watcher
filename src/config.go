package main

import (
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Separate presence from zero values. An explicit empty host or disabled
// TLS in server takes precedence over the corresponding legacy setting.
type serverSettings struct {
	Host *string `yaml:"host"`
	Port *int    `yaml:"port"`
	TLS  struct {
		Enable *bool `yaml:"enable"`
	} `yaml:"tls"`
}

type runtimeConfig struct {
	dataDir, listenerURL string
}

// Read the plugin root and listener from the same host configuration.
// Neither the UI nor the plugin's own YAML can grant access to another IP.
func loadRuntimeConfig(path string, raw json.RawMessage) (runtimeConfig, error) {
	dir, err := dataDirectoryOverride(raw)
	if err != nil {
		return runtimeConfig{}, err
	}
	content, err := os.ReadFile(path)
	if err != nil {
		if dir != "" && errors.Is(err, os.ErrNotExist) {
			// A deployment without a local file can still use an explicit
			// directory and a loopback URL. Do not guess where to send a key.
			return runtimeConfig{dataDir: dir}, nil
		}
		return runtimeConfig{}, err
	}
	var cfg struct {
		Legacy  serverSettings `yaml:",inline"`
		Server  serverSettings `yaml:"server"`
		Plugins struct {
			Dir string `yaml:"dir"`
		} `yaml:"plugins"`
	}
	if yaml.Unmarshal(content, &cfg) != nil {
		return runtimeConfig{}, errors.New("invalid CPA configuration")
	}
	if dir == "" {
		dir, err = defaultDataDirectory(cfg.Plugins.Dir)
		if err != nil {
			return runtimeConfig{}, err
		}
	}
	return runtimeConfig{dataDir: dir, listenerURL: listenerURL(cfg.Legacy, cfg.Server)}, nil
}

func listenerURL(legacy, server serverSettings) string {
	host, port, tls := "", 8317, false
	for _, cfg := range []serverSettings{legacy, server} {
		if cfg.Host != nil {
			host = strings.TrimSpace(*cfg.Host)
		}
		if cfg.Port != nil {
			port = *cfg.Port
		}
		if cfg.TLS.Enable != nil {
			tls = *cfg.TLS.Enable
		}
	}
	if port < 1 || port > 65535 {
		return ""
	}
	switch {
	case host == "" || host == "0.0.0.0":
		host = "127.0.0.1"
	case strings.EqualFold(host, "localhost"):
		host = "localhost"
	default:
		addr, err := netip.ParseAddr(host)
		if err != nil || addr.Zone() != "" || addr.IsMulticast() {
			return ""
		}
		if addr.IsUnspecified() {
			addr = netip.IPv6Loopback()
		}
		host = addr.String()
	}
	scheme := "http"
	if tls {
		scheme = "https"
	}
	return scheme + "://" + net.JoinHostPort(host, strconv.Itoa(port))
}
