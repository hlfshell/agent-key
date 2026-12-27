"""Desktop window and StatusNotifier tray for the local agent-key dashboard."""
import hashlib
import json
import math
from pathlib import Path
import signal
import sys
import tempfile
import threading
import time
from urllib.parse import urlsplit
from urllib.request import Request, urlopen

try:
    import gi
    gi.require_version("Gtk", "3.0")
    gi.require_version("WebKit2", "4.1")
    from gi.repository import Gio, GLib, Gtk, WebKit2
except (ImportError, ValueError) as error:
    sys.exit(f"agent-key desktop needs PyGObject, GTK 3 and WebKit2GTK 4.1: {error}")

try:
    gi.require_version("AyatanaAppIndicator3", "0.1")
    from gi.repository import AyatanaAppIndicator3 as Indicator
except (ImportError, ValueError):
    Indicator = None


def configure_dpi(settings):
    # GTK stores Xft DPI in 1024ths. WebKit can turn the unset value (-1)
    # into a negative devicePixelRatio on minimal Wayland desktops.
    dpi = settings.get_property("gtk-xft-dpi")
    if dpi <= 0:
        settings.set_property("gtk-xft-dpi", 96 * 1024)
        return "96 DPI (fallback for invalid GTK DPI)"
    return f"{dpi / 1024:g} DPI"


def prepare_display():
    settings = Gtk.Settings.get_default()
    if settings is None:
        sys.exit("No GTK display. Start agent-key in your graphical session.")
    dpi = configure_dpi(settings)
    if sys.argv[1] == "doctor":
        schemas = Gio.SettingsSchemaSource.get_default()
        if not schemas or not schemas.lookup("org.gnome.desktop.interface", True):
            print("Missing desktop settings. Install gsettings-desktop-schemas "
                  "and include its schema directory in the helper's XDG_DATA_DIRS.")
        print(f"PyGObject, GTK 3 and WebKit2GTK 4.1 available · {dpi}")
        sys.exit(0)


