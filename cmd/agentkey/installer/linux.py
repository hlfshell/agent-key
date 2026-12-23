"""Collect Linux installation choices on the graphical desktop."""
import json
import sys

try:
    import gi
    gi.require_version("Gtk", "3.0")
    from gi.repository import Gtk
except (ImportError, ValueError):
    sys.exit(3)

if not Gtk.init_check()[0]:
    sys.exit(3)

selected = set(json.load(sys.stdin))
dialog = Gtk.Dialog(title="agent-key setup")
dialog.set_default_size(490, 350)
dialog.set_position(Gtk.WindowPosition.CENTER)
dialog.add_button("Cancel", Gtk.ResponseType.CANCEL)
install = dialog.add_button("Install", Gtk.ResponseType.OK)
install.get_style_context().add_class("suggested-action")
dialog.set_default_response(Gtk.ResponseType.OK)
body = dialog.get_content_area()
body.set_border_width(24)
body.set_spacing(12)
title = Gtk.Label()
title.set_markup("<span size='xx-large' weight='bold'>Set up agent-key</span>")
title.set_xalign(0)
body.pack_start(title, False, False, 0)
description = Gtk.Label(label="Choose the agents to connect to this Linux desktop.")
description.set_xalign(0)
body.pack_start(description, False, False, 0)
agents = {}
for key, name in (("claude", "Claude Code"), ("opencode", "OpenCode"), ("codex", "Codex")):
    check = Gtk.CheckButton(label=name)
    check.set_active(key in selected)
    agents[key] = check
    body.pack_start(check, False, False, 0)

def update_install(_button=None):
    install.set_sensitive(any(button.get_active() for button in agents.values()))

for check in agents.values():
    check.connect("toggled", update_install)
startup = Gtk.CheckButton(label="Start agent-key when I sign in")
startup.set_active(True)
body.pack_start(startup, False, False, 10)
update_install()
dialog.show_all()
if dialog.run() == Gtk.ResponseType.OK:
    print(json.dumps({"agents": [key for key, check in agents.items() if check.get_active()],
                      "startup": startup.get_active()}))
dialog.destroy()
