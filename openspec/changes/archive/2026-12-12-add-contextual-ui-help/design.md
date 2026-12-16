# Design

## Context

Account Watcher embeds its interface as a single page. Templates create recipient fields and the selected recipient type determines which fields appear.

## Goals / Non-Goals

**Goals** Use one help mechanism for fields and buttons while preserving their meaning and purpose.

**Non-Goals** Changes to the page layout, settings, API, alert rules or schedule.

## Decisions

- Keep Russian descriptions next to the control markup. Shared code adds a question mark button and associates the text with the field label or action button. Help buttons only open and close tooltips.
- Use embedded CSS and JavaScript without external resources. The `title` attribute alone cannot provide consistent keyboard and touch access.
- Update help when creating a row. Show and hide help with its field. A disabled action can retain an accessible tooltip explaining when it becomes available.

## Risks / Trade-offs

- An interactive icon inside a label can change the field's state. Place the help button next to the label and explicitly associate the label with its control.
- The screen edge may clip a tooltip. Limit its width and choose a side with enough space. Allow users to move the pointer over the text and dismiss the tooltip with Escape.
- Cron errors and rules for handling secrets remain available through existing controls independently of tooltips.
