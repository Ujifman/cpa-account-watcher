# Proposal

## Why

Event alerts report changes. Administrators also need regular updates on account availability, remaining quotas and reset times. Scheduled reports deliver this information directly to a chat.

## What Changes

- Add a Scheduled reports feature with separate Management Center settings, disabled by default.
- Configure Telegram and Rocket.Chat independently with a chat and cron expression for each recipient.
- Validate five-field cron expressions before saving. Show a clear error for invalid schedules and the next run in the selected time zone for valid ones.
- Reload account state and available quotas before scheduled delivery. Generate a PNG with CPA-style cards and a short caption. Mark unknown data explicitly.

## Capabilities

### New Capabilities

- `scheduled-account-reports` covers schedule configuration, fresh account snapshots and delivery of captioned images.

### Modified Capabilities

None. Existing event alerts and recipients retain their behavior.

## Impact

The change adds a server-side scheduler, a settings section with its own recipients and an image transport. It uses data from CLIProxyAPI and available QuotaProvider implementations. Browser rendering, public image storage and CLIProxyAPI core changes are out of scope.
