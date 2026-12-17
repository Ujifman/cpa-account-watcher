# scheduled-account-reports Specification

## Purpose

Administrators receive regular snapshots of CLIProxyAPI accounts and quotas in selected chats, independently of event alerts.

## Requirements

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

### Requirement: Fresh account and quota snapshot

Before sending a report, the plugin SHALL reload accounts and request fresh data from available quota sources. The snapshot SHALL include the observation time, each account's name and observed state, each available quota window, its remaining percentage and the time until reset when known.

#### Scenario: Disabled accounts
- **WHEN** CPA marks an account with the `disabled` flag or status
- **THEN** the plugin excludes it from quota requests, cards, captions and counts in both manual and scheduled reports
- **AND** a temporary pause or exhausted quota alone does not disable an account

#### Scenario: Refresh before rendering
- **WHEN** an enabled account has an `auth_index` and lacks a `quota_plugin_id`
- **THEN** the plugin requests current Codex and Claude usage through the CPA Management API and uses CPA's general quota method for other accounts
- **AND** before rendering, the plugin waits for results within the timeout and shows the remaining quota calculated from the fresh response

#### Scenario: No remaining percentage from the Codex quota plugin
- **WHEN** the registered Codex source returns no current percentage and refresh time remains
- **THEN** Account Watcher requests Codex usage through the CPA Management API and retains plan details
- **AND** a confirmed zero balance does not trigger a retry

#### Scenario: Multiple windows for one account
- **WHEN** a source returns short-term and weekly quotas with different balances and reset times
- **THEN** the report shows both windows separately and calculates time to each reset from the snapshot time

#### Scenario: Unavailable quota source
- **WHEN** one account's source fails to return a fresh remaining percentage or reset time
- **THEN** the report marks missing values as unavailable and never substitutes zero or a stale value
- **AND** available data for other accounts remains in the report

#### Scenario: No accounts or failed read
- **WHEN** CLIProxyAPI returns an empty list or the plugin cannot read it
- **THEN** the message distinguishes an empty list from a data retrieval failure

### Requirement: Image and caption

The plugin SHALL send the scheduled chat a PNG containing account cards and a short text caption. Each card SHALL show the provider, plan, safe email address or display name, status and any observed model pause. Reports MUST NOT contain keys, raw tokens, the `account` field or raw provider responses. The plugin SHALL split long snapshots into readable numbered parts, keep every window and repeat account identification on continued cards.

#### Scenario: Remaining quota and reset on a card
- **WHEN** a source returns windows with confirmed remaining quotas
- **THEN** each window shows the percentage and a proportional bar in green at 70% or more, amber from 30% to below 70%, and red below 30%
- **AND** standard windows use fixed labels and other windows and groups use ordinal numbers to avoid exposing QuotaProvider text
- **AND** the card clearly distinguishes a confirmed 0% from missing data
- **AND** each known reset appears as an absolute time in the recipient's time zone and as an interval from the snapshot time

#### Scenario: Only subscription validity is confirmed
- **WHEN** Codex credentials expose the projected `chatgpt_subscription_active_until` field
- **THEN** the card labels the date as the end of subscription validity and makes no claim about the billing date
- **AND** when no dates are confirmed, the next payment date appears as unavailable

#### Scenario: Telegram and Rocket.Chat receive images
- **WHEN** a configured recipient's schedule becomes due
- **THEN** an image and caption appear in the chat
- **AND** delivery requires no public image URL

#### Scenario: One channel fails
- **WHEN** one scheduled chat rejects the image
- **THEN** other scheduled chats can still receive the report
- **AND** the recorded result excludes tokens, secret addresses and raw responses

### Requirement: Next scheduled run

The scheduler SHALL apply the current saved schedule automatically. It MUST NOT run two reports concurrently for one recipient or replay missed deliveries after downtime.

#### Scenario: Updating a live schedule
- **WHEN** the administrator changes a chat's schedule to another valid expression
- **THEN** the scheduler calculates future runs from the new expression without restarting CLIProxyAPI

#### Scenario: Restart after downtime
- **WHEN** the plugin resumes after missing one or more scheduled runs
- **THEN** the first delivery occurs at the next future scheduled time

#### Scenario: Manual delivery overlaps a due minute
- **WHEN** a manual send finishes during a scheduled minute for the same unchanged active chat
- **THEN** the scheduler SHALL start the due delivery once after the manual send finishes
- **AND** it MUST NOT replay expired minutes or deliver a canceled schedule

#### Scenario: Late timer wake
- **WHEN** the timer wakes after an expired run during another matching cron minute
- **THEN** the scheduler SHALL dispatch only the current minute

#### Scenario: Scheduled delivery diagnostics
- **WHEN** a scheduled run starts, completes or expires while busy
- **THEN** the plugin SHALL log the scheduled time, channel type and status without chat details or credentials
