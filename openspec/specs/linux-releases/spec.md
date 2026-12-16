# linux-releases Specification

## Purpose

Administrators can install the correct build for their Linux server from a tagged release.

## Requirements

### Requirement: Linux release archives

Each release MUST provide separate ZIP archives for Linux `amd64` and `arm64`.

#### Scenario: Tagged release
- **WHEN** the release workflow builds a valid version tag
- **THEN** the plugin reports the version from the tag
- **AND** each archive contains the shared library for its target architecture and `install.sh` in the same directory

### Requirement: Data directory

The plugin and installer MUST select the first nonempty value from `ACCOUNT_WATCHER_DATA_DIR`, the instance setting `data-dir`, and `<plugins.dir>/data/account-watcher`. The plugin root defaults to `plugins` relative to the CPA working directory.

#### Scenario: Automatic path
- **WHEN** an administrator accepts the automatic path
- **THEN** the installer leaves `ACCOUNT_WATCHER_DATA_DIR` unset
- **AND** the plugin uses the same directory as a store installation
