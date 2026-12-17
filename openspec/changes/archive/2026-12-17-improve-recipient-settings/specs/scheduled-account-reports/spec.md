## MODIFIED Requirements

### Requirement: Independent controls and recipients

The plugin SHALL provide a separate report switch and recipient list in the protected Management Center settings. Scheduled reports SHALL be off by default. Each recipient SHALL have a Telegram or Rocket.Chat delivery type, chat settings, schedule and time zone. These settings SHALL persist across restarts.

#### Scenario: Independent controls
- **WHEN** the administrator turns reports on or off
- **THEN** event alerts continue under their existing rules
- **AND** turning reports off prevents new scheduled deliveries

#### Scenario: Deleting a chat
- **WHEN** the administrator confirms removal of a saved chat in a separate dialog
- **THEN** the plugin immediately persists the removal without applying other pending edits
- **AND** cancellation or failure leaves the chat available

#### Scenario: Different schedules
- **GIVEN** a Telegram recipient scheduled for 09:00 and a Rocket.Chat recipient scheduled for 18:00
- **WHEN** the first schedule becomes due
- **THEN** only the chat assigned to that schedule receives the report

### Requirement: Cron and time zone validation

The server SHALL require a five-field cron expression without seconds and a valid IANA time zone. It MUST reject invalid input, identify the invalid field and preserve the active settings. For a valid schedule the interface SHALL display the next run and its time zone.

#### Scenario: Choosing a time zone
- **WHEN** the administrator opens the time zone dropdown and types a fragment of a zone name
- **THEN** the list filters without regard to case and only a listed time zone can be selected
- **AND** new chats start with UTC and existing chats retain their saved zone until changed

#### Scenario: Weekdays at 09:00 in Moscow
- **WHEN** the administrator saves `0 9 * * 1-5` with `Europe/Moscow`
- **THEN** the server accepts the schedule and the interface shows the next run in Moscow time

#### Scenario: Invalid cron expression or time zone
- **WHEN** the administrator submits `61 9 * * *`, a six-field expression or an unknown time zone
- **THEN** the interface identifies the error and the last valid schedule stays active
