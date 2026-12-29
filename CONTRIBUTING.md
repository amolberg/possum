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
| `internal/openrgb` | client for OpenRGB's SDK protocol, and its server |
| `internal/hardware` | finds all hardware, supported or not |
| `internal/session` | lock screen and suspend, through systemd-logind |
| `internal/state` | what to restore, saved on disk |
| `internal/config` | the config file |
| `gui` | settings window; only calls the command line |
| `packaging` | desktop entry, icon, udev rules, service, PKGBUILD |

## Adding a device

Check first whether OpenRGB supports it, as it then works already. A driver of
its own is worth it for devices that OpenRGB doesn't know, can't turn off, or
can't restore. List the OpenRGB detectors it replaces in `Info`.

1. Implement `Device` in a new file in `internal/device`, or `Decorative` if it
   is purely for looks, and add its finder to `finders` in `device.go`.
2. Add a rule to `packaging/udev/60-possum.rules` if it needs root otherwise.
3. Add it to the table in the README.

`Snapshot` must not change anything. It is saved before any light goes off, so
that a crash can't lose the user's settings.

### Graphics cards

Look up your card with `lspci -nn -s 01:00.0 -v` and add its device and
subsystem IDs to `msiCards` in
`internal/device/msigpu.go`. Only do this for cards that OpenRGB lists under
`MSIGPUv2`: writing to a different chip can do harm.

### Monitors

Never send DDC/CI power mode 5. Some monitors can then only be switched on by
hand.

## Testing

`make test` runs without any hardware. `make test-openrgb` goes through sleeping
and waking with a real OpenRGB server and pretend devices. Try real hardware with
`possum sleep --for 20s`, which wakes up by itself.
