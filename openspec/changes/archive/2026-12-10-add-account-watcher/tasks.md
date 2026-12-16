# Tasks

## 1. CLIProxyAPI plugin foundation and data sources

- [x] 1.1 Pin a supported standalone CPA v8 release. Build and load a minimal Go/C ABI plugin on Linux. Verify registration, page access, shutdown and reload.
- [x] 1.2 Implement the account and pause adapter. Test snapshots with multiple accounts, a single active model pause, an expired pause and empty and unavailable snapshots. Document local Management API access settings.
- [x] 1.3 Connect execution events and normalized quota readings. Test successful fallback after a first-account failure, streaming, retries, unknown quota and independent windows. Document verified provider coverage and missing data.

## 2. Rules and state

- [x] 2.1 Implement the sliding failure threshold and detection of at least one paused model. Test window boundaries, account isolation, recovery, repeated threshold crossings and duplicate suppression using a controlled clock.
- [x] 2.2 Evaluate remaining quota thresholds per window and validate range and uniqueness. Test 30/20/10% thresholds, the first observation, multiple crossings, stale data and window resets.

## 3. Delivery and management

- [x] 3.1 Implement independent delivery of structured JSON and Telegram and Rocket.Chat formats. Use local HTTP stubs to verify JSON and request bodies, timeouts, transient failures, recipient isolation and secret-free diagnostics.
- [x] 3.2 Implement protected settings and Test Connection routes following `openapi.json`. Verify saving and reloading settings, secret-free responses, rejection without a key, selected recipient isolation and empty, unavailable and long account lists.
- [x] 3.3 Add the Account Watcher tab to Management Center. Verify threshold input, webhook list management, saving and separate retrieval and delivery results. Document setup and a trial run in the basic README.

## 4. End-to-end verification

- [x] 4.1 Use a CLIProxyAPI test instance with a simulated provider and two webhooks to verify delivery from an attempt or state change to a message. Confirm that one webhook failure leaves routing and the second recipient unaffected.
- [x] 4.2 Verify the distributable plugin build, full test suite and conformance to OpenSpec and OpenAPI. Submit results, known observation limits and installation instructions for review.
