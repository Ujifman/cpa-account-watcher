package main

/*
#include <stdint.h>
#include <stdlib.h>

typedef struct {
	void *ptr;
	size_t len;
} cliproxy_buffer;

typedef struct {
	uint32_t abi_version;
	void *host_ctx;
	int (*call)(void *, const char *, const uint8_t *, size_t, cliproxy_buffer *);
	void (*free_buffer)(void *, size_t);
} cliproxy_host_api;

typedef int (*cliproxy_plugin_call_fn)(char *, uint8_t *, size_t, cliproxy_buffer *);
typedef void (*cliproxy_plugin_free_fn)(void *, size_t);
typedef void (*cliproxy_plugin_shutdown_fn)(void);

typedef struct {
	uint32_t abi_version;
	cliproxy_plugin_call_fn call;
	cliproxy_plugin_free_fn free_buffer;
	cliproxy_plugin_shutdown_fn shutdown;
} cliproxy_plugin_api;

extern int cliproxyPluginCall(char *, uint8_t *, size_t, cliproxy_buffer *);
extern void cliproxyPluginFree(void *, size_t);
extern void cliproxyPluginShutdown(void);
*/
import "C"

import (
	"encoding/json"
	"errors"
	"math"
	"unsafe"
)

// Контракт CLIProxyAPI v8.1.20 (8aaf875c8dddf577d47f57b01206bdffa255ddbb).
const cpaABIVersion = 1

func main() {}

//export cliproxy_plugin_init
func cliproxy_plugin_init(host *C.cliproxy_host_api, plugin *C.cliproxy_plugin_api) C.int {
	if host == nil || host.abi_version != cpaABIVersion || plugin == nil {
		return 1
	}
	plugin.abi_version = cpaABIVersion
	plugin.call = C.cliproxy_plugin_call_fn(C.cliproxyPluginCall)
	plugin.free_buffer = C.cliproxy_plugin_free_fn(C.cliproxyPluginFree)
	plugin.shutdown = C.cliproxy_plugin_shutdown_fn(C.cliproxyPluginShutdown)
	return 0
}

//export cliproxyPluginCall
func cliproxyPluginCall(method *C.char, request *C.uint8_t, requestLen C.size_t, response *C.cliproxy_buffer) C.int {
	if response == nil {
		return 1
	}
	response.ptr, response.len = nil, 0
	var payload []byte
	var status C.int
	switch {
	case method == nil:
		payload, status = abiError("invalid_method", "method is required"), 1
	case requestLen > math.MaxInt32 || (requestLen != 0 && request == nil):
		payload, status = abiError("invalid_request", "invalid request buffer"), 1
	default:
		raw := C.GoBytes(unsafe.Pointer(request), C.int(requestLen))
		result, ok := abiDispatch(C.GoString(method), raw, pluginCall)
		payload = result
		if !ok {
			status = 1
		}
	}
	response.ptr = C.CBytes(payload)
	response.len = C.size_t(len(payload))
	return status
}

//export cliproxyPluginFree
func cliproxyPluginFree(ptr unsafe.Pointer, size C.size_t) {
	C.free(ptr)
}

//export cliproxyPluginShutdown
func cliproxyPluginShutdown() {
	defer func() { _ = recover() }()
	pluginShutdown()
}

func abiDispatch(method string, raw json.RawMessage, call func(string, json.RawMessage) (any, error)) (payload []byte, ok bool) {
	defer func() {
		if recover() != nil {
			payload, ok = abiError("plugin_panic", "plugin call panicked"), false
		}
	}()
	if method == "" {
		return abiError("invalid_method", "method is required"), false
	}
	result, err := call(method, raw)
	if errors.Is(err, errors.ErrUnsupported) {
		return abiError("unsupported_method", "unsupported method"), false
	}
	if err != nil {
		// Хост пишет диагностические ошибки RPC в лог.
		return abiError("plugin_error", "plugin call failed"), false
	}
	if result == nil {
		result = struct{}{}
	}
	payload, err = json.Marshal(struct {
		OK     bool `json:"ok"`
		Result any  `json:"result"`
	}{true, result})
	if err != nil {
		return abiError("invalid_result", "cannot encode plugin result"), false
	}
	return payload, true
}

func abiError(code, message string) []byte {
	raw, _ := json.Marshal(struct {
		OK    bool              `json:"ok"`
		Error map[string]string `json:"error"`
	}{false, map[string]string{"code": code, "message": message}})
	return raw
}
