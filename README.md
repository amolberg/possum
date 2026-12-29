# possum

Makes a running PC look like it is off.

possum turns off the RGB lighting, the lights on peripherals and the monitors,
and locks the session. Everything keeps running, and you can still reach the PC
over SSH.

## Use

Click **Play Dead** in the application menu or taskbar. **Possum** in the menu,
or a right click on Play Dead, opens the settings window: it shows all hardware
and lets you choose what goes dark. Everything also works in a terminal:

```sh
possum sleep              # play dead
possum sleep --for 30s    # the same, but wake up by itself; good for a first try
possum wake               # put everything back
possum devices            # all hardware and what happens to it
possum try dygma          # turn off a single device for a few seconds
possum set                # the current settings
possum lights off         # motherboard and graphics card lighting off for good
```

### Waking up

At the PC, **keep moving the mouse or tapping keys for about two seconds**. The
lock screen appears; unlock it and everything else comes back too. A single bump
does nothing, and after a minute without input the PC plays dead again. What you
type before the lock screen appears is ignored.

Over SSH, use `possum wake`; the session stays locked.

For this, possum has to be allowed to read your keyboard and mouse. It only
looks at when they are used, not at what you type. The device rules of OpenRGB
and of some vendors' software already allow it for many devices. For the others,
the desktop decides: any input lights up monitors in standby for a moment, and
if it goes on, they stay on. Monitors that were powered off instead stay dark,
but typing the password still wakes the PC.

### Choosing what goes dark

```sh
possum set monitors leave      # only turn off lights
possum set streamdeck leave    # leave one device alone; undo with "dark"
possum set HDMI-A-2 standby    # a gentler way to turn a monitor off
possum set lock off            # don't lock; then only "possum wake" wakes it
```

`possum devices` shows the names. The choices are stored in
`~/.config/possum/config.toml`.

Some monitors beep when they are powered on. Setting them to `standby` may
avoid that, and so may a "buzzer" option in the monitor's own menu.

`possum lights off` is stored in the hardware, so it also applies during boot
and while the PC is shut down. `possum lights on` brings back a rainbow effect.

## Supported hardware

| ID | Device | |
| --- | --- | --- |
| `aura` | ASUS motherboards with an Aura USB controller | tested on ROG STRIX X870E-E |
| `msi-gpu` | MSI GeForce RTX 5080 Gaming Trio OC | this exact model only; [adding others](docs/adding-hardware.md#2-check-whether-you-need-a-driver) |
| `dygma` | Dygma keyboards | tested on Raise 2; close Bazecor first |
| `streamdeck` | Elgato Stream Deck, with or without StreamController | tested on MK.2 with StreamController |
| `arctis` | SteelSeries Arctis Nova Pro base station screen | not confirmed by a person yet |

Everything else that [OpenRGB](https://openrgb.org) supports works through it:
hundreds of keyboards, mice, headsets, memory modules, fans, LED strips,
motherboards and graphics cards. See [OpenRGB](#openrgb).

Monitors are powered off through DDC/CI if they can be woken that way, on any
desktop. Others are put in standby, which currently needs KDE Plasma on Wayland
and only works for all monitors at once: if you leave one monitor on, those that
only support standby stay on too.

Lights without a software switch stay on: the case's power LED, network port
LEDs, and the power LEDs of some USB devices.

### Is your hardware missing?

Install [OpenRGB](#openrgb) first; that may be all it takes. If something still
stays lit, your coding agent can probably add it. Tell it:

> Install possum from https://github.com/amolberg/possum and add support for my
> hardware.

The repository has [instructions for agents](AGENTS.md) that cover finding the
protocol, testing safely together with you, and opening a pull request if you want
to share the result. To do it yourself, see [Adding
hardware](docs/adding-hardware.md). Or open a [hardware
request](https://github.com/amolberg/possum/issues/new?template=hardware.yml).

## OpenRGB

Install OpenRGB 1.0 or later and possum uses it for all devices that it has no
driver of its own for. There is nothing to set up, but some things to know:

- **Getting your lights back.** Most devices can't tell what they are showing,
  so possum may not know what to restore. `possum devices` says which ones. To be
  sure, save a profile in OpenRGB and run `possum set openrgb-profile NAME`, or
  choose it in the settings window. It is loaded when the PC wakes up.
- **OpenRGB's server.** If you run it, possum uses it and knows exactly what to
  restore. Otherwise possum runs its own while the PC plays dead, with a copy of
  your OpenRGB settings.
- **Room lights** such as Philips Hue are left alone.
- `possum set openrgb off` turns this off.

This has been tested with two real devices and OpenRGB's pretend ones. Please
report what works and what doesn't.

## Install

On Arch Linux, from a clone of this repository:

```sh
make package
sudo pacman -U build/possum-git-*.pkg.tar.zst
systemctl --user enable --now possum.service
```

The settings window needs `pyside6` and `kirigami-addons`.

Elsewhere, with Go 1.26 or later and ddcutil installed:

```sh
make && sudo make install
sudo udevadm control --reload && sudo udevadm trigger
systemctl --user enable --now possum.service
```

The service runs once at login. It restores your settings if the PC was
restarted while playing dead.

## Roadmap

- Viewing the desktop remotely while the PC plays dead
- Standby on GNOME and other desktops
- Packages for the AUR and Debian

## License

GPL-3.0-or-later. The lighting protocols were worked out by
[OpenRGB](https://openrgb.org), [Bazecor](https://github.com/dygmalab/bazecor)
and [ggoled](https://github.com/JerwuQu/ggoled).
