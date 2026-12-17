# Design

## Context

The embedded page already tracks the control that owns the tooltip.

## Goals / Non-Goals

Match the one-second delay in both CPA plugins. Keep existing tooltip text and placement.

## Decisions

Set `helpDelayMs` to 1000 ms. Keep a single timer per control so movement across its children cannot postpone help.

## Risks / Trade-offs

A shorter delay can reveal help during brief pauses. Leaving a control cancels the pending timer so stale help cannot appear over the next control.
