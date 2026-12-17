# Design

## Context

The settings API replaces an entire configuration on each write. Administrators may be editing thresholds or report schedules when they save or remove a recipient.

## Goals / Non-Goals

Keep independent edits local and make the result of each test visible. The live alert rules and the delivery protocol remain unchanged.

## Decisions

- Combine the intended recipient change with saved settings. Update the displayed list after a successful response. Keep the dialog open on failure so the operator can correct the input.
- Track each alert test by recipient ID. Ignore a late result after editing or removing that recipient. Show delivery status before the account list and distinguish partial acceptance from a failed account read.
- Filter browser time zones locally. Include UTC and the previously saved zone so existing aliases remain selectable. The server validates the chosen zone.

## Risks / Trade-offs

Acceptance confirms the destination API response. It cannot confirm that a person saw the message. Concurrent edits from separate browser sessions still follow the existing whole-configuration write semantics.
