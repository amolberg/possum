<!-- For new hardware, see docs/adding-hardware.md. For anything else, describe the
change and delete the rest. Don't include serial numbers or other personal data. -->

## What this adds

<!-- One or two sentences. -->

## Hardware

- Device:
- Hardware ID (from `possum devices --json`):
- Source of the protocol (link):
- Other models that this covers, and how you know:

## What a person saw on the real device

- [ ] `possum try <id>`: every light went out
- [ ] It came back exactly as it was, also with a different color or effect
- [ ] The device works normally afterwards
- [ ] `possum sleep --for 20s` went dark and woke up again

Not tested, or known problems:

## Checks

- [ ] Every byte that is sent comes from the source above, none is guessed
- [ ] Nothing is stored in the device's memory, or it is explained here
- [ ] `make test` passes
- [ ] Written with a coding agent (which is fine; it helps with the review)
