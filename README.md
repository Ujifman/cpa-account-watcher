# Account Watcher for CLIProxyAPI

Account Watcher monitors upstream accounts in CLIProxyAPI. It sends alerts about error spikes, model cooldowns, and low remaining quota. It can also send scheduled PNG reports showing account status, quota windows, and reset times.

## Compatibility

- **CLIProxyAPI v8.1.20**, standalone, with native plugin support.
- **Linux amd64 and arm64**, glibc 2.17 or newer. Use the standard glibc build of CLIProxyAPI.
- Quota alerts require a QuotaProvider. PNG reports can also refresh Codex and Claude usage through the CPA Management API and use CPA's generic quota fetch endpoint.

The interface supports English, Russian, Simplified Chinese, Traditional Chinese, Vietnamese, Korean and Turkish. Auto follows the CPA panel language when available, then your browser preferences, with English as the fallback. You can override the language in the plugin.

## Install from a release

Download `account-watcher_<version>_linux_<arch>.zip` and `checksums.txt` from the same [GitHub release](https://github.com/Ujifman/cpa-account-watcher/releases). Use the packaged ZIP under **Assets**. GitHub's source archives contain no compiled plugin.

Run `uname -m` on the CPA host. Select `amd64` for `x86_64` or `arm64` for `aarch64`. In a clean download directory, verify that the selected file is listed as `OK`, then extract it. Replace the example version and architecture with the ones you downloaded.

```sh
sha256sum --check --ignore-missing checksums.txt
unzip account-watcher_0.7.0_linux_amd64.zip -d account-watcher
cd account-watcher
```

### Data directory

The store loads the library directly. The plugin and `install.sh` use the following order when choosing a directory at startup.

1. A nonempty `ACCOUNT_WATCHER_DATA_DIR` in the CPA process environment.
2. The optional `plugins.configs.account-watcher.data-dir` in the CPA configuration.
3. `<plugins.dir>/data/account-watcher`. For example, `plugins.dir: /srv/cpa/plugins` gives `/srv/cpa/plugins/data/account-watcher`.

The plugin finds the local configuration through the CPA `-config` or `--config` argument, then falls back to `config.yaml`. Both `-config file` and `-config=file` work. The default plugin root is `plugins`. Relative paths start at the CPA working directory. A leading `~` in a YAML path uses the service account's home directory. Restart CPA after changing paths.

Check the active directory in the plugin settings after signing in. The CPA account needs read and write access. Keep the directory private (mode `0700`) and restrict its files to `0600`.

### Install with systemd

Start with a running CPA service. Install Bash, Python 3 with PyYAML (`python3-yaml` on Debian) and `flock`. Run the following command from the extracted directory.

```sh
sudo bash install.sh
```

For another unit, run `sudo bash install.sh proxy.service`. Review the paths and the restart plan before confirming. A restart disconnects active clients.

Press Enter to accept the displayed directory or type an absolute path. Choosing the automatic path leaves `ACCOUNT_WATCHER_DATA_DIR` unset. A custom selection is saved in `90-account-watcher.conf`. On upgrades, the prompt respects an existing service override. The installer refuses to switch away from existing data.

The installer copies the library and enables the plugin and usage statistics in YAML. It checks the library hash in the running process and the effective data path. It creates no backups. During installation it keeps the original files open so it can restore them if verification fails. Once the installer exits, no rollback files remain.

- **First install.** When enabling the plugin changes the configuration, CPA can load it without restarting. The installer waits up to five seconds before falling back to a restart.
- **Upgrade.** Replacing a loaded library at the same path requires a restart. So does changing the service environment or adding a missing library when the YAML already enables it.
- **Repeat install.** If the exact build is loaded and the settings match, the installer exits without restarting.

A standard installation needs no systemd environment overrides. The installer reloads systemd only when it changes its own drop-in.

**Switching to automatic storage.** Stop CPA, back up your files and put `settings.json`, `reports.json` and `connection.json`, if present, in the new directory. Preserve ownership and permissions. Remove the old `ACCOUNT_WATCHER_DATA_DIR` assignment from the service drop-in and check for a YAML `data-dir` override. Remove the obsolete `ACCOUNT_WATCHER_DEFAULT_URL` assignment. The new plugin ignores it. The installer removes it from its own drop-in on upgrade. Run `sudo systemctl daemon-reload` and start CPA with the updated library. Check the saved connection and schedules. The plugin never moves files automatically.

### Manual installation

Stop CPA and back up your configuration and plugin data. Copy `account-watcher.so` into `<plugins.dir>/linux/amd64/` or `<plugins.dir>/linux/arm64/`.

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
| `ACCOUNT_WATCHER_CPA_URL` | Optional Management API address override. The same local address checks apply. |
| `ACCOUNT_WATCHER_DATA_DIR` | Optional [data directory](#data-directory) override. Mount the directory on a persistent volume when using Docker. |
| `ACCOUNT_WATCHER_LANGUAGE` | Language for outbound alerts, test messages and PNG reports. Choose `en`, `ru`, `zh-CN`, `zh-TW`, `vi`, `ko` or `tr` and restart CPA. Unset keeps Russian for existing installations. |

### Install in Docker

Use a glibc-based CPA image with native plugins enabled. The example assumes the [upstream Compose layout](https://github.com/router-for-me/CLIProxyAPI/blob/main/docker-compose.yml), the `cli-proxy-api` service and an amd64 container. For arm64, use the arm64 ZIP and replace `amd64` in the path. Skip the systemd installer.

1. Run `docker compose stop cli-proxy-api` and back up your configuration and plugin data. Merge the manual installation settings above into the host's `config.yaml`.
1. From the Compose directory, copy the extracted library into the host's plugin volume. Use your existing volume path if it differs.

    ```sh
    mkdir -p plugins/linux/amd64
    mkdir -p -m 0700 plugins/data/account-watcher
    cp /path/to/extracted/account-watcher.so plugins/linux/amd64/
    ```

1. Merge these entries into the existing service. Keep the existing ports, authentication mounts and other settings. The CPA user must be able to read the library and write to the data directory.

    ```yaml
    services:
      cli-proxy-api:
        environment:
          ACCOUNT_WATCHER_LANGUAGE: en
        volumes:
        - ./config.yaml:/CLIProxyAPI/config.yaml
        - ./plugins:/CLIProxyAPI/plugins
    ```

1. Run `docker compose up -d --force-recreate cli-proxy-api` and check `docker compose logs --tail=100 cli-proxy-api` for plugin registration. Preserve the data directory on upgrades.

### Open the plugin

Open **Account Watcher** in the CLIProxyAPI Management Center and enter your management key. On a trusted device, optionally select **Remember me on this device**. This requires HTTPS or localhost and browser storage. The browser stores the encrypted credential and a non-exportable encryption key in IndexedDB. Anyone using the same browser profile can reopen the plugin. Signing out clears the remembered login and leaves background monitoring active.

Open **Settings** and check the detected Management API address. Click **Use sign-in key**, or enter a management key and click **Verify and save**. Store installations follow the same steps. Enable usage statistics in CPA for usage events.

Account Watcher reads `server.host`, `server.port` and `server.tls.enable` from the CPA configuration when the plugin loads. Legacy top-level fields are supported. An empty host or `0.0.0.0` uses `127.0.0.1`. The IPv6 wildcard `::` uses `::1`. The default port is 8317. Only loopback addresses and the exact configured local IP, scheme and port are accepted. Omit the URL path. HTTPS requires a trusted certificate valid for the chosen host.

A saved custom address takes priority over `ACCOUNT_WATCHER_CPA_URL`, followed by the detected address. Saving the suggested address stores only the key. To follow future configuration changes after an upgrade, verify and save the connection once with the detected address. Restart CPA after changing its listener. If a previously saved address is stale, use **Reset connection** and verify the key again.

The plugin verifies account access before saving the key in plaintext in `connection.json` (mode `0600`) on the CPA server. It takes effect immediately and survives restarts. **Reset connection** removes the saved address and key and restores the environment fallback, first `ACCOUNT_WATCHER_CPA_KEY`, then `MANAGEMENT_PASSWORD`. Restrict access to the data directory and its backups because they hold the management key, webhook credentials and bot tokens.

## Configure alerts

Set the number of errors and a window in seconds. The plugin also alerts when an account enters a cooldown affecting at least one model. For quota alerts, enter up to ten distinct remaining-quota percentages, such as `30, 20, 10`.

Click **Save thresholds** to apply the rules. Under **Alert recipients**, add one or more recipients. Telegram uses a bot token and chat ID. Rocket.Chat alerts use an incoming webhook URL. A generic JSON webhook accepts an HTTPS URL and optional request headers. Click **Save** in the dialog to update the recipient immediately. Use the paper plane button to check delivery and see which accounts the plugin can read. Confirming deletion removes a recipient immediately.

## Scheduled quotas

On the **Scheduled quotas** tab, click **Save** in the dialog to add or update a chat. Each active chat starts sending at its next scheduled time. Confirm deletion to remove a chat immediately. Each chat has a five-field cron expression and an IANA time zone. Open the time zone list and type part of a city or region to filter it. For example, `0 9 * * 1-5` with `Europe/Moscow` sends reports at 09:00 on weekdays. An empty list sends nothing. Missed runs are skipped.

Use the switch beside a chat to pause or resume it without losing its settings. The paper plane beside the pencil sends a fresh PNG report to that saved, enabled chat immediately. Manual delivery leaves the next scheduled time unchanged.

**Upgrading from an earlier version.** Account Watcher ignores the old global `enabled` flag in `reports.json`. All active chats resume automatically even if you previously turned off scheduling. Pause individual chats before upgrading if you want to keep them silent.

- **Telegram** needs a chat ID and a bot token with permission to post photos.
- **Rocket.Chat** needs the HTTPS server URL, room ID, user ID, and a token with permission to upload files to that room. Configure [protected file storage](https://docs.rocket.chat/docs/file-storage) when report contents should be available only to room members.

Manual and scheduled reports omit disabled accounts. Enabled accounts on cooldown remain visible. Before rendering, Account Watcher asks CPA for fresh quotas. For accounts without a quota plugin, CPA queries the Codex or Claude usage endpoint with the selected account's credentials, or uses its configured quota provider or probe for other accounts. For Codex, the plugin also requests usage through CPA if the quota provider returns no current percentage. A failed or unsupported refresh shows no data, never a previous balance. A confirmed zero appears as `0%`. A subscription validity date is displayed when available and is labeled separately from billing.

## Operational notes

The plugin can monitor the credential accounts returned by the CPA Management API. CLIProxyAPI v8.1.20 does not include upstream keys declared in YAML in that credential list. Only errors attributable to an upstream account and classifiable from the usage callback are counted. A short model cooldown can end between polls. Alert counters and deduplication state start fresh after a restart.

## Build and release

With Docker BuildKit, run the same Linux build and integration checks as CI. The `release` target exports a ZIP and checksums. The `artifact` target exports just the library.

```sh
docker build --platform linux/amd64 --target release --output type=local,dest=dist/amd64 .
node tests/ui_smoke.js
```

Use `linux/arm64` and a separate output directory for ARM. Under emulation only, add `--build-arg GO_TEST_RACE=false` if ThreadSanitizer cannot map memory. The UI test requires Node.js 22+ and Chrome. See [CONTRIBUTING.md](CONTRIBUTING.md) for the test scope.

[GitHub Actions](https://github.com/Ujifman/cpa-account-watcher/actions/workflows/ci.yml) tests pushes and pull requests. Untagged builds report `0.0.0-dev`. A manual workflow run only builds artifacts.

To publish a stable release, wait for CI to pass on the commit you want to release. From that commit, push a new `X.Y.Z` tag without a `v` prefix. For example, to release `0.9.2`, run

```sh
git tag 0.9.2
git push origin refs/tags/0.9.2
```

CI embeds the tag in the plugin and checks the version reported by CPA. After both native builds and all tests pass, CI creates the GitHub Release with both ZIPs and a combined `checksums.txt`. Leave release creation to CI.

## License

[MIT](LICENSE). The ZIP includes third-party notices. See [SECURITY.md](SECURITY.md) for private vulnerability reporting.

PNG reports use Go fonts and subsets of [Noto Sans SC, TC and KR](https://github.com/google/fonts/tree/main/ofl) under the [SIL Open Font License](OFL.txt). The subsets cover the built-in translations. Some characters in custom labels may be unavailable.
