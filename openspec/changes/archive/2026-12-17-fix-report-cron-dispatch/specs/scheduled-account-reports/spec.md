## MODIFIED Requirements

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
