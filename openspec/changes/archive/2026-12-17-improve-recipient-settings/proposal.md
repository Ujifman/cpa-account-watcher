# Proposal

## Why

Testing a saved recipient could appear to do nothing after an unrelated edit. A second save was also easy to miss after adding a recipient. Operators need to know whether the destination accepted their test and which settings have taken effect.

## What Changes

- Save an alert recipient from its dialog and save thresholds separately.
- Show test progress, acceptance and errors under the selected recipient.
- Confirm removal of alert recipients and report chats before saving the deletion.
- Filter the time zone dropdown by city or region when scheduling a report.

## Capabilities

### Modified Capabilities

- `webhook-notifications` covers recipient editing, deletion and test feedback.
- `scheduled-account-reports` covers chat deletion and time zone selection.

## Impact

The embedded UI uses the existing Management API. Browser tests cover the interactions and the offline CPA integration test exercises Telegram text delivery.
