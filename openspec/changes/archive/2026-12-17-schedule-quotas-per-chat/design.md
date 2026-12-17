# Design

## Context

The scheduler and next-run calculation both checked a global flag independent of the chat pause.

## Goals / Non-Goals

Make a saved active chat sufficient for delivery. Keep alert thresholds, PNG rendering and manual sends unchanged.

## Decisions

Accept the old enabled field on input only. Omit it from new files, requests and API responses. Filter paused recipients in both the scheduler and the public view. Preserve existing IDs, credentials and time zones.

## Risks / Trade-offs

An upgrade resumes unpaused chats even if previously suspended globally. Explain this in the README and test startup with a legacy file containing active and paused recipients.
