# Spec Delta

## Purpose

Account Watcher explains fields and actions where administrators use them.

## ADDED Requirements

### Requirement: Help for fields and actions

The plugin SHALL display a question mark icon next to every visible field and action on the connection and settings page. Help MUST explain the purpose, format or effect of each control. It MUST NOT include saved secret values.

#### Scenario: Different recipients
- **WHEN** the administrator adds a recipient or changes its type
- **THEN** all visible fields and buttons have tooltips, including Test Connection and Delete
- **AND** hidden fields and their tooltips cannot receive focus

#### Scenario: Schedule and authentication settings
- **WHEN** the administrator opens help for a cron or secret field
- **THEN** the tooltip explains the cron format or the rules for saving the secret without revealing its saved value

### Requirement: Help by mouse, keyboard and touch

The tooltip SHALL open on hover, keyboard focus or icon activation. It SHALL close on Escape or an outside click and stay available while the pointer is over the icon or text. Opening and closing it MUST NOT change form data, save or delete anything, or trigger a network check.

#### Scenario: Reading help without saving
- **WHEN** the administrator opens help for Save, moves the pointer over the text and presses Escape
- **THEN** the tooltip stays open until Escape, form data stays unchanged and the interface sends no save request

#### Scenario: Narrow screen
- **WHEN** the administrator taps an icon near the screen edge
- **THEN** the tooltip fits the screen width and tapping the icon again or tapping outside closes it
