# NeoKey USB protocol v1

The host opens the NeoKey runtime USB identity `239A:8100` exclusively at 115200 8N1 with DTR asserted. USB CDC data and mass storage share the board. The boot configuration disables the console, MIDI and HID. [Pinned board configuration](https://github.com/adafruit/circuitpython/blob/10.3.2/ports/atmel-samd/boards/adafruit_neokey_trinkey_m0/mpconfigboard.mk) · [USB CDC configuration](https://docs.circuitpython.org/en/latest/shared-bindings/usb_cdc/)

Frames use ASCII followed by LF. Both sides ignore unknown or oversized lines and buffer fragmented input. The board's 32-byte line limit excludes LF.

| Host sends | Board replies | Meaning |
|---|---|---|
| `AK1 hello` | `AK1 ready`, then optionally `AK1 dashboard` | Begin a connection. The optional frame advertises support for the full dashboard palette. |
| `AK1 disconnected` | `AK1 alive` | Slow blinking red. |
| `AK1 idle` | `AK1 alive` | Solid red with current firmware. |
| `AK1 working` | `AK1 alive` | Solid blue. |
| `AK1 attention` | `AK1 alive` | Slow blinking amber. |
| `AK1 finished` | `AK1 alive` | Slowly pulsing blue. |
| `AK1 done` | `AK1 alive` | Legacy green completion state. |

With older firmware, the host uses the legacy `idle` and `done` commands for the additional states. The board emits `AK1 touch` or `AK1 press` on a debounced rising edge during an active connection. The host refreshes the LED state at least once a second. The handshake has a two-second deadline. Either side abandons the connection after roughly 3.5 seconds without its peer. The board then blinks red on its own and accepts a new hello. Only the computer holds session metadata.
