# contextual-ui-help Specification

## Purpose

Account Watcher explains fields and actions where administrators use them.

## Requirements

### Requirement: Interface languages

The interface MUST support Simplified Chinese (`zh-CN`), Traditional Chinese (`zh-TW`), English (`en`), Russian (`ru`), Vietnamese (`vi`), Korean (`ko`) and Turkish (`tr`).

#### Scenario: Automatic language selection
- **WHEN** the administrator uses automatic language selection
- **THEN** the interface follows the CPA language when available and otherwise uses the browser language
- **AND** English is the fallback when no supported language matches

#### Scenario: Manual selection
- **WHEN** the administrator selects a supported language
- **THEN** the interface displays its controls and messages in that language

### Requirement: Help for fields and actions

The plugin SHALL display a tooltip when a user hovers over a visible field or action on the connection or settings page. Tooltips MUST work without a separate help button, explain the purpose, format or effect of the control and never include saved secret values.

#### Scenario: Different recipients
- **WHEN** the administrator adds a recipient or changes its type
- **THEN** all visible fields and buttons have tooltips, including Test Connection and Delete
- **AND** hidden fields and their tooltips cannot receive focus

#### Scenario: Schedule and authentication settings
- **WHEN** the administrator opens help for a cron or secret field
- **THEN** the tooltip explains the cron format or the rules for saving the secret without revealing its saved value

### Requirement: Help on hover and keyboard focus

A tooltip SHALL open after three seconds of uninterrupted hover or keyboard focus. Pointer exit, loss of focus, a click, scrolling or pressing Escape SHALL cancel the timer and close any visible tooltip. Showing help MUST NOT modify form data, save or delete anything, or trigger a network check.

#### Scenario: Moving to another control
- **WHEN** the administrator moves the pointer to another control before the tooltip appears
- **THEN** the first tooltip stays hidden and a new three-second timer starts for the second control

#### Scenario: Panel resize during hover
- **WHEN** the embedded CPA page changes size or another list updates while the pointer stays over the control
- **THEN** the timer continues from the original hover time and an open tooltip remains visible

#### Scenario: Reading help without saving
- **WHEN** the administrator hovers over Save and presses Escape
- **THEN** the tooltip closes without submitting the form

#### Scenario: Narrow screen
- **WHEN** the administrator hovers over a control near the edge of the screen
- **THEN** the tooltip text fits within the screen width
