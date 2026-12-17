## MODIFIED Requirements

### Requirement: Independent controls and recipients

The plugin SHALL list recipients on the Scheduled quotas tab (Квоты по расписанию in Russian) without a global switch. Each active chat SHALL run automatically at its next scheduled time. Each recipient SHALL have a Telegram or Rocket.Chat delivery type, chat settings, schedule and time zone. These settings SHALL persist across restarts.

The interface SHALL persist confirmed chat edits and changes to a chat switch immediately without a tab-level save button.

#### Scenario: Saving a new or edited chat
- **WHEN** the administrator saves a chat in the editor
- **THEN** the interface displays the saved schedule and makes manual delivery available for active chats
- **AND** a failed save keeps the editor open with its input and an error while the saved list remains unchanged

#### Scenario: Failed switch update
- **WHEN** saving a chat switch fails
- **THEN** the interface restores the previous switch state and shows an error

#### Scenario: Independent controls
- **WHEN** the administrator adds, pauses or removes a chat
- **THEN** event alerts continue under their existing rules
- **AND** no scheduled deliveries occur when no active chats remain

#### Scenario: Upgrading existing schedules
- **WHEN** a saved configuration or request includes the legacy enabled flag set to false
- **THEN** the plugin SHALL ignore that flag and schedule all unpaused chats without a manual save
- **AND** paused chats SHALL remain paused and have no next run

#### Scenario: Deleting a chat
- **WHEN** the administrator confirms removal of a saved chat in a separate dialog
- **THEN** the plugin immediately persists the removal without applying other pending edits
- **AND** cancellation or failure leaves the chat available

#### Scenario: Different schedules
- **GIVEN** a Telegram recipient scheduled for 09:00 and a Rocket.Chat recipient scheduled for 18:00
- **WHEN** the first schedule becomes due
- **THEN** only the chat assigned to that schedule receives the report

### Requirement: Pause or send to an individual chat

The plugin SHALL provide a switch for each chat and a Send now action next to Edit. New chats and entries without a disabled flag SHALL be active by default. Pausing a chat SHALL survive a restart and preserve its credentials and schedule.

#### Scenario: Pausing one chat
- **WHEN** the administrator disables a chat
- **THEN** the plugin immediately blocks scheduled and manual deliveries to that chat and assigns no next run
- **AND** other chats continue to work and resuming the chat does not replay missed reports

#### Scenario: Sending before the next scheduled run
- **WHEN** the administrator selects Send now for an enabled, saved chat
- **THEN** the plugin fetches fresh data and sends a PNG only to that chat
- **AND** the chat row shows the result and the next scheduled run stays unchanged
- **AND** the plugin rejects another run while a manual or scheduled delivery to the same chat is in progress
