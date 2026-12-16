# Design

## Context

The first version of Account Watcher gets accounts through the Management API and reads normalized quotas through QuotaProvider. The current `pollQuotas` depends on alert thresholds and updates alert state. Alert transports support text and JSON only.

## Goals / Non-Goals

**Goals** Generate a readable snapshot with current data in the plugin, deliver it independently of alerts and protect recipient settings.

**Non-Goals** Capturing the CPA page in a browser, publishing images at public URLs, replaying missed deliveries, adding Home support or changing CPA routing and quotas.

## Decisions

1. **Separate settings.** Add a Management Center section and protected GET/PUT routes for reports. Save configuration atomically in a separate file with restricted access. Keep the existing settings format unchanged. Keep secrets on the server and exclude them from browser responses. Never forward a saved token automatically when the Rocket.Chat server changes.
2. **Cron and lifecycle.** Each recipient gets one five-field cron expression and an explicit IANA time zone that defaults to UTC. Use one server-side library such as `robfig/cron/v3` for validation and calculation. Check the field count first and reject seconds and the `TZ=` prefix. Verify that a future run exists and show it in the interface. Cancel obsolete jobs on shutdown, disablement or settings replacement. A schedule and start time identify a slot. Duplicate calls for the same slot must never create a second active run for the same recipient.
3. **Snapshot independent of alerts.** Reuse the CPA client and keep snapshot collection separate from `pollQuotas`. Reload accounts, read available status fields and query QuotaProvider even when quota thresholds are disabled. Limit concurrency, time and request frequency. Recipients scheduled in the same minute may share a fresh snapshot while retaining independent delivery. Calculate the interval to the normalized `ResetsAt` from the fixed snapshot time. Avoid model requests and never retain raw request or response bodies.
4. **Cards and caption.** Render a PNG in memory with Go using the approved CPA layout and embedded Cyrillic support. Each card shows provider, plan, email or safe display name, status and model pause. For each window, show the remaining percentage and a proportional bar in green at 70% or more, amber from 30% to below 70%, and red below 30%. Mark missing values explicitly and leave the bar unfilled. Show resets as an absolute time in the recipient's time zone and an interval from the snapshot. Wrap long login names and split large cards across pages, repeating account identification. Keep statistics and time in the caption and number the pages.
5. **Subscription and payment dates.** Read the plan and tier from normalized `QuotaSubscription`, falling back to `id_token.plan_type` for Codex. Use only the projected Codex field `id_token.chatgpt_subscription_active_until` for the date labeled "Subscription active until". Never extract claims from a raw token. CPA v8.1.20 does not confirm the next payment date. Without a validity date, mark the next payment as unavailable. Never substitute `account`, keys, provider responses, OAuth expiration or a reset date.
6. **Direct upload.** Telegram receives PNG files through multipart `sendPhoto` with `chat_id` and a caption. Upload the file to Rocket.Chat through `rooms.media/{rid}` and publish it with a caption through `rooms.mediaConfirm/{rid}/{fileId}`. Store the HTTPS server URL, room ID, user ID and token. Never follow redirects with credentials. Use the dedicated file transport and keep regular Rocket.Chat webhooks for text.

## Risks / Trade-offs

- The `credentials` endpoint exposes only some entries. It omits upstream keys from YAML in CPA v8.1.20. Quota percentages require compatible QuotaProvider implementations.
- Some sources omit reset times or confirmed numeric balances. Show partial or unknown quota data. Before supporting a source, verify that its API never substitutes zero for a missing value.
- Platforms limit image and caption sizes. Generate readable pages within those limits and record partial delivery explicitly.
- Rocket.Chat controls file access. Private reports require file protection and access restricted to room members. The service user needs upload permission.
- A chat may accept a file without returning a response. Repeating publication in that case risks duplicates. Distinguish an uncertain result from a definite rejection and never retry ambiguous confirmations automatically.

## Migration Plan

Reports start disabled on new installations and upgrades. Installation commands and existing alert settings stay unchanged. Users can disable the section without reinstalling the plugin.

## Sources

- [CLIProxyAPI v8.1.20 schemas](https://raw.githubusercontent.com/router-for-me/CLIProxyAPI/v8.1.20/sdk/pluginapi/types.go)
- [Cron library](https://github.com/robfig/cron)
- [Telegram Bot API sendPhoto](https://core.telegram.org/bots/api#sendphoto)
- [Rocket.Chat file upload](https://developer.rocket.chat/apidocs/upload-media-files-to-a-room)
- [Publishing a file in a Rocket.Chat room](https://developer.rocket.chat/apidocs/check-uploaded-file)
- [Access to uploaded Rocket.Chat files](https://docs.rocket.chat/docs/file-storage)
