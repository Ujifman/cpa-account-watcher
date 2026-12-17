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

### Requirement: Management address

The plugin MUST discover the local CPA listener from the service configuration without requiring the installer. Only loopback addresses and the exact configured endpoint on a local interface are allowed.

#### Scenario: Installation from the store
- **WHEN** the administrator saves the detected address and a valid key
- **THEN** the plugin stores the key without pinning the detected address

### Requirement: Service restart

The installer MUST copy the library before enabling it in YAML and check whether CPA loads it.

#### Scenario: Live installation
- **WHEN** CPA loads the library after activation without an environment change
- **THEN** the installer leaves the service running
