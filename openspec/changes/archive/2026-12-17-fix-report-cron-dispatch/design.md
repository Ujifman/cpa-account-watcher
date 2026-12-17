# Design

## Context

The scheduler stores one next run per chat and serializes manual and scheduled deliveries by ID.

## Goals / Non-Goals

Allow a short manual send to finish before starting a due report. Keep the existing one-minute limit and avoid retries of ambiguous network outcomes.

## Decisions

Retain the due timestamp while the chat is sending manually. Wake the loop on completion and cap the wait at expiry. Recompute from the start of the current minute when the stored timestamp has expired. Use the existing per-chat lock to prevent duplicate starts.

## Risks / Trade-offs

A changed or disabled schedule must discard pending work. A long-running manual send can still outlast the eligible minute. Log outcomes using only delivery type, scheduled time and status.
