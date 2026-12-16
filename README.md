# Account Watcher for CLIProxyAPI

Account Watcher monitors upstream accounts in CLIProxyAPI. It sends alerts about error spikes, model cooldowns, and low remaining quota. It can also send scheduled PNG reports showing account status, quota windows, and reset times.

## Compatibility

- **CLIProxyAPI v8.1.20**, standalone, with native plugin support.
- **Linux amd64 and arm64**, glibc 2.17 or newer. Use the standard glibc build of CLIProxyAPI.
- Quota alerts require a QuotaProvider. PNG reports can also refresh Codex and Claude usage through the CPA Management API and use CPA's generic quota fetch endpoint.
- The current plugin interface and message text are in Russian. This guide includes the corresponding menu labels.

## Install

Download the Linux ZIP for the architecture of the CLIProxyAPI server and `checksums.txt` from the same [GitHub release](https://github.com/Ujifman/cpa-account-watcher/releases). In the download directory, run `sha256sum --check --ignore-missing checksums.txt` and confirm that the selected ZIP is listed as `OK`. Extract the ZIP into a separate directory.

### Install with systemd

The installer requires a running CPA service, Bash, Python 3 with PyYAML (`python3-yaml` on Debian), and `flock`. It reads the local listener port and TLS settings from the CPA configuration. You can change the Management API address and configure the management key in Account Watcher after installation.

Run `sudo bash install.sh` from the directory containing the extracted script and library. For a different unit, pass its name, for example `sudo bash install.sh proxy.service`. The script detects the architecture, configuration file and plugin directory. Press Enter to accept the suggested data directory or enter an absolute path. For a new installation, the installer suggests `/opt/cpa/plugins/data/account-watcher`. On upgrades, it keeps the running service's `ACCOUNT_WATCHER_DATA_DIR` or detects existing data under `plugins/data/account-watcher` relative to the CPA working directory. This directory holds `settings.json`, `reports.json` and the saved management key in `connection.json`. The installer refuses to switch away from existing data.

Confirming the restart interrupts active connections. The installer backs up the configuration, existing library and managed systemd drop-in under `/var/backups/account-watcher.*`, enables the settings below and sets `ACCOUNT_WATCHER_DATA_DIR` in `90-account-watcher.conf`. If startup or the library check fails, it attempts to restore the previous files and restart CPA.

### Manual installation

Copy `account-watcher.so` into `<plugins.dir>/linux/amd64/` or `<plugins.dir>/linux/arm64/`.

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
| `ACCOUNT_WATCHER_CPA_URL` | Management API address. Defaults to the listener detected by the installer, then `http://127.0.0.1:8317`. |
| `ACCOUNT_WATCHER_DATA_DIR` | Writable settings directory. If unset, the plugin uses `plugins/data/account-watcher` relative to the CLIProxyAPI working directory. Mount it on a persistent volume when using Docker. |

### Open the plugin

Open **Account Watcher** in the CLIProxyAPI Management Center and enter your management key. On a trusted device, optionally select **Remember on this device** (`Запомнить на этом устройстве`). This requires HTTPS or localhost and browser storage. The browser stores the encrypted credential and a non-exportable encryption key in IndexedDB. Anyone using the same browser profile can reopen the plugin. Signing out clears the remembered login and leaves background monitoring active.

For background monitoring, open **Settings** (`Настройки`) and check the Management API address. Use a loopback address such as `http://127.0.0.1:8317` or the exact scheme, IP address and port detected by `install.sh` from the CPA listener. The IP must belong to a local interface on the CPA server. Omit the URL path. Rerun the installer after changing the listener or upgrading from a loopback-only installer. Click **Use sign-in key** (`Использовать ключ входа`), or enter another management key and click `Проверить и сохранить`. The saved address takes precedence over `ACCOUNT_WATCHER_CPA_URL` and the installer default.

The plugin verifies account access before saving the key in plaintext in `connection.json` (mode `0600`) on the CPA server. It takes effect immediately and survives restarts. Removing it with `Удалить ключ` restores the environment fallback, first `ACCOUNT_WATCHER_CPA_KEY`, then `MANAGEMENT_PASSWORD`. Restrict access to the data directory and its backups because they hold the management key, webhook credentials and bot tokens.

## Configure alerts

Set the number of errors and a window in seconds. The plugin also alerts when an account enters a cooldown affecting at least one model. For quota alerts, enter up to ten distinct remaining-quota percentages, such as `30, 20, 10`.

On the **Alerts** tab (`Алерты`), under `Получатели алертов`, add one or more recipients. Telegram uses a bot token and chat ID. Rocket.Chat alerts use an incoming webhook URL. A generic JSON webhook accepts an HTTPS URL and optional request headers. Click `Применить` to update the draft, then `Сохранить алерты` and use the paper plane button (**Test Connection**) to check delivery and see which accounts the plugin can read.

## Schedule PNG reports

On the **PNG reports** tab (`PNG-сводки`), add chats, enable reports and click `Сохранить сводки`. Each tab saves independently. Each chat has a five-field cron expression and an IANA time zone. For example, `0 9 * * 1-5` with `Europe/Moscow` sends reports at 09:00 on weekdays. Reports are disabled by default and missed runs are skipped.

Use the switch beside a chat and save to pause or resume it without losing its settings. The paper plane beside the pencil sends a fresh PNG report to that saved, enabled chat immediately. Manual delivery works with scheduling off and leaves the next scheduled time unchanged.

- **Telegram** needs a chat ID and a bot token with permission to post photos.
- **Rocket.Chat** needs the HTTPS server URL, room ID, user ID, and a token with permission to upload files to that room. Configure [protected file storage](https://docs.rocket.chat/docs/file-storage) when report contents should be available only to room members.

Manual and scheduled reports omit disabled accounts. Enabled accounts on cooldown remain visible. Before rendering, Account Watcher asks CPA for fresh quotas. For accounts without a quota plugin, CPA queries the Codex or Claude usage endpoint with the selected account's credentials, or uses its configured quota provider or probe for other accounts. For Codex, the plugin also requests usage through CPA if the quota provider returns no current percentage. A failed or unsupported refresh shows no data, never a previous balance. A confirmed zero appears as `0%`. A subscription validity date is displayed when available and is labeled separately from billing.

## Operational notes

The plugin can monitor the credential accounts returned by the CPA Management API. CLIProxyAPI v8.1.20 does not include upstream keys declared in YAML in that credential list. Only errors attributable to an upstream account and classifiable from the usage callback are counted. A short model cooldown can end between polls. Alert counters and deduplication state start fresh after a restart.

## Build and contribute

The build uses Docker with BuildKit. It runs `go vet` and race-enabled Go tests. In the integration test, a fresh CLIProxyAPI v8.1.20 instance running on glibc 2.17 installs the release ZIP from a local store registry and exercises alerts and reports against local fixtures.

```sh
docker build --platform linux/amd64 --target artifact --output type=local,dest=dist .
```

Use `--platform linux/arm64` and a separate output directory for an ARM64 build. If local ARM64 emulation reports a ThreadSanitizer VMA error, add `--build-arg GO_TEST_RACE=false`. The regular Go tests and CPA integration test still run. CI uses native runners with race detection enabled.

Please include your CPA version, platform, steps to reproduce, and sanitized logs when reporting a bug. For changes to plugin behavior, update the relevant [OpenSpec requirements](openspec/specs/) and run the Docker checks.

### Release packages

[GitHub Actions](.github/workflows/ci.yml) builds and tests both architectures on standard Ubuntu runners and puts both ZIPs and a single `checksums.txt` in the downloadable `account-watcher-release` artifact. A tag such as `v0.6.2` supplies the archive version. To build a package locally, select the platform and give it a separate output directory:

```sh
docker build --platform linux/arm64 --target release --build-arg RELEASE_VERSION=0.6.2 --output type=local,dest=dist/release/linux-arm64 .
```

Use a tag that matches the version in the plugin metadata. Attach both ZIPs and the combined `checksums.txt` to the GitHub release. Each ZIP includes the library and `install.sh` at its root and license notices for the binary. Follow the [official registry submission guide](https://github.com/router-for-me/CLIProxyAPI-Plugins-Store/blob/main/README.md#adding-a-plugin) to request a store listing.

## License

Account Watcher is available under the [MIT License](LICENSE). See [SECURITY.md](SECURITY.md) for private vulnerability reporting.
