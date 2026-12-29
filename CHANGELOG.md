# Changelog

## 0.5.0

- Changed: a bump of the mouse or a single key no longer lights anything up.
  Keep going for about two seconds to get the lock screen, which goes dark again
  after a minute without input
- Fixed: monitors in standby flashed while typing the password, and letters got
  lost
- The Arctis Nova Pro base station screen is confirmed to go dark

## 0.4.0

- `possum try` to turn off a single device for a few seconds
- `possum devices --json` includes hardware IDs
- Guides for adding hardware, for people and coding agents

## 0.3.1

- Monitors in standby go dark again faster when the mouse is moved

## 0.3.0

- Support for all devices that OpenRGB 1.0 or later can control
- `possum set openrgb-profile` to load an OpenRGB profile when waking up

## 0.2.0

- `possum devices` shows all hardware, color-coded, with what happens to it
- `possum set` and a settings window to choose what goes dark
- Monitors can be left on, all or individually, or put in standby
- The Play Dead button offers to wake the PC if it is already playing dead
- Changed: `ignore` and `monitors` in the config file are replaced by `[devices]`

## 0.1.0

- `possum sleep` and `possum wake` for the motherboard, graphics card, keyboard,
  Stream Deck, headset base station and monitors
- `possum lights` to switch motherboard and graphics card lighting for good
- Taskbar button with a confirmation dialog
- Arch Linux package
