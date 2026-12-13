"""agent-key for Adafruit #5020. Protocol and timing are in docs/protocol.md."""
import time
import gc
import board
import digitalio
import neopixel
import supervisor
import touchio
import usb_cdc


# Compile lighting separately to limit peak heap usage on the SAMD21.
gc.collect()
from key_lights import DEFAULTS, animate, parse_override
gc.collect()

LED_PRESS = (18, 32, 42)
LED_STARTUP_BLUE = 12


def elapsed(now, then):
    return (now - then) & 0x1fffffff


class Contact:
    def __init__(self):
        self.raw = False
        self.stable = False
        self.changed = 0

    def rising(self, value, now):
        if value != self.raw:
            self.raw = value
            self.changed = now
        if value != self.stable and elapsed(now, self.changed) >= 35:
            self.stable = value
            return value
        return False


key = digitalio.DigitalInOut(board.SWITCH)
key.switch_to_input(pull=digitalio.Pull.DOWN)
pad = touchio.TouchIn(board.TOUCH)
pixel = neopixel.NeoPixel(board.NEOPIXEL, 1)
port = usb_cdc.data
if port:
    port.timeout = 0
    port.write_timeout = 0
press = Contact()
touch = Contact()
line = bytearray()
overflow = False
mode = b"standalone"
style = DEFAULTS[b"disconnected"]
started = supervisor.ticks_ms()
last_host = started
flash = None
previous = None

while True:
    now = supervisor.ticks_ms()
    if not port or not port.connected:
        mode = b"standalone"
        if line:
            line = bytearray()
        overflow = False
    elif elapsed(now, last_host) > 3500:
        mode = b"standalone"

    if port and port.connected and port.in_waiting:
        for ch in port.read(min(64, port.in_waiting)) or b"":
            if ch == 10:
                if not overflow:
                    if line == b"AK1 hello":
                        mode = b"idle"
                        last_host = now
                        style = DEFAULTS[mode]
                        port.write(b"AK1 ready\nAK1 dashboard\nAK1 rgb\n")
                    elif mode != b"standalone" and line[:4] == b"AK1 ":
                        frame = bytes(line)
                        name = frame[4:]
                        replacement = (parse_override(frame) if name.startswith(b"rgb ")
                                       else DEFAULTS.get(name))
                        if replacement is not None:
                            mode = name
                            style = replacement
                            last_host = now
                            port.write(b"AK1 alive\n")
                line = bytearray()
                overflow = False
            elif len(line) < 32:
                line.append(ch)
            else:
                overflow = True

    if press.rising(key.value, now):
        if mode == b"standalone":
            flash = now
        else:
            port.write(b"AK1 press\n")
    if touch.rising(pad.value, now) and mode != b"standalone":
        port.write(b"AK1 touch\n")

    if mode != b"standalone":
        color = animate(style, now)
    elif flash is not None and elapsed(now, flash) < 200:
        color = LED_PRESS
    elif started is not None and elapsed(now, started) < 600:
        phase = elapsed(now, started)
        color = (0, min(phase, 600 - phase) // 12, LED_STARTUP_BLUE)
    else:
        color = animate(DEFAULTS[b"disconnected"], now)
    if started is not None and elapsed(now, started) >= 600:
        started = None
    if flash is not None and elapsed(now, flash) >= 200:
        flash = None
    if color != previous:
        pixel[0] = color
        previous = color
    time.sleep(0.01)
