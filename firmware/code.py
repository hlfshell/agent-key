"""Agent Key for Adafruit #5020. Protocol and timing are in docs/protocol.md."""
import time
import board
import digitalio
import neopixel
import supervisor
import touchio
import usb_cdc


# NeoPixel colors use (red, green, blue), each channel from 0 to 255.
# Keep levels low for a USB desk light. The desktop palette lives in palette_windows.go.
LED_OFF = (0, 0, 0)
LED_DISCONNECTED = (30, 0, 4)
LED_IDLE = (32, 0, 5)
LED_WORKING = (15, 25, 66)
LED_ATTENTION = (48, 22, 0)
LED_ATTENTION_LOW = (3, 1, 0)
LED_FINISHED_HUE = (50, 83, 220)
LED_FINISHED_SCALE = max(1, max(LED_FINISHED_HUE))
LED_LEGACY_DONE = (0, 38, 4)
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
                        port.write(b"AK1 ready\n")
                        port.write(b"AK1 dashboard\n")
                    elif mode != b"standalone" and line in (
                        b"AK1 idle", b"AK1 attention", b"AK1 done",
                        b"AK1 disconnected", b"AK1 working", b"AK1 finished"
                    ):
                        mode = bytes(line[4:])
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

    if mode == b"attention":
        color = LED_ATTENTION if now % 1800 < 900 else LED_ATTENTION_LOW
    elif mode == b"working":
        color = LED_WORKING
    elif mode == b"finished":
        phase = now % 2400
        brightness = 8 + min(phase, 2400 - phase) // 22
        red, green, blue = LED_FINISHED_HUE
        color = (red * brightness // LED_FINISHED_SCALE,
                 green * brightness // LED_FINISHED_SCALE,
                 blue * brightness // LED_FINISHED_SCALE)
    elif mode == b"done":
        color = LED_LEGACY_DONE
    elif mode == b"idle":
        color = LED_IDLE
    elif flash is not None and elapsed(now, flash) < 200:
        color = LED_PRESS
    elif started is not None and elapsed(now, started) < 600:
        phase = elapsed(now, started)
        color = (0, min(phase, 600 - phase) // 12, LED_STARTUP_BLUE)
    else:
        color = LED_DISCONNECTED if now % 2000 < 700 else LED_OFF
    if started is not None and elapsed(now, started) >= 600:
        started = None
    if flash is not None and elapsed(now, flash) >= 200:
        flash = None
    if color != previous:
        pixel[0] = color
        previous = color
    time.sleep(0.01)
