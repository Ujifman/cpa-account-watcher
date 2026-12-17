# webhook-notifications Specification

## Purpose

Administrators can configure monitoring, send notifications to multiple systems and check both delivery and account visibility from CLIProxyAPI.

## Requirements

### Requirement: Management Center settings

The plugin SHALL provide a protected settings page for the failure count, window duration, quota thresholds and webhook list. It SHALL save and apply valid settings without requiring manual file edits. Invalid submissions SHALL leave the previous configuration active.

#### Scenario: Editing rules
- **WHEN** the administrator saves a new positive integer failure threshold and a positive window duration
- **THEN** the new rules take effect and survive a restart

#### Scenario: Recipient list
- **WHEN** the administrator adds, edits or removes a recipient
- **THEN** the administrator can save the updated list with each recipient's name, delivery type, address and type-specific parameters
- **AND** the plugin never returns existing recipients' secrets to the interface in plain text

#### Scenario: Saving one recipient
- **WHEN** the administrator saves a new or edited recipient in the dialog
- **THEN** the plugin immediately persists the recipient and enables testing without a second save
- **AND** threshold edits remain local until explicitly saved in the thresholds section
- **AND** a failed save keeps the dialog and its inputs available for correction

#### Scenario: Removing a recipient
- **WHEN** the administrator selects Delete
- **THEN** a separate dialog identifies the recipient and requests confirmation
- **AND** confirmation immediately persists the removal while cancellation or failure keeps the recipient

### Requirement: Delivery to multiple webhooks

The plugin SHALL deliver each live alert independently to all configured webhooks over HTTPS. It SHALL support generic JSON POST requests, Telegram Bot API messages and Rocket.Chat incoming webhooks. Each message SHALL include the event type, account display name and details of the rule that triggered the alert.

#### Scenario: Telegram and Rocket.Chat together
- **WHEN** the administrator configures Telegram and Rocket.Chat recipients
- **THEN** Telegram receives a message in the selected chat and Rocket.Chat receives one through its incoming integration

#### Scenario: One recipient is unavailable
- **WHEN** one recipient returns an error while another accepts the event
- **THEN** the first failure does not interrupt delivery to the second recipient
- **AND** the plugin logs no tokens, URLs containing tokens, authorization headers or raw recipient responses

#### Scenario: Generic recipient
- **WHEN** the administrator configures a JSON recipient
- **THEN** it receives a structured event with human-readable text and the observation time

### Requirement: Test Connection

The plugin SHALL provide a Test Connection button for a selected recipient. The test SHALL read the current upstream accounts visible to the plugin and send a clearly marked test message listing their display names. It SHALL report account retrieval and request acceptance separately and leave live alert state unchanged.

#### Scenario: The source has accounts
- **WHEN** the administrator clicks Test Connection for Telegram
- **THEN** only the selected Telegram recipient receives a message listing the observed account names
- **AND** the interface reports whether Telegram accepted the request and the administrator can verify delivery in the chat

#### Scenario: Empty or unavailable source
- **WHEN** the source returns an empty list or the plugin cannot read it
- **THEN** the test message distinguishes an empty list from a read failure
- **AND** the interface shows the delivery result separately

#### Scenario: Recipient error
- **WHEN** the recipient times out, returns an HTTP error or reports rejection in the response body
- **THEN** the interface explains the failure without revealing secret URLs
- **AND** it does not report that the recipient accepted the message

#### Scenario: Test feedback
- **WHEN** the administrator starts a test
- **THEN** the selected row shows progress and blocks duplicate requests until the test finishes
- **AND** the row shows acceptance, partial acceptance or failure and any safe error detail before the account list
- **AND** updating another row preserves this feedback, while editing the tested recipient clears it
