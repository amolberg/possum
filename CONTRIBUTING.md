# Contributing

## Naming

| What | Scheme | Example |
| --- | --- | --- |
| Branches | `type/short-description` | `feat/gnome-standby` |
| Commits | [Conventional Commits](https://www.conventionalcommits.org) | `fix(dygma): retry when the port is busy` |
| Versions | [Semantic Versioning](https://semver.org), tagged with a `v` | `v0.2.0` |
| Device IDs | lowercase, brand or product line, never renamed | `msi-gpu` |

Types are `feat`, `fix`, `docs`, `refactor`, `test`, `build` and `chore`. The
scope is a device ID or a package in `internal/`. `main` always works; changes
go through a branch.

## Layout

| Path | Contents |
| --- | --- |
| `cmd/possum` | command line and dialogs |
| `internal/app` | the order in which things happen when going dark and waking up |
| `internal/device` | one driver per kind of device |
| `internal/display` | monitors |
| `internal/input` | notices someone at the keyboard or mouse, and hides that from the desktop |
| `internal/openrgb` | client for OpenRGB's SDK protocol, and its server |
| `internal/hardware` | finds all hardware, supported or not |
| `internal/session` | lock screen and suspend, through systemd-logind |
| `internal/state` | what to restore, saved on disk |
| `internal/config` | the config file |
| `gui` | settings window; only calls the command line |
| `packaging` | desktop entry, icon, udev rules, service, PKGBUILD |

## Adding a device

See [docs/adding-hardware.md](docs/adding-hardware.md). Coding agents should start
with [AGENTS.md](AGENTS.md).

## Testing

`make test` runs without any hardware. `make test-openrgb` goes through sleeping
and waking with a real OpenRGB server and pretend devices. Try real hardware with
`possum try DEVICE`, which turns off a single device for a few seconds, and then
`possum sleep --for 20s`, which wakes up by itself.
