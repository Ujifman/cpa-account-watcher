# Proposal

## Why

Some Account Watcher fields, such as cron expressions and Rocket.Chat tokens, need more explanation than a label can provide. The effects of actions can also be unclear. A nearby tooltip lets administrators configure the plugin without leaving the page.

## What Changes

- Add small question mark icons to fields and actions for connections, rules, webhooks and scheduled reports.
- Explain the purpose, format and effects of each control, including how to save secrets and send test messages.
- Show tooltips on hover, focus or activation and dismiss them without changing the form.

## Capabilities

### New Capabilities

- `contextual-ui-help` provides contextual help for Account Watcher settings.

### Modified Capabilities

None. Connection, alert and reporting behavior remains unchanged.

## Impact

The change updates the embedded plugin interface and adds a browser test. The API, configuration and dependencies stay unchanged.
