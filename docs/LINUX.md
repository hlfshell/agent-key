# agent-key on Linux

agent-key runs as your desktop user and opens its dashboard in a GTK desktop window. It controls a NeoKey Trinkey M0 over USB and brings your existing terminal or editor windows forward.

## Get started

1. Extract the `amd64` (x86-64) or `arm64` Linux release. Install the desktop dependencies. On Ubuntu 24.04:

   ```sh
   sudo apt install gsettings-desktop-schemas python3-gi gir1.2-gtk-3.0 gir1.2-webkit2-4.1
   sudo apt install gir1.2-ayatanaappindicator3-0.1
   ```

   The second command adds optional tray support. Your desktop needs to support StatusNotifier or AppIndicator icons. Run `bash flash-neokey.sh` for a fresh board. On a board already running the bundled CircuitPython and `boot.py`, copy `restore/key_lights.py` and then `restore/code.py` to **CIRCUITPY**, eject it, and unplug and reconnect.
2. Put the binary at a stable path. The installer records its absolute path in your agent hooks.

   ```sh
   ./agentkey install codex
   ```

3. In another terminal, restart Codex. Open **/hooks**, review and trust the agent-key hooks. Then start a fresh turn. If Codex pauses to request approval, the key should blink amber. Respond in Codex itself.
4. Touch the copper pad or run `"$HOME/.local/bin/agentkey" show` to open the dashboard. Choose the existing terminal window next to the session. While a session is waiting on you or ready for another task, press the mechanical switch to focus its linked window.

`install claude opencode` enables those adapters as well. Run setup inside your graphical login so the helper can reach your compositor. The installer puts the executable in `~/.local/bin/agentkey` and starts it. Run the installer from each new release to replace the installed binary and restart the helper. Set `AGENT_KEY_INSTALL_DIR` to use a different absolute installation directory.

## Dashboard scaling and diagnostics

Run `agentkey doctor` while the helper is running. It checks Python, GTK 3, WebKit2GTK 4.1, desktop settings and DPI in the helper’s environment. A login service can have different settings from your shell. If GTK reports an invalid DPI, the dashboard uses 96 DPI for its own process. Valid custom DPI settings stay in effect.

If doctor reports missing desktop settings, install `gsettings-desktop-schemas` and ensure the helper’s `XDG_DATA_DIRS` includes the directory containing `glib-2.0/schemas`. Restart the helper after changing its environment.

## NixOS

Run `nix run github:hlfshell/agent-key -- serve` to start the wrapped helper with GTK, WebKit, Python, desktop schemas and tray support. For graphical login with Home Manager, add `inputs.agent-key.url = "github:hlfshell/agent-key";` to your flake and include the following in your home configuration with `inputs` in scope.

```nix
imports = [ inputs.agent-key.homeManagerModules.default ];
services.agent-key.enable = true;
```

The module manages the package and user service. To set up the agent hooks, run `agentkey install codex claude opencode` once, leave sign-in startup unchecked and restart your graphical session. The installer copies a standalone executable to `~/.local/bin` for the hooks. Use the Home Manager service for the dashboard so it inherits the packaged dependencies. Rerun setup after upgrading to refresh the hook executable.

## Start at sign-in

An interactive install opens a GTK setup window when available. Claude Code, OpenCode, and start at sign-in are selected by default. Codex is available as an additional choice. Set `AGENT_KEY_TEXT_INSTALL=1` for terminal setup. Installation adds **agent-key** to the application menu so it can start the helper and open the dashboard. Choosing **yes** creates a per-user XDG startup entry for the installed binary. The helper starts at the next graphical sign-in. A noninteractive install leaves the existing startup choice in place.

