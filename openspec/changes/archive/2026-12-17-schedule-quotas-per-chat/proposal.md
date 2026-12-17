# Proposal

## Why

A saved active chat can send manually yet miss every scheduled delivery because a separate global switch is off.

## What Changes

Remove the global switch, rename the tab to Scheduled quotas and schedule each active chat automatically. Keep individual pauses.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `scheduled-account-reports` uses each chat's own activation state.

## Impact

The UI, settings API, persisted report configuration and scheduler change. Existing installations with the global switch off will start sending to active chats at their next scheduled times.
