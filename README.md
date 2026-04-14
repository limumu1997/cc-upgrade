# cc-upgrade

`cc-upgrade` is a lightweight Go-based installer and version manager for [Claude Code](https://claude.ai/code). It automates the process of fetching the latest or specific versions, verifying checksums, and managing symlinks for easy access.

## Features

- **Automated Version Resolution**: Supports `stable`, `latest`, or specific version strings.
- **Platform Detection**: Automatically detects OS (Linux/Darwin) and architecture (x64/arm64), including support for `musl` environments (e.g., Alpine Linux).
- **Integrity Verification**: Verifies the SHA256 checksum of the downloaded binary against the official manifest.
- **Symlink Management**: Automatically updates a symlink to point to the desired version.
- **Safe Updates**: Uses atomic file operations and temporary files to ensure installations are never corrupted.

## Installation

To build the installer from source:

```bash
go build -o cc-upgrade .
```

## Usage

Run the installer with default settings (installs the `stable` version):

```bash
./cc-upgrade
```

### Command Line Flags

- `-channel`: Specify the version to install. Options: `stable` (default), `latest`, or a specific version like `2.1.92`.
- `-base-dir`: The directory where Claude versions will be stored. Defaults to `~/.local/share/claude`.
- `-bin-dir`: The directory where the `claude` symlink will be created. Defaults to `~/.local/bin`.
- `-timeout`: HTTP timeout for downloads. Defaults to `60s`.

### Example: Install a specific version

```bash
./cc-upgrade -channel 2.1.92
```

### Example: Install to custom directories

```bash
./cc-upgrade -base-dir /opt/claude/versions -bin-dir /usr/local/bin
```

## Supported Platforms

The tool currently supports the following platforms:
- **Linux**: x64, arm64 (including musl/Alpine)
- **Darwin (macOS)**: x64, arm64

## Reference Links

The tool uses the following Claude Code distribution endpoints:

- **Latest version**: `https://storage.googleapis.com/claude-code-dist-86c565f3-f756-42ad-8dfa-d59b1c096819/claude-code-releases/latest`
- **Stable version**: `https://storage.googleapis.com/claude-code-dist-86c565f3-f756-42ad-8dfa-d59b1c096819/claude-code-releases/stable`
- **Direct download**: `https://storage.googleapis.com/claude-code-dist-86c565f3-f756-42ad-8dfa-d59b1c096819/claude-code-releases/{version}/{platform}/claude`
- **Manifest**: `https://storage.googleapis.com/claude-code-dist-86c565f3-f756-42ad-8dfa-d59b1c096819/claude-code-releases/{version}/manifest.json`
