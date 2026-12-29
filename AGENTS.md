# Guide for coding agents

possum makes a running PC look like it is off: it turns off lights and monitors,
locks the session, and brings everything back later. It is a Go program for
Linux. People often send their agent here with a request like "install possum" or
"add support for my hardware". This file tells you how to do that well.

## If you are asked to install possum

1. Follow [Install](README.md#install). It needs root for one step; ask the user
   how they want to do that.
2. Run `possum devices` and tell the user what will go dark and what won't.
3. For everything listed as "not supported", ask whether it has lights at all.
   Many mice, webcams and audio interfaces don't.
4. If something does, offer to add support for it, as described below.
5. Explain how to wake the PC before they try it: **keep moving the mouse or
   tapping keys** until the lock screen appears, then unlock it. If it stays
   dark, typing the password and pressing Enter works too. Suggest `possum sleep --for 30s` as a
   first try. Never run `possum sleep` without telling the user first: it locks
   their session and turns off their screens.

## If you are asked to support new hardware

Follow [docs/adding-hardware.md](docs/adding-hardware.md) from top to bottom. In
short: check whether OpenRGB already covers it, find a documented protocol, write
a driver modeled on an existing one, test it together with the user, install it,
and offer to contribute it.

## Rules that protect people's hardware

- **Never guess what to send to a device.** Every byte you write must come from a
  source you can name: OpenRGB, another open source driver, vendor documentation,
  or a capture of the vendor's own software. No fuzzing, no trying values.
- **Never write to an I2C or SMBus address unless the exact card or board is
  known to have the lighting chip there.** The same buses reach memory modules,
  voltage controllers and monitor firmware. A wrong write can break them for good.
- Never write firmware, bootloader or calibration commands.
- Don't store anything in a device's memory unless the user asked for a permanent
  change or the light can't be turned off otherwise. That memory wears out, and mistakes in it survive a reboot.
- Never send DDC/CI power mode 5 to a monitor. Some then only wake up by hand.
- Only claim that something works if the user has seen it. You can't see lights.

## Working on the code

```sh
make            # build into build/
make test       # vet and test; needs no special hardware
make test-openrgb   # test with a real OpenRGB server and pretend devices
gofmt -l .      # must print nothing
```

- Read [CONTRIBUTING.md](CONTRIBUTING.md) for the layout and for how branches and
  commits are named.
- Match the code around you: small functions, few dependencies, and comments that
  say why rather than what.
- Do one thing per pull request. Don't reformat, rename or "improve" other code.
- Don't change version numbers or tags. Describe your change in `CHANGELOG.md`
  under `## Unreleased`; add that heading at the top if it is missing.

## Offering to contribute

Once support for a device works and the user has confirmed it, **ask them once**
whether they want to contribute it. For example:

> Your \<device\> now works with possum. Would you like to share this, so that it
> works for everyone else who has one? I would open a pull request at
> amolberg/possum from your GitHub account. It would be public, and I'll show you
> exactly what is in it first.

- If they agree, follow
  [Contribute it](docs/adding-hardware.md#7-contribute-it).
- If they don't, leave it at that. The version you installed keeps working.
- Never fork, push, or open a pull request or issue without a clear yes. It
  publishes something under the user's name.
