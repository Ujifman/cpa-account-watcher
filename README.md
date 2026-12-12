# Account Watcher for CLIProxyAPI

Account Watcher monitors upstream accounts in CLIProxyAPI. It sends alerts about error spikes, model cooldowns, and low remaining quota. It can also send scheduled PNG reports showing account status, quota windows, and reset times.

## Compatibility

- **CLIProxyAPI v8.1.20**, standalone, with native plugin support.
- **Linux amd64**, glibc 2.17 or newer. Use the standard glibc build of CLIProxyAPI.
- Quota alerts and report figures require a QuotaProvider that returns quota data for the account.
- The current plugin interface and message text are in Russian. This guide includes the corresponding menu labels.

## Install

Download the Linux amd64 ZIP and `checksums.txt` from the same [GitHub release](https://github.com/Ujifman/cpa-plugin-account-watcher/releases). Verify the archive with `sha256sum -c checksums.txt`, extract `account-watcher.so`, and place it in `<plugins.dir>/linux/amd64/`.

Enable the plugin and usage statistics in the CLIProxyAPI configuration:

```yaml
plugins:
  enabled: true
  configs:
    account-watcher:
      enabled: true
observability:
  usage:
    usage-statistics-enabled: true
```

Set the server-side environment variables as needed, then restart CLIProxyAPI.

| Variable | Purpose |
| --- | --- |
| `ACCOUNT_WATCHER_CPA_KEY` | Plain-text CLIProxyAPI management key used by the plugin to read account and quota data. Defaults to `MANAGEMENT_PASSWORD`. |
| `ACCOUNT_WATCHER_CPA_URL` | Loopback Management API address. Defaults to `http://127.0.0.1:8317`. |
| `ACCOUNT_WATCHER_DATA_DIR` | Writable settings directory. Defaults to `plugins/data/account-watcher` relative to the CLIProxyAPI working directory. Mount it on a persistent volume when using Docker. |

Open **Account Watcher** in the CLIProxyAPI Management Center and enter your management key. Restrict access to the settings directory because it holds webhook credentials and bot tokens.

## Configure alerts

Set the number of errors and a window in seconds. The plugin also alerts when an account enters a cooldown affecting at least one model. For quota alerts, enter up to ten distinct remaining-quota percentages, such as `30, 20, 10`.

Under **Webhooks** (`Вебхуки`), add one or more recipients. Telegram uses a bot token and chat ID. Rocket.Chat alerts use an incoming webhook URL. A generic JSON webhook accepts an HTTPS URL and optional request headers. Save the settings and use **Test Connection** to check delivery and see which accounts the plugin can read.

## Schedule PNG reports

Under **Scheduled reports** (`Сводки по расписанию`), add chats and enable reports. Each chat has a five-field cron expression and an IANA time zone. For example, `0 9 * * 1-5` with `Europe/Moscow` sends reports at 09:00 on weekdays. Reports are disabled by default and missed runs are skipped.

- **Telegram** needs a chat ID and a bot token with permission to post photos.
- **Rocket.Chat** needs the HTTPS server URL, room ID, user ID, and a token with permission to upload files to that room. Configure [protected file storage](https://docs.rocket.chat/docs/file-storage) when report contents should be available only to room members.

Reports read account and quota data at each run and use their own recipients and schedules. A confirmed zero remaining quota appears as `0%`. Unavailable data is labeled accordingly. A subscription validity date is displayed when available and is labeled separately from billing.

## Operational notes

The plugin can monitor the credential accounts returned by the CPA Management API. CLIProxyAPI v8.1.20 does not include upstream keys declared in YAML in that credential list. Only errors attributable to an upstream account and classifiable from the usage callback are counted. A short model cooldown can end between polls. Alert counters and deduplication state start fresh after a restart.

## Build and contribute

The build uses Docker with BuildKit. It runs `go vet` and race-enabled Go tests. In the integration test, a fresh CLIProxyAPI v8.1.20 instance running on glibc 2.17 installs the release ZIP from a local store registry and exercises alerts and reports against local fixtures.

```sh
docker build --platform linux/amd64 --target artifact --output type=local,dest=dist .
```

Please include your CPA version, platform, steps to reproduce, and sanitized logs when reporting a bug. For changes to plugin behavior, update the relevant [OpenSpec requirements](openspec/specs/) and run the Docker checks.

### Release packages

[GitHub Actions](.github/workflows/ci.yml) verifies the build on a standard Ubuntu runner and produces a downloadable release artifact. A tag such as `v0.2.0` supplies the archive version. The package can also be generated locally:

```sh
docker build --platform linux/amd64 --target release --build-arg RELEASE_VERSION=0.2.0 --output type=local,dest=dist/release .
```

Use a tag that matches the version in the plugin metadata. Attach the platform ZIP and `checksums.txt` to the GitHub release. The ZIP includes the library at its root and license notices for the binary. Follow the [official registry submission guide](https://github.com/router-for-me/CLIProxyAPI-Plugins-Store/blob/main/README.md#adding-a-plugin) to request a store listing.

## License

Account Watcher is available under the [MIT License](LICENSE). See [SECURITY.md](SECURITY.md) for private vulnerability reporting.
