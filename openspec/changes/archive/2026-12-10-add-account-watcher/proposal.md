# Proposal

## Why

Individual CLIProxyAPI account failures can go unnoticed while the proxy serves traffic through other accounts. Administrators need alerts for rising failure counts, partial unavailability and approaching quota exhaustion.

## What Changes

- Add a native Account Watcher plugin with Management Center settings.
- Count failures per upstream account over a configurable sliding window and alert at the threshold. Independently detect an actual pause of at least one model.
- Alert when remaining quota crosses any of up to ten percentage thresholds.
- Deliver events to a webhook list supporting JSON, Telegram and Rocket.Chat. Provide Test Connection for each recipient with the display names of detected accounts.

## Capabilities

### New Capabilities

- `account-health-alerts` covers account failure thresholds and observed model pauses.
- `quota-threshold-alerts` covers thresholds for available account quota windows.
- `webhook-notifications` covers Management Center settings, delivery and recipient testing.

### Modified Capabilities

None.

## Impact

The plugin uses the CLIProxyAPI SDK and available telemetry, a protected Management Center page and outbound HTTPS requests. Routing changes, quota resets, synthetic model requests and CLIProxyAPI core changes are outside this proposal.
