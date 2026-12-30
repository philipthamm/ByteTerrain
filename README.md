![ByteTerrain — Visualize your storage. Explore every byte.](branding/banner.svg)

[![CI](https://img.shields.io/github/actions/workflow/status/philipthamm/ByteTerrain/ci.yml?label=Build&labelColor=202732&color=ff9418)](https://github.com/philipthamm/ByteTerrain/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/philipthamm/ByteTerrain?label=Release&labelColor=202732&color=ffcb45)](https://github.com/philipthamm/ByteTerrain/releases)
[![License](https://img.shields.io/badge/License-MIT-ff9418?labelColor=202732)](LICENSE)
![Linux AMD64 and ARM64](https://img.shields.io/badge/Linux-AMD64%20%7C%20ARM64-ffcb45?labelColor=202732)

ByteTerrain maps the space your files occupy on Linux. Run a one-time scan for a portable SVG, or keep a live storage dashboard on your LAN. One binary includes the scanner, SQLite index, web server and interface. No cloud account, external scripts or telemetry.

[Install](#install) · [Scan](#scan) · [Dashboard](#dashboard) · [Install as an app](#install-as-an-app) · [System service](#system-service) · [Options](#options) · [Development](#development)

![ByteTerrain dashboard with sample storage data](docs/desktop.png)

## Install

Use Linux 5.6 or newer with `openat2` enabled. Download the matching archive and `SHA256SUMS` from [Releases](https://github.com/philipthamm/ByteTerrain/releases). In the download directory, run the following for x86-64. Replace `amd64` with `arm64` for 64-bit ARM.

```sh
grep ' byteterrain_linux_amd64.tar.gz$' SHA256SUMS | sha256sum -c -
tar -xzf byteterrain_linux_amd64.tar.gz byteterrain
./byteterrain --version
```

## Scan

```sh
./byteterrain scan "$HOME" --exclude '.cache' --output ./reports
./byteterrain scan /mnt/storage /mnt/backup --keep 10
```

Each completed scan prints a report path. Open the SVG in a browser and hover over a rectangle for its path and size. Treat reports as private data. They contain filenames and paths.

- Area represents allocated file blocks, including the effects of sparse files. Hard links count once per target. Reflinks and compressed filesystems may report shared blocks more than once.
- Drive totals cover the entire filesystem. The scanned total covers accessible regular files in the selected tree. Metadata, reserved space and unreadable directories can make the totals differ.
- The scanner reads metadata, skips symlinks, nested directory mounts and its own output, and logs access errors. Pass each mounted volume as a separate path. Mount drives before configuring targets.
- Each target has a directory keyed by a hash of its absolute path. It holds the latest SQLite index and timestamped SVGs. A canceled or unavailable scan leaves the previous report intact. Choose a private output directory and use one writer per directory.

## Dashboard

<img align="right" width="235" src="docs/mobile.png" alt="Mobile dashboard with sample data">

```sh
./byteterrain serve /mnt/storage /mnt/backup --port 8080 --interval 6h
```

Open `http://localhost:8080` or use the server's LAN address.

> **Network access** — The default listener accepts unauthenticated HTTP on all interfaces. Anyone who can reach it can inspect file paths, download reports, change the schedule and start or cancel scans. Use a trusted network. For local access only, pass `--host 127.0.0.1`.

Expand a folder with its arrow. Each row shows allocated bytes and the percentage of the entire scan, including when you expand subfolders. Select a row to outline its block in orange in the SVG below. If a file is grouped at the current scale, the detail view shows it alongside up to 15 similarly sized siblings. Use **Detail ×** to return to the full folder. Zero-byte entries show a label because they have no area. Selection is local to the dashboard. Downloaded reports remain snapshots of the scan.

Select a target and tap a block to enter its folder. Tap again at file level for details. Use breadcrumbs to go back, drag to pan, pinch or use the zoom buttons, and select a legend entry to highlight a category. Folder panels show the directory and its allocated size when space permits. The map groups small entries by color and aligns runs of similarly sized files in rows. Columns within these rows share a width, so minor size differences are visible in the tooltips. File extensions keep their colors across scans.

The scan button starts a scan of the selected target or cancels the running batch. The live counter shows files, allocated bytes and elapsed time. The previous map stays visible during a scan. History downloads earlier SVGs. Only the latest index is interactive.

All targets scan sequentially at startup and after each interval. Manual scans reset the timer. Settings apply to all targets and persist in the output directory. Explicit interval or manual-mode flags override the saved schedule.

<br clear="right">

## Install as an app

Open ByteTerrain on localhost or over HTTPS with a certificate trusted by your device. A private LAN address over plain HTTP supports the dashboard only. In the dashboard, open **Settings → Install ByteTerrain**. If your browser handles installation itself, use its app installation menu. On iPhone and iPad, use **Share → Add to Home Screen**.

The installed app launches in its own window. After the first online visit, the interface can open offline and reconnect automatically. The service worker caches only static interface files. Scans, live status and report downloads require a connection to the server.

You can use an HTTPS reverse proxy or enable a second listener directly.

```sh
./byteterrain serve /mnt/storage --port 8080 --https-port 8443 \
  --tls-cert /etc/byteterrain/chain.pem --tls-key /etc/byteterrain/server.key
```

The same options work with `service install`. Grant the service account read access to both files and keep the private key restricted. Use a certificate valid for the hostname or IP you open. Restart the service after renewing the certificate. If the certificate chain ends with a self-signed CA, its public certificate is available at `/byteterrain-ca.crt`. Before trusting a private CA, verify its SHA-256 fingerprint through an independent trusted channel.

HTTPS uses the same bind address as HTTP. Both listeners remain unauthenticated. Restrict access to a trusted network.

## System service

On a systemd host with `useradd` and `runuser`, install directly from the extracted binary.

```sh
sudo ./byteterrain service install /mnt/storage /mnt/backup --port 8080 --interval 1h
byteterrain service status
sudo byteterrain service logs
```

By default, the installer creates a dedicated unprivileged `byteterrain` account and checks directory access. If access fails, grant the account read and traversal permission on the directories you intend to expose and traversal on their parents. For example, on an ACL-enabled filesystem with accessible parent directories, use `sudo setfacl -m u:byteterrain:rx /mnt/storage`. Apply appropriate permissions to private subdirectories separately and rerun installation.

Installation writes the binary to `/usr/local/bin/byteterrain`, configuration to `/etc/byteterrain/config.toml` and the unit to `/etc/systemd/system/byteterrain.service`. It enables startup at boot, starts the service and prints the dashboard addresses. The service keeps data in `/var/lib/byteterrain` and logs to journald. If a target mount disappears, the service keeps the previous map and retries on the next scan.

To upgrade, rerun installation with the new binary and the full set of desired targets and options. Reports are preserved.

```sh
sudo byteterrain service stop
sudo byteterrain service start
sudo byteterrain service restart
```

Remove the unit and installed binary with `sudo byteterrain service uninstall`. To also delete configuration and report data, use `sudo byteterrain service uninstall --purge` instead and confirm with `DELETE`. The system account remains so existing access rules retain their owner.

### Scanning protected directories

To include protected directories on the root filesystem, install with the opt-in flag and your usual listener and schedule options.

```sh
sudo ./byteterrain service install / --full-scan --host 127.0.0.1 --interval 1h
```

The HTTP service keeps an empty capability set. A separate systemd worker runs as `byteterrain-scan` for each scan with only `CAP_DAC_READ_SEARCH`. It sees the filesystem read-only, accepts a configured target number through a local Unix socket and returns file metadata. The web service writes the SQLite index and SVGs. Mount boundaries, symlinks, exclusions and hard-link deduplication still apply. Drive usage can differ from the sum of allocated file blocks.

**Privacy:** Everyone with dashboard access can see private filenames, paths and sizes from the configured targets. Restrict access to trusted devices. The scanner does not open regular files for reading. Reinstall without `--full-scan` to remove the worker and socket. Previous snapshots remain available until they expire or are removed.

## Options

| Option | Default | Purpose |
| --- | --- | --- |
| `--full-scan` | Off | Include protected directories with a separate worker during service operation |
| `--host` | `0.0.0.0` | HTTP bind address |
| `--port` | `8080` | HTTP port |
| `--https-port` | Off | Additional HTTPS port |
| `--tls-cert` | | Server certificate chain in PEM format |
| `--tls-key` | | Private key in PEM format |
| `--interval` | `1h` | Delay after a scan, minimum 1 minute |
| `--no-schedule` | Off | Wait for manual scans |
| `--output` | `./byteterrain-data` | Private data directory for scan and serve |
| `--keep` | `30` | SVG reports per target |
| `--exclude` | None | Repeatable basename or relative path glob, such as `'*.tmp'` or `'build/*'` |
| `--version` | | Print version |
| `--help` | | Show usage |

## Development

Use the Go version listed in [go.mod](go.mod). Browser tests require Node.js and Playwright.

```sh
go vet ./...
go test -race ./...
CGO_ENABLED=0 go build -o byteterrain .
npm install --no-save playwright@1.58.2
npx playwright install chromium
node tests/browser.cjs
bash release.sh v0.1.0
```

The release script writes AMD64 and ARM64 archives and SHA-256 checksums to `dist/`. The systemd test changes system services and runs only on disposable CI runners.

[Brand assets](branding/) · [MIT license](LICENSE)

<img src="branding/patch.svg" width="100" alt="ByteTerrain patch">

## Continuous integration and releases

Pull requests to `main` run Go checks, browser tests, systemd lifecycle tests and Linux builds for AMD64 and ARM64. All four checks must pass on an up-to-date branch.

**Ready-for-review pull requests from this repository merge automatically** once CI passes. Keep a PR in draft while it needs review. Marking it ready starts a fresh run. Fork contributions require a manual merge.

CI squash-merges the tested revision and publishes the Linux archives and SHA-256 checksums from the resulting commit. Manual merges run the same checks on `main` before publication. Releases start at `v0.1.0` and increment the patch version.
