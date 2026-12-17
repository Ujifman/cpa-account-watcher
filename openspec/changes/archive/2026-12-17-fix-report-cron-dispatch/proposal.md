# Proposal

## Why

A manual send can still be active when the timer fires. Advancing the schedule before acquiring the chat drops that delivery. A delayed timer can also skip the current minute along with expired ones.

## What Changes

Preserve the current cron minute while a manual send finishes, check the current minute after a delayed wake and record scheduled dispatch outcomes without chat details.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `scheduled-account-reports` keeps a due delivery eligible within its minute.

## Impact

Only the in-process scheduler, delivery diagnostics and tests change. Existing report files and APIs stay compatible.
