# account-health-alerts Specification

## Purpose

Administrators can detect a failing upstream account even when CLIProxyAPI successfully routes traffic to other accounts.

## Requirements

### Requirement: Account failure threshold

The plugin SHALL count observed failed attempts per upstream account over a configurable sliding window. When the count rises from below the threshold to or above it, the plugin SHALL emit an event with the account name, failure count, threshold and window duration.

#### Scenario: An account reaches the threshold
- **GIVEN** a threshold of five failures in ten minutes
- **WHEN** one account records its fifth failure within the current window
- **THEN** the plugin creates an alert for that account regardless of other accounts' failure counts

#### Scenario: Successful fallback
- **WHEN** one account fails and another account handles the request successfully
- **THEN** the plugin counts the failure against the first account if CLIProxyAPI reports that attempt
- **AND** the second account receives no failure

#### Scenario: Failure unrelated to an upstream account
- **WHEN** a request fails before reaching the provider, the failure concerns only the request, or the plugin cannot attribute it to an account
- **THEN** no account's failure count increases

#### Scenario: Failures continue after an alert
- **WHEN** the count remains at or above the threshold
- **THEN** additional failures produce no duplicate alert
- **AND** once older failures expire and the count drops below the threshold, the next upward crossing triggers a new alert

### Requirement: Partial model availability

The plugin SHALL alert when CLIProxyAPI reports an active pause for at least one model, even if the account still serves other models. The alert need not list model names. The plugin SHALL alert again only when all pauses have ended and a new pause begins.

#### Scenario: One model pauses
- **WHEN** an account check detects the first active model pause
- **THEN** the plugin creates a partial availability alert with the account name
- **AND** additional pauses during the same period produce no duplicates

#### Scenario: Unknown state
- **WHEN** CLIProxyAPI omits pause data or a state check fails
- **THEN** the plugin preserves the alert state and records no recovery

#### Scenario: Expired pause
- **WHEN** CLIProxyAPI returns a historical pause whose end time has passed
- **THEN** the plugin ignores it when checking for active pauses
