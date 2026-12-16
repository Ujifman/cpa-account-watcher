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
