# possum

Makes a running PC look like it is off.

possum turns off the RGB lighting, the lights on peripherals and the monitors,
and locks the session. Everything keeps running, and you can still reach the PC
over SSH.

## Use

Click **Play Dead** in the application menu or taskbar, or run:

```sh
possum sleep              # play dead
possum sleep --for 30s    # the same, but wake up by itself; good for a first try
possum wake               # put everything back
possum status
possum devices            # what possum can control on this PC
possum lights off         # motherboard and graphics card lighting off for good
```

To wake the PC while sitting at it, **type your password and press Enter**, as
on the lock screen you can't see. Nothing else wakes it, though monitors that
possum can only put in standby light up for a moment when the mouse is moved.
Over SSH, use `possum wake`; the session stays locked.

`possum lights off` is stored in the hardware, so it also applies during boot
and while the PC is shut down. `possum lights on` brings back a rainbow effect.

## Supported hardware

| ID | Device | |
| --- | --- | --- |
| `aura` | ASUS motherboards with an Aura USB controller | tested on ROG STRIX X870E-E |
| `msi-gpu` | MSI GeForce RTX 5080 Gaming Trio OC | see [adding a card](CONTRIBUTING.md#graphics-cards) |
| `dygma` | Dygma keyboards | tested on Raise 2; close Bazecor first |
| `streamdeck` | Elgato Stream Deck, with or without StreamController | tested on MK.2 with StreamController |
| `arctis` | SteelSeries Arctis Nova Pro base station screen | |

Monitors are switched off through DDC/CI if they can be woken that way, on any
desktop. Others are put in standby, which currently needs KDE Plasma on Wayland.

Lights without a software switch stay on: the case's power LED, network port
LEDs, and the power LEDs of some USB devices.

## Install

On Arch Linux, from a clone of this repository:

```sh
make package
sudo pacman -U build/possum-git-*.pkg.tar.zst
systemctl --user enable --now possum.service
```

Elsewhere, with Go 1.26 or later and ddcutil installed:

```sh
make && sudo make install
sudo udevadm control --reload && sudo udevadm trigger
systemctl --user enable --now possum.service
```

The service runs once at login. It restores your settings if the PC was
restarted while playing dead.

## Configure

All settings are optional, in `~/.config/possum/config.toml`:

```toml
lock = true         # false: don't lock; only "possum wake" wakes the PC
ignore = []         # device IDs to leave alone, e.g. ["streamdeck"]
monitors = "auto"   # "dpms": always use standby, "none": leave monitors on
```

## Roadmap

- Viewing the desktop remotely while the PC plays dead
- More devices, for example through OpenRGB
- Standby on GNOME and other desktops
- Packages for the AUR and Debian

## License

GPL-3.0-or-later. The lighting protocols were worked out by
[OpenRGB](https://openrgb.org), [Bazecor](https://github.com/dygmalab/bazecor)
and [ggoled](https://github.com/JerwuQu/ggoled).
