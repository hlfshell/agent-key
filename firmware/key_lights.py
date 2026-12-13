import math

# Defaults for a key with no companion or an older companion. RGB overrides
# from the app already contain calibrated PWM. NeoPixel brightness stays at 1.
LED_OFF = (0, 0, 0)
LED_RED = (229, 72, 77)
LED_BLUE = (62, 99, 221)
LED_AMBER = (245, 165, 36)
GAMMA = 2.6


def pwm(color, brightness):
    r, g, b = color
    return (round(255 * (r * brightness / 255) ** GAMMA),
            round(255 * (g * brightness / 255) ** GAMMA),
            round(255 * (b * brightness / 255) ** GAMMA))


DEFAULTS = {
    b"disconnected": (pwm(LED_RED, .60), b"blink", 2200),
    b"idle": (pwm(LED_RED, .45), b"solid", 2200),
    b"working": (pwm(LED_BLUE, .70), b"solid", 2200),
    b"attention": (pwm(LED_AMBER, 1), b"blink", 1600),
    b"finished": (pwm(LED_BLUE, .85), b"pulse", 3000),
    b"done": ((0, 38, 4), b"solid", 3000),  # legacy host
}


def animate(style, now):
    color, effect, period = style
    if effect == b"solid":
        return color
    phase = (now % period) / period
    if effect == b"blink":
        return color if phase < .55 else LED_OFF
    if effect == b"double":
        return color if phase < .09 or .19 <= phase < .28 else LED_OFF
    if effect == b"pulse":
        level = (.22 + .78 * (1 - math.cos(2 * math.pi * phase)) / 2) ** GAMMA
        r, g, b = color
        return (round(r * level), round(g * level), round(b * level))
    return LED_OFF


def parse_override(frame):
    fields = frame.split()
    if len(fields) != 5 or len(fields[2]) != 6:
        return None
    effect = fields[3]
    if effect not in (b"solid", b"blink", b"pulse", b"double", b"off"):
        return None
    try:
        # The Trinkey's compact CircuitPython build omits bytes.decode().
        packed = int(fields[2], 16)
        period = int(fields[4])
    except (ValueError, OverflowError):
        return None
    if not (0 <= packed <= 0xffffff and 400 <= period <= 6000):
        return None
    return ((packed >> 16, (packed >> 8) & 255, packed & 255), effect, period)
