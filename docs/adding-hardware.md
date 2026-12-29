# Adding support for new hardware

This guide is for people and their coding agents. It leads from "my keyboard
stays lit" to a pull request. The [rules that protect
hardware](../AGENTS.md#rules-that-protect-peoples-hardware) apply throughout.

1. [Identify the device](#1-identify-the-device)
2. [Check whether you need a driver](#2-check-whether-you-need-a-driver)
3. [Find the protocol](#3-find-the-protocol)
4. [Write the driver](#4-write-the-driver)
5. [Test it on the real device](#5-test-it-on-the-real-device)
6. [Install it](#6-install-it)
7. [Contribute it](#7-contribute-it)

## 1. Identify the device

```sh
possum devices          # what works and what doesn't
possum devices --json   # the same with a hardware_id, e.g. "usb 046d:c547"
```

Then find out how it is connected:

```sh
lsusb -v -d 046d:c547                             # interfaces and descriptors
grep -H . /sys/class/hidraw/*/device/uevent       # /dev/hidraw nodes
lspci -nn -v                                      # graphics cards, with subsystem IDs
```

These commands don't change anything. If OpenRGB is installed, `possum devices`
starts it to look for devices, as opening OpenRGB would; `possum set openrgb off`
prevents that.

If the device isn't connected right now, you can still write the driver, but not
finish it: steps 5 to 7 have to wait. Tell the user so, and keep the work on a
local branch.

Ask the user which light bothers them, and what color or effect it shows now. You
will need that to check that it comes back.

## 2. Check whether you need a driver

Take the first answer that applies:

1. **The device is off or has no lights.** Nothing to do.
2. **OpenRGB supports it**, and the user is fine with using it. Install OpenRGB 1.0 or later and run
   `possum devices` again. If the device shows up and works, there is no code to
   write. If its lights don't come back, see [OpenRGB in the
   README](../README.md#openrgb).
3. **possum supports a sibling.** If a driver exists for the same product line and
   a source confirms that this model uses the same commands, adding its ID is
   enough: to `Drivers` in `internal/device/device.go`, or to `msiCards` in
   `internal/device/msigpu.go`, and to the udev rules.
4. **Otherwise it needs a driver.** That is also the way to go if OpenRGB finds
   the device but can't turn it off or restore it, or if the user doesn't want
   OpenRGB.

For devices that OpenRGB doesn't know, consider contributing to OpenRGB as well.
More people benefit, and possum gets it for free.

## 3. Find the protocol

Good places to look, best first. Don't stop at the first one: another project may
know a better command, and two sources that agree are worth more than one.

1. OpenRGB's source, in `Controllers/`. Search for the vendor and product ID.
2. Other open source projects for the device: `ckb-next`, `openrazer`, `libratbag`,
   `solaar`, `liquidctl`, `headsetcontrol`, or the vendor's own if it is open.
3. Vendor documentation.
4. A USB capture of the vendor's software changing the light, for example with
   Wireshark and a Windows virtual machine. Ask the user first: a capture also
   contains what they type.

possum is licensed under GPL-3.0-or-later. Describe protocols in your own code,
and only copy code whose license allows it. Name the source in a comment, as the
existing drivers do.

**If there is no source, stop here.** Don't experiment on the user's device. Tell
them what you found, and offer to open a [hardware
request](https://github.com/amolberg/possum/issues/new?template=hardware.yml)
instead.

Find out these things before writing code:

- What turns the light off? A brightness or "off" command is better than painting
  everything black, because it usually leaves the user's colors alone.
- Can the current state be read? If so, it can be restored exactly.
- Does any command store something in the device? If the sources don't agree on what
  a command does, treat it as if it does. Leave it out if the light also goes off
  without it, and otherwise mention it to the user and in the pull request.
- Does it stay off when nothing talks to the device?
- Which interface takes the commands? Devices often have several `hidraw` nodes.
- Does other software hold on to the device, and what happens then?

## 4. Write the driver

Start from the one that is most like your device:

| Connected through | Model your driver on |
| --- | --- |
| USB HID (`/dev/hidraw*`), most devices | `arctis.go` |
| USB HID on a motherboard | `aura.go` |
| Serial port (`/dev/ttyACM*`) | `dygma.go`, which reads and restores settings |
| I2C on a graphics card | `msigpu.go` |
| Another program that owns the device | `streamdeck.go`, which asks it over D-Bus |

A driver implements `Device` from `internal/device/device.go`:

| Method | What it must do |
| --- | --- |
| `Info` | Describe the device. `ID` is what users type: lowercase, the brand or product line, never renamed later. `Light` says what goes dark, e.g. "key lighting". `Kind` is the closest one in `internal/hardware/hardware.go`; a mousepad counts as `Mouse`. Fill in `OpenRGB` with the detectors that would find the same device, from `internal/openrgb/testdata/detectors.json`. |
| `Access` | Say why the device can't be used, in words that help the user. |
| `Snapshot` | Return everything `Restore` needs. **It must not change anything**: it is saved to disk before `Dark` runs, so that not even a crash loses the user's settings. |
| `Dark` | Turn all lights off, without storing it in the device if possible. |
| `Restore` | Put back exactly what `Snapshot` saw. If the state can't be read, go back to a documented default, and say so in the `Note` of `Info`, e.g. "comes back at full brightness". |

`Decorative` is only for lighting built into the PC, on motherboards and graphics
cards. `possum lights off` turns it off for good, so it has to be able to store
that in the hardware.

HID devices without numbered reports expect a zero byte in front of the data.

Keep what you send in a function of its own that returns the bytes, like
`arctisBlack`, so that it can be tested without the device.

Checklist:

- [ ] Driver in `internal/device/<id>.go`, with the source of the protocol
- [ ] Entry in `Drivers` in `internal/device/device.go`, listing only USB IDs that
      a source or a test confirms
- [ ] Test for the bytes it sends in `internal/device/device_test.go`
- [ ] Rule in `packaging/udev/60-possum.rules`, so that it works without root
- [ ] Row in the table of supported hardware in `README.md`, saying which model was
      tested. Until step 5 is done, write "not tested yet".
- [ ] The source, in the License section of `README.md`, if it isn't there already
- [ ] Line in `CHANGELOG.md` under `## Unreleased`
- [ ] `make test` passes and `gofmt -l .` prints nothing

`make test` fails if the README row or a udev rule is missing.

## 5. Test it on the real device

You can't see the light, so do this together with the user. Tell them what is
about to happen before each step.

1. Install the udev rule, which needs root. Then plug the device in again.

   ```sh
   sudo cp packaging/udev/60-possum.rules /etc/udev/rules.d/
   sudo udevadm control --reload
   ```

2. Build it and check that the device is listed as "goes dark":

   ```sh
   make && build/possum devices
   ```

3. Turn off only this device for five seconds. The session isn't locked and the
   monitors stay on.

   ```sh
   build/possum try <id>
   ```

   Ask the user: **Did every light on it go out? Did it come back exactly as it
   was? Does the device still work normally?** If it stays dark, plug it in again or
   use the vendor's software. `possum wake` only helps if `try` reported an error;
   otherwise possum believes that it has restored the device.
4. Do it again with a different color or effect set, to be sure that it restores
   the user's choice and not a default.
5. When all of that works, ask the user before trying the whole thing. It locks the
   session, turns off the monitors, and wakes up after 20 seconds:

   ```sh
   build/possum sleep --for 20s
   ```

If the user says no to one of the questions, fix it before going on. What can't be
fixed decides whether this is ready to share:

- **Fine, if you say so in the `Note`, the README and the pull request:** the light
  comes back at a default because its state can't be read, or a small light on the
  device can't be controlled.
- **Not ready:** the main light stays on, it doesn't come back at all, or the device
  misbehaves afterwards.

## 6. Install it

Do this whether or not the user wants to contribute. It gives them a possum that
supports their device.

1. Check which name and address the commit will carry, as they become public if it is
   shared later: `git config user.name; git config user.email`. Offer the user their
   GitHub no-reply address instead, set only for this repository.
2. Commit on a branch, following [CONTRIBUTING.md](../CONTRIBUTING.md). `make package`
   only sees what is committed.

   ```sh
   git switch -c feat/<id>
   git add <the files you changed>
   git commit    # feat(<id>): support the <brand and model>
   ```

3. Install it as described in the [README](../README.md#install), and remove the
   rule from step 5, as the new package brings its own:

   ```sh
   sudo rm /etc/udev/rules.d/60-possum.rules
   ```

4. Tell the user that an update of possum replaces this version. Until a release
   supports the device, they would have to install it again.

## 7. Contribute it

First [ask the user](../AGENTS.md#offering-to-contribute), and only go on if they
say yes.

1. Bring the branch up to date: `git fetch origin && git rebase origin/main`. Then
   run `make test` again.
2. Check that nothing personal is in the diff, the commit or the description:
   serial numbers, user and host names, paths in the home directory, network
   addresses.
3. Write the description from the [template](../.github/PULL_REQUEST_TEMPLATE.md).
   Report what was really tested and what wasn't.
4. Show the user the full diff and the description, and wait for their approval.
5. Open the pull request from their account:

   ```sh
   gh repo fork amolberg/possum --remote --remote-name fork
   git push -u fork feat/<id>
   gh pr create --repo amolberg/possum --title "feat(<id>): support the <brand and model>" --body-file <file>
   ```

6. Give the user the link. Mention that the maintainer may have questions, and that
   only someone with the device can answer some of them.

A pull request is easy to merge if it adds one device, names its sources, passes
`make test`, and says plainly what a person saw the hardware do.