class Desktop(Gtk.Application):
    def __init__(self):
        super().__init__()
        self.set_application_id("io.github.agent_key.Desktop")
        self.set_flags(Gio.ApplicationFlags.HANDLES_COMMAND_LINE)
        self.window = self.view = self.indicator = None
        self.url = self.icon = self.menu_key = ""
        self.assets = tempfile.TemporaryDirectory(prefix="agent-key-tray-")
        self.snapshot = {}
        self.styles = {}
        self.style_updated = 0.0
        self.origin = self.token = ""
        self.reader = None

    def do_command_line(self, command_line):
        _, action, address = command_line.get_arguments()
        previous = self.url
        self.url = address
        url = urlsplit(self.url)
        self.origin = f"{url.scheme}://{url.netloc}"
        self.token = url.fragment
        if self.reader is None:
            self.reader = threading.Thread(target=self.watch, daemon=True)
            self.reader.start()
            self.hold()
            GLib.unix_signal_add(GLib.PRIORITY_DEFAULT, signal.SIGTERM, self.stop)
            if Indicator:
                self.indicator = Indicator.Indicator.new(
                    "agent-key", "applications-development", Indicator.IndicatorCategory.HARDWARE)
                self.indicator.set_status(Indicator.IndicatorStatus.ACTIVE)
                self.refresh_tray()
                GLib.timeout_add(100, self.refresh_tray)
        elif previous != address and self.view is not None:
            self.view.load_uri(address)
        if action == "show":
            self.show_window()
        return 0

    def stop(self):
        self.quit()
        return GLib.SOURCE_REMOVE

    def api(self, endpoint, payload=None):
        request = Request(self.origin + "/api/" + endpoint,
                          data=json.dumps(payload).encode() if payload is not None else None,
                          headers={"X-Agent-Key": self.token, "Content-Type": "application/json"})
        with urlopen(request, timeout=2) as response:
            body = response.read()
        return json.loads(body) if body else None

    def watch(self):
        while True:
            try:
                status = self.api("status")
                if time.monotonic() - self.style_updated > 1:
                    self.styles = self.api("lights")["states"]
                    self.style_updated = time.monotonic()
                self.snapshot = status
            except (OSError, ValueError, KeyError):
                pass
            time.sleep(.55)

    def show_window(self, page=""):
        if self.window is None:
            self.window = Gtk.ApplicationWindow.new(self)
            self.window.set_title("agent-key")
            self.window.set_default_size(1180, 850)
            self.view = WebKit2.WebView.new_with_context(WebKit2.WebContext.new_ephemeral())
            self.view.connect("decide-policy", self.allow_navigation)
            self.window.add(self.view)
            self.window.connect("delete-event", self.close_window)
            self.window.show_all()
        if page or not self.view.get_uri():
            base, fragment = self.url.split("#", 1)
            self.view.load_uri(base + ("?page=" + page if page else "") + "#" + fragment)
        self.window.present()

    def close_window(self, window, _):
        window.hide()
        return True

    def allow_navigation(self, _, decision, kind):
        if kind != WebKit2.PolicyDecisionType.NAVIGATION_ACTION:
            return False
        uri = decision.get_navigation_action().get_request().get_uri()
        target = urlsplit(uri)
        if f"{target.scheme}://{target.netloc}" != self.origin:
            decision.ignore()
            return True
        return False

    def action(self, kind, key=None):
        payload = {"kind": kind}
        if key is not None:
            payload["key"] = key
        def send():
            try:
                self.api("action", payload)
            except OSError:
                if kind == "focus":
                    GLib.idle_add(self.show_window)
            if kind == "quit":
                GLib.idle_add(self.quit)
        threading.Thread(target=send, daemon=True).start()

    def refresh_tray(self):
        state = self.snapshot.get("state", "disconnected")
        style = self.styles.get(state, {})
        color = style.get("rgb", "#E5484D")
        period = style.get("period_ms", 2200)
        phase = (int(time.monotonic() * 1000) % period) / period
        effect = style.get("effect", "blink")
        level = 1.0
        if effect == "off" or self.snapshot.get("dnd", False):
            level = 0
        elif effect == "blink":
            level = 1 if phase < .55 else .1
        elif effect == "double":
            level = 1 if phase < .09 or .19 <= phase < .28 else .1
        elif effect == "pulse":
            level = .22 + .78 * (1 - math.cos(math.tau * phase)) / 2
        level = round(level * style.get("brightness", 60) / 100 * 8) / 8
        icon = f"{color}-{level}"
        if self.icon != icon:
            name = "agent-key-" + hashlib.sha256(icon.encode()).hexdigest()[:12]
            path = Path(self.assets.name) / (name + ".svg")
            if not path.exists():
                path.write_text(
                    '<svg xmlns="http://www.w3.org/2000/svg" width="22" height="22" viewBox="0 0 22 22">'
                    '<rect x="3" y="3" width="16" height="16" rx="4" fill="#111318" stroke="#fff" stroke-width="1.6"/>'
                    f'<circle cx="11" cy="11" r="3.6" fill="{color}" opacity="{level}"/></svg>',
                    encoding="utf-8")
            self.indicator.set_icon_full(str(path), "agent-key")
            self.icon = icon
        key = json.dumps(self.snapshot, sort_keys=True)
        if key != self.menu_key:
            menu = Gtk.Menu()
            def item(title, callback=None):
                button = Gtk.MenuItem(label=title)
                if callback is None:
                    button.set_sensitive(False)
                else:
                    button.connect("activate", lambda _: callback())
                menu.append(button)
            item(self.snapshot.get("status", "No agent sessions yet"))
            item(self.snapshot.get("board", "Looking for NeoKey Trinkey"))
            menu.append(Gtk.SeparatorMenuItem())
            for state, title in (("attention", "Waiting"), ("finished", "Ready"), ("working", "Working")):
                rows = [row for row in self.snapshot.get("sessions", []) if row["state"] == state]
                if not rows:
                    continue
                item(title)
                for row in rows:
                    if row.get("window"):
                        item(row["title"], lambda row=row: self.action("focus", row["key"]))
                    else:
                        item(row["title"] + " · Link…", self.show_window)
            menu.append(Gtk.SeparatorMenuItem())
            item("Open dashboard", self.show_window)
            item("Light settings…", lambda: self.show_window("lights"))
            quiet = Gtk.CheckMenuItem(label="Do not disturb")
            quiet.set_active(self.snapshot.get("dnd", False))
            quiet.connect("toggled", lambda _: self.action("dnd"))
            menu.append(quiet)
            menu.append(Gtk.SeparatorMenuItem())
            item("Quit agent-key", lambda: self.action("quit"))
            menu.show_all()
            self.indicator.set_menu(menu)
            self.menu_key = key
        return GLib.SOURCE_CONTINUE


if __name__ == "__main__":
    GLib.set_prgname("agent-key")
    prepare_display()
    application = Desktop()
    try:
        sys.exit(application.run(["agent-key", sys.argv[1], sys.stdin.readline().strip()]))
    finally:
        application.assets.cleanup()
