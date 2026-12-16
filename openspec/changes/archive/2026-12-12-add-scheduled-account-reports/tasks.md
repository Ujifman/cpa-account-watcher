# Tasks

## 1. Settings and scheduling

- [x] 1.1 Add independent report configuration storage and protected read and write routes. Verify compatibility with existing configuration without migration, disabled defaults, secret handling on reads, Rocket.Chat server changes and persistence across restarts.
- [x] 1.2 Validate five-field cron expressions and IANA time zones and calculate the next run. Test lists, ranges, steps, invalid and unreachable expressions, time zone boundaries and preservation of the previous schedule on failure.
- [x] 1.3 Add a dedicated Management Center section with a switch, chat list, cron expression, time zone, next run and error highlighting. Use a browser stub to verify saving different schedules for Telegram and Rocket.Chat without changing alerts.

## 2. Snapshot and delivery

- [x] 2.1 Fetch fresh accounts and quotas through the existing CPA adapter with time and concurrency limits. Test multiple windows, confirmed zero, missing reset time, partial failure, empty lists and independence from alert thresholds.
- [x] 2.2 Generate a readable PNG table and short caption. Verify Cyrillic text, wrapping long names, time to reset, pagination and the absence of sensitive fields in the image.
- [x] 2.3 Implement authenticated Telegram multipart uploads and two-step Rocket.Chat delivery with captions. Use HTTPS stubs to verify parameters, limits, single-step failure, channel isolation and secret-free diagnostics. Document Rocket.Chat media access settings.

## 3. Scheduler and end-to-end testing

- [x] 3.1 Connect jobs to the plugin lifecycle. Use a controlled clock to test different schedules, disablement, schedule replacement, prevention of concurrent runs and skipping deliveries missed during downtime.
- [x] 3.2 Build the Linux plugin and run an end-to-end CPA test with stubs for the source and both recipients. Verify fresh report data, independent event alerts and correct handling of an unavailable recipient. Report the checks and support boundaries.

## 4. Cards following the approved layout

- [x] 4.1 Extend the safe CPA projection and replace the PNG table with cards. Preserve context, page limits and caption. Keep the UI, delivery, scheduler and alerts unchanged.
- [x] 4.2 Check wrapping, Cyrillic text, all windows across multiple pages, remaining quota bars, unknown data, time zone and absence of secrets. Run race detection and the standard CPA end-to-end test in Docker.
