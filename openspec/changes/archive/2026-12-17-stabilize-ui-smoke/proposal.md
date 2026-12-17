# Proposal

## Why

GitHub Actions can fail during Chrome profile removal or check Telegram before the current save completes.

## What Changes

Synchronize the smoke test with the current save and retry transient profile cleanup failures.

## Capabilities

### New Capabilities

### Modified Capabilities

## Impact

Only the Node and browser test harnesses change.
