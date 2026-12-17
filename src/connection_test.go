package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCPAListenerRestriction(t *testing.T) {
	client := newCPA("http://127.0.0.1:8317", "")
	for _, address := range []string{"http://127.0.0.1:8317", "https://localhost", "http://[::1]:9417"} {
		if err := client.validateCPAURL(address); err != nil {
			t.Errorf("loopback %s rejected: %v", address, err)
		}
	}
	for _, address := range []string{"http://192.0.2.77:8317", "https://example.invalid", "http://0.0.0.0:8317", "http://[::]:8317"} {
		client.listenerURL = address
		if client.validateCPAURL(address) == nil {
			t.Errorf("non-local listener %s accepted", address)
		}
	}
}

func TestCPAInterfaceRequiresExactListener(t *testing.T) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range addrs {
		network, ok := addr.(*net.IPNet)
		if !ok || !network.IP.IsGlobalUnicast() {
			continue
		}
		host := net.JoinHostPort(network.IP.String(), "8317")
		address := "http://" + host
		client := newCPA(address, "")
		if client.validateCPAURL(address) == nil {
			t.Fatal("address accepted without a configured listener")
		}
		ip := network.IP.String()
		client.listenerURL = listenerURL(serverSettings{}, serverSettings{Host: &ip})
		if err := client.validateCPAURL(address); err != nil {
			t.Fatal(err)
		}
		for _, other := range []string{"https://" + host, "http://" + net.JoinHostPort(network.IP.String(), "8318"), address + "/api", address + "?x"} {
			if client.validateCPAURL(other) == nil {
				t.Errorf("unexpected listener accepted: %s", other)
			}
		}
		return
	}
	t.Skip("no non-loopback network interface")
}

func TestLegacyConnectionUsesConfiguredAddress(t *testing.T) {
	path := filepath.Join(t.TempDir(), connectionFile)
	if err := os.WriteFile(path, []byte(`{"key":"legacy"}`), 0600); err != nil {
		t.Fatal(err)
	}
	client := newCPA("http://127.0.0.1:9417", "env-key")
	if err := client.loadConnection(path); err != nil {
		t.Fatal(err)
	}
	if conn, _ := client.connection(); conn.URL != "http://127.0.0.1:9417" || conn.Key != "legacy" {
		t.Fatal("legacy connection did not retain the saved key and configured address")
	}
}

func TestSavingDefaultConnectionFollowsListener(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"files":[]}`))
	}))
	defer server.Close()
	dir := t.TempDir()
	client := newCPA(server.URL, "")
	client.listenerURL = server.URL
	w, err := newWatcher(filepath.Join(dir, "settings.json"), client, newDelivery())
	if err != nil {
		t.Fatal(err)
	}
	defer w.stop()
	body := []byte(`{"key":"saved-secret","url":"` + server.URL + `"}`)
	result := w.manage(managementRequest{"PUT", connectionRoute, body})
	if result.StatusCode != 200 || !bytes.Contains(result.Body, []byte(server.URL)) || bytes.Contains(result.Body, []byte("secret")) {
		t.Fatalf("unexpected connection response, status %d", result.StatusCode)
	}

	restarted := newCPA("https://[::1]:9001", "")
	if err := restarted.loadConnection(filepath.Join(dir, connectionFile)); err != nil {
		t.Fatal(err)
	}
	if conn, source := restarted.connection(); conn.URL != restarted.baseURL || conn.Key != "saved-secret" || source != "settings" {
		t.Fatal("saving the default URL pinned it or lost the management key")
	}
}

func TestBackgroundKeyLifecycle(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer saved-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"files":[]}`))
	}))
	defer server.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, connectionFile)
	client := newCPA("http://127.0.0.1:1", "env-secret")
	w, err := newWatcher(filepath.Join(dir, "settings.json"), client, newDelivery())
	if err != nil {
		t.Fatal(err)
	}
	defer w.stop()
	request := func(method, body string, status int) {
		t.Helper()
		result := w.manage(managementRequest{method, connectionRoute, []byte(body)})
		if result.StatusCode != status || bytes.Contains(result.Body, []byte("secret")) {
			t.Fatalf("unexpected connection response, status %d", result.StatusCode)
		}
		var data map[string]string
		if status == 200 && (json.Unmarshal(result.Body, &data) != nil || data["dataDir"] != dir) {
			t.Fatal("connection response must show the active data directory")
		}
	}
	request("GET", "", 200)
	request("PUT", `{"key":"saved-secret","dataDir":"/other"}`, 400)
	request("PUT", `{"key":"saved-secret","url":"`+server.URL+`/"}`, 200)
	request("PUT", `{"key":"saved-secret","url":"https://example.invalid"}`, 400)
	if conn, _ := client.connection(); conn.URL != server.URL {
		t.Fatal("management URL not applied or overwritten after rejection")
	}
	request("GET", "", 200)
	request("PUT", `{"key":"wrong-secret"}`, 400)
	request("PUT", `{"key":""}`, 400)
	if conn, source := client.connection(); conn.Key != "saved-secret" || source != "settings" {
		t.Fatal("a rejected key changed active credentials")
	}
	restarted := newCPA("http://127.0.0.1:1", "env-secret")
	if err := restarted.loadConnection(path); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.accounts(t.Context()); err != nil {
		t.Fatal("saved key did not survive restart")
	}
	request("PUT", `{"clear":true}`, 200)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("saved key was not removed")
	}
	if conn, source := client.connection(); conn.URL != "http://127.0.0.1:1" || conn.Key != "env-secret" || source != "environment" {
		t.Fatal("environment key did not resume")
	}
}
