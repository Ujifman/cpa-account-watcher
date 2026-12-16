# quota-threshold-alerts Specification

## Purpose

Administrators receive advance warning as an upstream account runs out of quota. The plugin tracks each provider quota window separately.

## Requirements

### Requirement: Configurable remaining quota thresholds

The plugin SHALL accept up to ten distinct integer percentages from 0 to 100 inclusive. An empty list disables quota alerts. A threshold of 0% signals exhaustion.

#### Scenario: Multiple thresholds in any order
- **WHEN** the administrator saves 20, 10 and 30
- **THEN** the plugin stores and applies all three thresholds regardless of input order

#### Scenario: Invalid thresholds
- **WHEN** the administrator submits eleven thresholds, a duplicate or an out-of-range value
- **THEN** the interface displays an error and the settings remain unchanged

### Requirement: Alerts per quota window

The plugin SHALL evaluate fresh, known remaining percentages separately for each account and quota window. It SHALL alert on downward crossings of configured thresholds. Each threshold remains suppressed until the remaining percentage rises above it or a new quota cycle starts.

#### Scenario: Multiple thresholds crossed at once
- **GIVEN** thresholds of 30%, 20% and 10%
- **WHEN** the remaining quota for one window falls from 35% to 8%
- **THEN** a single alert includes the account name, window, current percentage and all three crossed thresholds
- **AND** the plugin evaluates other windows for the same account independently

#### Scenario: Low initial reading
- **WHEN** the first reliable reading after monitoring starts is 8%
- **THEN** the plugin uses that reading as the baseline and sends no retrospective alerts

#### Scenario: Unknown or stale reading
- **WHEN** a window has no fresh, reliable percentage
- **THEN** the plugin records neither exhaustion nor recovery and emits no alert

#### Scenario: New quota cycle
- **WHEN** the source confirms a new cycle with remaining quota above a threshold
- **THEN** the next downward crossing of that threshold triggers another alert
