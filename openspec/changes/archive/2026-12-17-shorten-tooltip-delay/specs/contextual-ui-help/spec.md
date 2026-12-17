# Spec Delta

## MODIFIED Requirements

### Requirement: Help on hover and keyboard focus

A tooltip SHALL open after one second of uninterrupted hover or keyboard focus. Pointer exit, loss of focus, a click, scrolling or pressing Escape SHALL cancel the timer and close any visible tooltip. Showing help MUST NOT modify form data, save or delete anything, or trigger a network check.

#### Scenario: Moving to another control
- **WHEN** the administrator moves the pointer to another control before the tooltip appears
- **THEN** the first tooltip stays hidden and a new one-second timer starts for the second control

#### Scenario: Panel resize during hover
- **WHEN** the embedded CPA page changes size or another list updates while the pointer stays over the control
- **THEN** the timer continues from the original hover time and an open tooltip remains visible

#### Scenario: Reading help without saving
- **WHEN** the administrator hovers over Save and presses Escape
- **THEN** the tooltip closes without submitting the form

#### Scenario: Narrow screen
- **WHEN** the administrator hovers over a control near the edge of the screen
- **THEN** the tooltip text fits within the screen width