GNOME, KDE Plasma, and [Hyprland with UWSM](https://wiki.hypr.land/useful-utilities/uwsm/) can use the XDG entry. Without XDG autostart, the installer also tries to add a startup block to an editable default Hyprland config. For externally managed or custom Hyprland configurations, it prints the command to add to your own config. Use [Hyprland’s startup configuration](https://wiki.hypr.land/configuring/core/autostart/) for your version.

Rerun install and answer **no** or run `agentkey uninstall` to remove the startup entry. To remove only one agent’s hooks and keep the startup setting, use `agentkey uninstall codex` or substitute your agent.

## Codex approval alerts

Codex sends `PermissionRequest` before it knows whether a person will see a prompt. Agent-key keeps the session in **Working** for `dontAsk` and `bypassPermissions`. It also checks the user’s Codex config and selected default profile for `approvals_reviewer = "auto_review"` or `approval_policy = "never"`. Missing or unreadable configuration leaves alerts enabled. Direct question hooks bypass the reviewer filter. When Codex reports an accepted `request_user_input_async` via `PostToolUse`, the alert stays active through background work until the next prompt, stop, interruption or session end. Plain chat messages do not generate question hooks.

The hook cannot report every command-line or project override. When overriding the configured reviewer, launch Codex with `AGENT_KEY_CODEX_REVIEWER=user codex` for manual review or `AGENT_KEY_CODEX_REVIEWER=auto_review codex` for automatic review. These settings affect agent-key notifications only. Agent-key never approves or denies a tool call.

The Codex adapter reads metadata from session, prompt, permission, tool and turn-end hooks. It emits no approval decision. When Codex declines an approval without a tool result, the alert clears at turn end or interruption. Permission hooks do not expose a tool-call ID, so requests with the same turn and tool share an alert. Question alerts depend on Codex exposing the question tool through its lifecycle hooks.

The dashboard uses the title supplied by the harness or Codex's local session index, with the project name as a fallback. If a linked window closes, the session row shows **Window closed** and offers to relink it. The row stays until the harness reports that the session ended or its events expire. Codex can keep a thread open after you switch away from it. [Codex SessionEnd](https://learn.chatgpt.com/docs/hooks#sessionend)

## Customize the lights

Open **Settings → Lights**. Choose a state, adjust RGB, effect, cycle time and brightness, then use **Flash on key** to preview or **Save** to keep the settings. **Device → LED calibration** adjusts gamma and individual red, green and blue channel gains. Settings are saved in `~/.config/agent-key/lights.json` by default. The board has its own defaults, and the helper applies your preferences when it connects to current firmware.

By default, solid red and solid blue cycle through all connected sessions. Blinking amber cycles through permissions, questions, then sessions ready for another task. Pulsing blue cycles through finished sessions. A press opens the dashboard when there is no eligible session or the selected session has no linked window. Touch always opens the dashboard. You can change press behavior under **Settings → Lights**. Old settings that used the previous **Cycle through permissions, questions, then ready sessions** default for idle or working now use **Cycle through connected sessions** for those states.

The helper opens a browser if GTK cannot start. To pick browser mode explicitly, start the helper with `AGENT_KEY_BROWSER=1 agentkey serve`.

## Window switching

| Desktop | What the helper uses |
|---|---|
| Hyprland | `hyprctl` from the current Hyprland session |
| KDE Plasma on Wayland | [kdotool](https://github.com/jinliu/kdotool) on your PATH |
| Ubuntu GNOME on Wayland | The [Window Calls](https://extensions.gnome.org/extension/4724/window-calls/) GNOME Shell extension and `busctl` |
| X11 | `wmctrl` on your PATH |

Install the backend appropriate for your desktop. USB alerts and the dashboard work without a window backend. Use `agentkey doctor` to check the detected desktop and USB state. If opening the serial device returns a permission error, check the device's group. Ubuntu typically uses `dialout`. Restart your login session after changing group membership.

## Quick test

With the helper running, try `agentkey demo`, `agentkey show`, and `agentkey demo clear`. The demo runs independently of Codex. `agentkey demo touch` and `agentkey demo press` exercise the hardware actions without a board. For a real Codex approval test, leave the CLI's permission prompt waiting, check for a waiting request in `agentkey doctor`, then link the window and press the key.

Build from source with `go build -o agentkey ./cmd/agentkey` on Linux.
