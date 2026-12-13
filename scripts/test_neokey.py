"""Exercise a real NeoKey on Linux with the desktop service stopped."""
import argparse
import array
import fcntl
import os
from pathlib import Path
import select
import termios
import time
import tty

READY = b"AK1 ready\nAK1 dashboard\nAK1 rgb\n"
ALIVE = b"AK1 alive\n"


def find_port():
    ports = []
    for entry in Path("/sys/class/tty").glob("ttyACM*"):
        usb = (entry / "device").resolve().parent
        try:
            if ((usb / "idVendor").read_text().strip() == "239a" and
                    (usb / "idProduct").read_text().strip() == "8100"):
                ports.append("/dev/" + entry.name)
        except FileNotFoundError:
            pass
    if len(ports) != 1:
        raise SystemExit(f"Expected one NeoKey data port, found {ports}")
    return ports[0]


def exchange(fd, command, reply, attempts=1):
    received = bytearray()
    data = b"AK1 " + command + b"\n"
    for _ in range(attempts):
        if os.write(fd, data) != len(data):
            raise SystemExit(f"Short write sending {command!r}")
        if read_reply(fd, reply, received):
            return
    raise SystemExit(f"No {reply!r} after {command!r}, received {received[:128]!r}")


def read_reply(fd, reply, received):
    end = time.monotonic() + .25
    while time.monotonic() < end:
        if not select.select([fd], [], [], max(0, end - time.monotonic()))[0]:
            break
        chunk = os.read(fd, 256)
        if not chunk:
            raise SystemExit("NeoKey disconnected")
        received.extend(chunk)
        if reply in received:
            return True
    return False


def stress_test(fd, count):
    # Exercise the parser and garbage collector without flashing bright colors.
    effects = (b"solid", b"blink", b"pulse", b"double", b"off")
    for i in range(count):
        frame = b"rgb %06X %s %d" % (i % 8, effects[i % len(effects)], 400 + (i % 57) * 100)
        exchange(fd, frame, ALIVE)
    time.sleep(4)
    os.write(fd, b"AK1 idle\n")
    if select.select([fd], [], [], .25)[0]:
        raise SystemExit("Unexpected reply after the 3.5 second heartbeat timeout")
    # Overflow must end at LF and the next hello can span multiple USB reads.
    os.write(fd, b"x" * 80 + b"\nAK1 he")
    time.sleep(.05)
    os.write(fd, b"llo\n")
    if not read_reply(fd, READY, bytearray()):
        raise SystemExit("No reply to the fragmented hello")
    for _ in range(5):
        time.sleep(1)
        exchange(fd, b"rgb 030946 pulse 3000", ALIVE)
    print(f"Passed {count} RGB commands, expiry, fragmented reconnect and five heartbeats")


def check(port, cycles, stress):
    fd = os.open(port, os.O_RDWR | os.O_NOCTTY | os.O_NONBLOCK)
    try:
        fcntl.ioctl(fd, termios.TIOCEXCL)
        tty.setraw(fd, termios.TCSANOW)
        settings = termios.tcgetattr(fd)
        settings[4] = settings[5] = termios.B115200
        termios.tcsetattr(fd, termios.TCSANOW, settings)
        fcntl.ioctl(fd, termios.TIOCMBIS, array.array("i", [termios.TIOCM_DTR]))
        termios.tcflush(fd, termios.TCIFLUSH)
        exchange(fd, b"hello", READY, attempts=8)
        for _ in range(cycles):
            for command in (b"idle", b"working", b"attention", b"finished", b"done", b"disconnected",
                            b"rgb 030946 solid 2200", b"rgb E65202 blink 1600", b"rgb 030946 pulse 3000",
                            b"rgb 030946 double 400", b"rgb 000000 off 6000"):
                exchange(fd, command, ALIVE)
        if stress:
            stress_test(fd, stress)
    finally:
        try:
            termios.tcflush(fd, termios.TCOFLUSH)
            fcntl.ioctl(fd, termios.TIOCNXCL)
        finally:
            os.close(fd)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--connections", type=int, default=1)
    parser.add_argument("--cycles", type=int, default=1)
    parser.add_argument("--stress", type=int, default=0, metavar="COUNT",
                        help="send COUNT dim RGB commands per connection, then check expiry and recovery")
    args = parser.parse_args()
    if min(args.connections, args.cycles) < 1 or args.stress < 0:
        parser.error("connections and cycles must be positive and stress must be non-negative")
    for i in range(args.connections):
        port = find_port()
        try:
            check(port, args.cycles, args.stress)
        except OSError as error:
            raise SystemExit(f"{port} failed ({error}). Check permissions and stop the helper first.") from error
        print(f"{port} connection {i + 1} passed, {args.cycles} full LED cycles", flush=True)
        time.sleep(.05)
