//go:build cgo

package main

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestABIDispatch(t *testing.T) {
	raw := json.RawMessage(`{"config_yaml":"YTogYgo=","schema_version":12,"multi_auth_providers":true}`)
	got, ok := abiDispatch("plugin.register", raw, func(method string, payload json.RawMessage) (any, error) {
		if method != "plugin.register" || string(payload) != string(raw) {
			t.Fatalf("unexpected call: %q %s", method, payload)
		}
		return json.RawMessage(`{"schema_version":6}`), nil
	})
	if !ok || string(got) != `{"ok":true,"result":{"schema_version":6}}` {
		t.Fatalf("unexpected envelope: %v %s", ok, got)
	}
}

func TestABIDispatchErrors(t *testing.T) {
	for _, tt := range []struct {
		name string
		call func() (any, error)
		code string
	}{
		{"call error", func() (any, error) { return nil, errors.New("sensitive diagnostic") }, "plugin_error"},
		{"unsupported", func() (any, error) { return nil, errors.ErrUnsupported }, "unsupported_method"},
		{"marshal error", func() (any, error) { return func() {}, nil }, "invalid_result"},
		{"panic", func() (any, error) { panic("sensitive diagnostic") }, "plugin_panic"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := abiDispatch("plugin.quiesce", json.RawMessage(`{}`), func(string, json.RawMessage) (any, error) {
				return tt.call()
			})
			var envelope struct {
				OK    bool
				Error struct{ Code, Message string }
			}
			if json.Unmarshal(got, &envelope) != nil || ok || envelope.OK ||
				envelope.Error.Code != tt.code || envelope.Error.Message == "sensitive diagnostic" {
				t.Fatalf("unexpected envelope: %v %s", ok, got)
			}
		})
	}
}
