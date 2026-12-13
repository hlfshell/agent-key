"""Run the shipping boot.py and code.py against a clock, CDC port and two contacts."""
from pathlib import Path
import runpy
import sys
from types import SimpleNamespace
import unittest
from unittest.mock import patch

FIRMWARE = Path(__file__).resolve().parents[1] / "firmware"


class Port:
    def __init__(self):
        self.connected = True
        self.incoming = bytearray()
        self.writes = []

    @property
    def in_waiting(self):
        return len(self.incoming)

    def read(self, count):
        data = bytes(self.incoming[:count])
        del self.incoming[:count]
        return data

    def write(self, data):
        self.writes.append(data)
        return len(data)


class FirmwareTest(unittest.TestCase):
    def test_boot_interfaces(self):
        calls = []
        modules = {
            "usb_cdc": SimpleNamespace(enable=lambda **kw: calls.append(kw)),
            "usb_hid": SimpleNamespace(disable=lambda: calls.append("hid")),
            "usb_midi": SimpleNamespace(disable=lambda: calls.append("midi")),
        }
        with patch.dict(sys.modules, modules):
            runpy.run_path(str(FIRMWARE / "boot.py"))
        self.assertEqual(calls, ["hid", "midi", {"console": False, "data": True}])

    def test_inputs_heartbeat_and_reconnect(self):
        port = Port()
        key = SimpleNamespace(value=False, switch_to_input=lambda **kw: self.assertEqual(kw, {"pull": "down"}))
        pad = SimpleNamespace(value=False)
        pixel = [None]
        colors = []
        tick = 0

        class Finished(Exception):
            pass

        def sleep(_seconds):
            nonlocal tick
            colors.append(pixel[0])
            tick += 10
            packets = {
                10: b"AK1 pres", 20: b"s\nAK1 idle\n", 30: b"x" * 60 + b"\nAK1 hel",
                50: b"lo\nAK1 attention\n", 3800: b"AK1 idle\n",
                4100: b"AK1 hello\nAK1 done\n",
                4220: b"AK1 working\n", 4250: b"AK1 finished\n",
                4450: b"AK1 disconnected\n", 4680: b"AK1 rgb AA1103 solid 1600\n",
                4700: b"AK1 rgb AAFF03 solid 0\n",
            }
            port.incoming.extend(packets.get(tick, b""))
            pad.value = 80 <= tick < 110 or 130 <= tick < 500
            key.value = 210 <= tick < 230 or 250 <= tick < 500 or 3840 <= tick < 3970
            port.connected = not (4000 <= tick < 4070)
            if tick >= 4800:
                raise Finished

        modules = {
            "time": SimpleNamespace(sleep=sleep),
            "board": SimpleNamespace(SWITCH=1, TOUCH=2, NEOPIXEL=3),
            "digitalio": SimpleNamespace(DigitalInOut=lambda _: key, Pull=SimpleNamespace(DOWN="down")),
            "neopixel": SimpleNamespace(NeoPixel=lambda *_: pixel),
            "supervisor": SimpleNamespace(ticks_ms=lambda: (2**29 - 190 + tick) % 2**29),
            "touchio": SimpleNamespace(TouchIn=lambda _: pad),
            "usb_cdc": SimpleNamespace(data=port),
        }
        with patch.object(sys, "path", [str(FIRMWARE), *sys.path]), patch.dict(sys.modules, modules):
            with self.assertRaises(Finished):
                runpy.run_path(str(FIRMWARE / "code.py"))
        self.assertEqual(b"".join(port.writes).splitlines(), [
            b"AK1 ready", b"AK1 dashboard", b"AK1 rgb", b"AK1 alive",
            b"AK1 touch", b"AK1 press", b"AK1 ready", b"AK1 dashboard", b"AK1 rgb",
            b"AK1 alive", b"AK1 alive", b"AK1 alive", b"AK1 alive", b"AK1 alive",
        ])
        self.assertEqual(set(colors[60:180]), {(230, 82, 2), (0, 0, 0)})
        self.assertEqual(colors[375], (0, 0, 0))
        self.assertEqual(colors[390], (18, 32, 42))
        self.assertEqual(colors[419], (0, 38, 4))
        self.assertEqual(colors[423], (3, 9, 70))
        self.assertGreater(len(set(colors[425:445])), 3)
        self.assertEqual(colors[446], (0, 0, 0))
        self.assertEqual(colors[466], (51, 3, 3))
        self.assertEqual(colors[-1], (170, 17, 3))



if __name__ == "__main__":
    unittest.main()
