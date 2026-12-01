# WSL Configurator

<div align="center">

[![Go Version](https://img.shields.io/badge/Go-1.26-blue.svg)](https://go.dev/)
[![License](https://img.shields.io/badge/license-MIT-green.svg)](LICENSE)

**Terminal UI for managing WSL distributions on Windows — install, inspect, export/import, move and configure in one application.**

**[Русский README](README_ru.md)**

</div>

WSL Configurator is an interactive TUI tool built with [Bubble Tea](https://github.com/charmbracelet/bubbletea) that helps you browse, install and manage Windows Subsystem for Linux distributions right from the Windows terminal.

## Features

### Inspection

| Feature | Description |
|---------|-------------|
| Distribution list | Name, state, WSL version, VHDX size vs. space allocated on disk, location, default tag, free space on volume, used filesystem space inside (`df`, for running distros) |
| Details | GUID, VHD path, sparse flag, disk (free/total), default user, interop flags, Store package |

### Installation

| Key | Action |
|-----|--------|
| `n` | Clean install from minimal rootfs images (4–70 MB) |

**Image sources:**

| Source | Description |
|--------|-------------|
| **Docker Hub official** | Debian slim, Ubuntu, Fedora, Alma/Rocky, Arch, Kali, openSUSE and more |
| **Alpine mini rootfs** | Official ~4 MB tarball, musl + busybox + apk |
| **Ubuntu Base** | Canonical rootfs (~30 MB) from cdimage.ubuntu.com |
| **linuxcontainers.org** | 50+ distros with systemd/openrc (30–150 MB) |
| **Microsoft catalog** | `wsl --install` — full WSL images (Ubuntu, Debian, Kali…) |
| **Any source** | Local file, URL, any `repo:tag` Docker Hub |

- Downloads are SHA256-verified and cached in `%LOCALAPPDATA%\wslconfigurator\cache`
- Multi-layer Docker images are merged with proper whiteout handling
| `c` | First-boot setup: user + password, sudo, basic tools, systemd, `/etc/wsl.conf` |

### Management

| Key | Action |
|-----|--------|
| `e` / `i` | Export (tar, tar.gz, tar.xz, vhdx) / Import |
| `d` | Delete: unregister + remove folder (with name confirmation) |
| `m` | Move to another folder/drive (`wsl --manage --move`) |
| `p` | Toggle VHDX sparse mode |
| `s` / `t` / `S` | Set default, terminate, shutdown |
| `u` | Refresh inside-usage metric |
| `r` / `f5` | Refresh the list |
| `enter` / `x` | Open shell · `o` — Explorer · `h` — image hints · `?` — help |

## Quick Start

### Prerequisites

- **Windows 10 2004+** or **Windows 11** with WSL installed:  
  `wsl --install --no-distribution`
- **Go 1.26+** to build from source

### Installation

```bash
# From source
go build -o wslconfigurator.exe .
.\wslconfigurator.exe

# Or via Go install
go install wslconfigurator@latest
```

## Interface

```
 ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
  WSL Configurator  distributions

  * NAME                 STATE       VER VHD SIZE   ON DISK  LOCATION
  ◉ debian-grolling      Running       2  2.4 GB     1.1 GB     D:\WSL\debian-grolling
    Ubuntu               Stopped       2  1.8 GB     900 MB     C:\Users\me\WSL\Ubuntu

  Details for debian-grolling:
  ┏━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┓
  Name:         debian-grolling  (default)
  GUID:         {xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx}
  Folder:       D:\WSL\debian-grolling
  Disk image:   D:\WSL\debian-grolling\ext4.vhdx
  Size:         2.4 GB file, 1.1 GB on disk, sparse: yes (space is returned to Windows automatically)
  Drive:        45 GB free of 230 GB on D
  Used inside:  890 MB of 2.2 GB (filesystem max size)
  Default user: uid 1000
  Interop:      interop, windows-PATH, drive-mount
  ┗━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┘

  2 distributions, 2.0 GB on disk in total. Image cache: 450 MB

  enter shell  n new  i import  e export  d delete  m move  s default  t stop  S shutdown  c setup  p sparse  o folder  u usage  r refresh  h hints  ? help  q quit
```

## Installing Images

When creating a new distribution (`n`), the app lets you choose from several sources:

### Docker Hub (multi-layer image assembly)

```
Debian 13 trixie (slim)   ~30 MB
Ubuntu 24.04 LTS          ~30 MB
Fedora (latest)            ~72 MB
AlmaLinux 10 minimal      ~31 MB
Arch Linux (base)         ~134 MB
Alpine (latest)            ~4 MB
...
```

Multi-layer images are downloaded layer by layer and merged locally with correct OCI whiteout file handling (`.wh.`, `.wh..wh..opq`).

### First-boot setup (`c`)

The setup script automatically:
1. Fixes broken `/etc/resolv.conf` (common issue with container images)
2. Detects package manager (`apt-get`, `apk`, `dnf`, `zypper`, `pacman`, `xbps-install`)
3. Probes network with 8-second timeout (VPN/firewall won't hang the process)
4. Installs packages (graceful degradation when no internet)
5. Creates user, configures sudo, writes `/etc/wsl.conf`

## Notes

### Network and package manager

- Package installation requires internet **inside WSL**. VPNs and `firewall=true` may block NAT traffic
- On network failure, package installation is skipped; user and sudo are still configured
- Re-run setup later with `c`
- `networkingMode=mirrored` in `.wslconfig` usually helps

### Sparse VHDX and WSL VM

- WSL may keep the disk attached to its VM after `--terminate`
- Move/sparse operations may require `wsl --shutdown` — the form asks for permission and shows which distros would be stopped

### Microsoft Store distributions

- Store distributions (`PackageName` is non-empty) cannot be moved or deleted via `wsl --manage`
- For Store distro removal, use Settings → Apps

## Tests

```bash
# Unit tests (Docker layer merge)
go test ./...

# Integration tests
$env:WSLCFG_TEST_DIR="C:\tmp\wslcfg"
go test -tags integration -v -timeout 60m ./internal/wsl/

# E2E integration (creates and removes wslcfg-test-* distributions)
$env:WSLCFG_TEST_DIR="C:\tmp\wslcfg"
go test -tags integration -v -timeout 60m ./internal/e2e/
```

Additional e2e environment variables:
- `WSLCFG_TEST_ONLY` — test only specified operations
- `WSLCFG_TEST_OFFLINE=1` — no network access
- `WSLCFG_TEST_SHUTDOWN=1` — allows `wsl --shutdown`

## Architecture

```
wslconfigurator/
├── main.go                     # Entry point
├── internal/
│   ├── catalog/               # Image sources, download, Docker layer merge
│   │   ├── catalog.go         # Image list (Docker, Alpine, Ubuntu Base, LXC)
│   │   ├── download.go        # Download with SHA256 verification and caching
│   │   └── docker.go          # Docker Hub pull: resolve manifest, merge layers
│   ├── setup/                 # First-boot setup (packages, user, systemd)
│   │   └── setup.go           # Shell script generation, PM detection
│   ├── wsl/                   # wsl.exe and registry wrappers
│   │   ├── distro.go          # List, VHDX sizes, free space, df
│   │   ├── exec.go            # wsl.exe runner (UTF-8, pipe, streaming)
│   │   └── ops.go             # import/export/move/delete/sparse/shutdown
│   └── tui/                   # Terminal UI
│       ├── app.go             # Bubble Tea model, view, keys
│       ├── flows.go           # Step-by-step flows (install, export, delete…)
│       ├── styles.go          # Lipgloss themes
│       ├── task.go            # Background task runner
│       └── texts.go           # Help/hints texts
```

### Key design decisions

- **WSL_UTF8=1** — environment variable for correct UTF-8 in wsl.exe output
- **No console window** — `CREATE_NO_WINDOW` for background wsl.exe calls
- **Graceful degradation** — WSL network may be unavailable; setup continues without packages
- **Docker layer merge** — full OCI whiteout support, no temporary extraction

## Why not ISO?

WSL imports a root filesystem archive, not an installer ISO. Minimal rootfs images (4–70 MB, no GUI) are the WSL equivalent of a netinstall. Press `h` in the app for hints on where to get images for each distribution.

## Dependencies

| Package | Purpose |
|---------|---------|
| `charmbracelet/bubbletea` | TUI framework |
| `charmbracelet/bubbles` | UI components (spinner, progress) |
| `charmbracelet/huh` | Wizard forms |
| `charmbracelet/lipgloss` | Styling |
