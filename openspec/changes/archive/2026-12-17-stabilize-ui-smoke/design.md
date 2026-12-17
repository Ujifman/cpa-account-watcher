# Design

## Context

A queued close event can belong to a previous dialog. Chrome profile files can change while shutdown finishes.

## Goals / Non-Goals

Preserve the real submit click and all delivery assertions. Leave plugin behavior unchanged.

## Decisions

Observe the open attribute of the active editor instead of trusting queued events. Use asynchronous recursive removal with bounded retries so each attempt can rescan the profile.

## Risks / Trade-offs

A persistent cleanup failure must remain visible and fail the run. The existing timeout bounds the dialog wait.
