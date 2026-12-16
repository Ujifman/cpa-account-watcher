# Design

## Context

Account Watcher is a standalone native plugin for CLIProxyAPI v8. CLIProxyAPI maintains account and model state, but data coverage varies by host version, provider and operating mode. The first version targets standalone CPA. The development plan includes testing against a specific CPA release and listing verified providers.

## Goals / Non-Goals

**Goals** Separate telemetry collection, transition detection and delivery. Test rules against synthetic sequences without sending real requests to models or chats.

**Non-Goals** Overriding routing, resetting limits, inferring remaining quota from request tokens without provider data or supporting distributed Home mode.

## Decisions

1. **Native Go plugin.** Use the CLIProxyAPI C ABI through the SDK with a separate rules package, host adapter and delivery dispatcher. A sidecar is easier to isolate but lacks a native page and direct access to event callbacks. Manage background tasks during startup, configuration reload and shutdown.
2. **Account health.** For accurate sliding windows, prefer `usage.handle` with a timestamp, execution identifier and `auth_id` or `auth_index`. Deduplicate by execution identifier. Multiple attempts can share the incoming request's `trace_id`. Exclude events without reliable account attribution, client cancellations and `request_scoped` errors. Never copy client keys, headers or bodies. Verify actual retries, failover and streaming responses on the pinned version. Keep `recent_requests` aggregates separate from individual events because they lack precise attempt timestamps and may double-count failures. If an executor omits individual errors, report the coverage gap instead of assuming no errors occurred.
3. **Observed pauses and quotas.** Unless the SDK documents an equivalent callback, read active `scope=model` pauses from the `cooldowns` snapshot at `GET /v8/management/credentials` or its compatibility route `GET /v0/management/auth-files`. Access the Management API locally with a key from server configuration or the environment. Keep the key out of the browser. Distinguish an empty snapshot, an unknown snapshot and an expired pause. Query the configured QuotaProvider through `POST /v8/management/plugins/<id>/quota` with `auth_index`. Convert numeric `remainingFraction` values in `groups[].buckets[]` to percentages. Mark quota as unobservable without a suitable source. Bound polling frequency and retain freshness metadata. Convert usage percentages to remaining percentages. A local cooldown provides no percentage measurement. This version excludes direct calls to private provider APIs.
4. **Transitions and delivery.** Index state by a stable account identifier and, for quotas, a window identifier. Emit production events only on state changes. Keep network waits out of the input callback, isolate recipients and bound timeouts. Retry transient errors a limited number of times for the failed recipient only. Respect Retry-After within the retry budget. Store only the minimum state and threshold history needed, excluding secrets. Retrying an unconfirmed delivery after a timeout may post a duplicate.
5. **Management Center.** Serve only the interface on the resource page. Use protected plugin HTTP routes to read and save settings and run Test Connection. Store each recipient's type and parameters in the webhook list. Send only required event fields in public JSON. Send `chat_id` and `text` to Telegram and `text` to Rocket.Chat. For tests, fetch fresh accounts through the monitoring adapter. Split long lists to fit channel limits and report delivery and retrieval separately.
6. **Secrets and outbound requests.** Mask URLs containing tokens and sensitive header values. Return only safe fields when reading settings through the plugin API. Validate destinations, disable automatic redirects and keep secrets out of browser and server logs. Restrict the built-in Telegram Bot API to its known server. Allow administrators to configure a private Rocket.Chat HTTPS address.

## Risks / Trade-offs

- Some providers lack a fractional balance or a separate structured window. Display missing data as unavailable and reserve 0% for confirmed exhaustion.
- Polls can miss a pause that starts and ends between observations. Verify frequency and observed coverage on the target release without promising detection of every brief transition.
- Successful fallback hides the initial error from the client. Integration tests must verify attribution to the first account using the attempt event because the final HTTP response cannot establish attribution.
- Webhook acceptance cannot prove a user saw the message. Test Connection reports acceptance and the administrator checks the chat for delivery.

## Migration Plan

Install on a supported standalone build with plugin support, configure recipients in Management Center, run Test Connection and enable production rules. To roll back, disable the plugin. Upstream accounts and routing rules stay unchanged.

## Sources

- [CLIProxyAPI Plugin Development](https://cliproxyapi.gh.miniasp.com/plugin/development.html)
- [usage.handle event adapter](https://github.com/router-for-me/CLIProxyAPI/blob/main/internal/pluginhost/adapters_usage_translation.go#L570-L605)
- [CLIProxyAPI Usage event model](https://github.com/router-for-me/CLIProxyAPI/blob/main/sdk/cliproxy/usage/manager.go)
- [Account and cooldown snapshots](https://github.com/router-for-me/CLIProxyAPI/blob/main/internal/api/handlers/management/auth_files.go#L2397-L2469)
- [Normalized CLIProxyAPI quotas](https://github.com/router-for-me/CLIProxyAPI/blob/main/internal/api/handlers/management/plugin_quota.go)
- [Rocket.Chat Incoming Webhook](https://developer.rocket.chat/apidocs/execute-incoming-webhook)
- [Telegram Bot API sendMessage](https://core.telegram.org/bots/api#sendmessage)
