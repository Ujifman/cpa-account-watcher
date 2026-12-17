# Design

## Context

The reports endpoint replaces all settings and returns public recipients with IDs and next runs.

## Goals / Non-Goals

Keep one saved list and keep alert drafts independent. Scheduling and delivery rules stay unchanged.

## Decisions

Submit a copy of the proposed recipients through the existing PUT. Render the response on success. Use the shared dialog for editing and deletion so errors leave input available for retry.

## Risks / Trade-offs

Concurrent writes could overwrite changes. Disable report controls during switch requests and restore the switch on failure.
