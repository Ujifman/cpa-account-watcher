# Proposal

## Why

Waiting three seconds for a tooltip slows down administrators who need to check what a control does.

## What Changes

Show help after one second of continuous hover or keyboard focus. Keep the timer running while the pointer moves within a control.

## Capabilities

### New Capabilities

### Modified Capabilities

- `contextual-ui-help` covers the one-second delay and how moving between controls affects it.

## Impact

The change affects the embedded interface in `src/ui.html` and its browser tests. The management API and stored settings stay unchanged.
