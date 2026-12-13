# NeoKey USB protocol v1

The host opens the NeoKey runtime USB identity `239A:8100` exclusively at 115200 8N1 with DTR asserted. USB CDC data and mass storage share the board. The boot configuration disables the console, MIDI and HID. [Pinned board configuration](https://github.com/adafruit/circuitpython/blob/10.3.2/ports/atmel-samd/boards/adafruit_neokey_trinkey_m0/mpconfigboard.mk) · [USB CDC configuration](https://docs.circuitpython.org/en/latest/shared-bindings/usb_cdc/)

Frames use ASCII followed by LF. Both sides ignore unknown or oversized lines and buffer fragmented input. The board's 32-byte line limit excludes LF.

| Host sends | Board replies | Meaning |
|---|---|---|
| `AK1 hello` | `AK1 ready`, optionally `AK1 dashboard` and `AK1 rgb` | Begin a connection and advertise the full state palette and RGB overrides if supported. |
| `AK1 disconnected` | `AK1 alive` | Slow blinking red. |
| `AK1 idle` | `AK1 alive` | Solid red with current firmware. |
| `AK1 working` | `AK1 alive` | Solid blue. |
| `AK1 attention` | `AK1 alive` | Slow blinking amber. |
| `AK1 finished` | `AK1 alive` | Slowly pulsing blue. |
| `AK1 done` | `AK1 alive` | Legacy green completion state. |
| `AK1 rgb RRGGBB effect period` | `AK1 alive` | Override the light with gamma-corrected PWM channels in hexadecimal, an effect, and a cycle length in milliseconds. Effects are `solid`, `blink`, `pulse`, `double`, and `off`. The cycle length must be within 400–6000 ms. |

With older firmware, the host uses the legacy `idle` and `done` commands for the additional states. The board emits `AK1 touch` or `AK1 press` on a debounced rising edge during an active connection. The host retries hello every 250 ms within the two-second handshake window. A repeated ready resets the LED send timer because hello returns the key to idle. The host ignores capabilities before ready and acknowledgements before its first LED write. It reports a connection once the board acknowledges an LED command, then refreshes the LED state at least once a second. Either side abandons the connection after roughly 3.5 seconds without its peer. The board then blinks red on its own and accepts a new hello. Only the computer holds session metadata.

The preferred colors are ordinary display RGB. The host scales each channel by the selected brightness, applies gamma (2.6 by default), and applies a per-channel gain before quantizing to an 8-bit PWM value. The firmware uses the same default correction for its built-in palette. Pixel library brightness stays at full scale to avoid a second brightness adjustment. The actual appearance varies with the individual LED and viewing conditions. [Adafruit’s FancyLED color and gamma guide](https://learn.adafruit.com/fancyled-library-for-circuitpython/led-colors)
