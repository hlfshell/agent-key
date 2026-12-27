# agent-key

[This blog](https://hlfshell.ai/posts/a-very-click-xmas/) post discusses the project and the context of its rapid creation.

`agent-key` uses the an [Adafruit Neo Trinkey](https://www.adafruit.com/product/5020) to act as a status light and window switcher for coding agents.agent-key runs on Linux and Windows (both base Windows and WSL) for both `amd64` and `arm64`. It tracks Claude Code, OpenCode, Codex, and any other harnesses that support hooks.

`agent-key` consists of two parts - the CircuitPython code for the key itself, and a golang `agent-key` app for the associated OS to allow it to control window focus.

![agent-key on Linux with a connected NeoKey, a blue working light and a Codex session linked to its terminal](docs/images/agent-key-linux-dashboard.png)

## Notice

Per my [self imposed rules](https://www.hlfshell.ai/posts/ai-and-my-projects/) on how I believe this disclosure should go, I am notifying you, the user, that this project is largely **_vibe-coded_**. My oversight was the design and oversight, working through several renditions until I was happy with the output, and tested it across the target computers I intended these to work for. While it is not _blind_ adherence to whatever the AI wanted, it is in no way the careful oversight I usually aim to deliver. Do what you will with this information.

## Getting started

### 1. Download and flash the key

Download the [release ZIP](https://github.com/hlfshell/agent-key/releases) for your desktop and extract it. Choose `amd64` for Intel or AMD PCs and `arm64` for ARM PCs. For WSL, use the Windows ZIP. Standalone AMD64 and ARM64 executables are also available for each platform. Run a standalone executable with `serve` to use it without configuring hooks, launchers, or sign-in startup. You can also [build the ZIPs from source](#build-test-and-customize).

Plug in one **Adafruit NeoKey Trinkey M0**. Close any running agent-key helper or serial monitor. On Linux, make sure `udisksctl` and Python 3 are installed. From the extracted folder, run the flasher for your desktop.

| Desktop                               | Flash command                              | Built-in agent setup         |
| ------------------------------------- | ------------------------------------------ | ---------------------------- |
| [Linux](docs/LINUX.md)                | `bash flash-neokey.sh`                     | Codex, Claude Code, OpenCode |
| [Windows and WSL](docs/QUICKSTART.md) | `.\flash-neokey.ps1` in Windows PowerShell | Claude Code, OpenCode        |

Confirm the flash and double-tap the tiny **RESET** button when prompted. Leave the key plugged in while it writes. Accept the verification test, then follow the prompts to unplug and reconnect **without pressing reset**. Look for **PASS** to confirm the key answered over USB and acknowledged LED commands. See the [firmware guide](docs/RESTORE.md) for upgrades and troubleshooting.

### 2. Start the desktop app

**Linux** — Install the [desktop and window manager dependencies](docs/LINUX.md) first. From the extracted folder, run these commands in your graphical session. Keep only the agent names you use on the second line.

```sh
./agentkey install codex claude opencode
```

The installer opens a setup window on graphical Linux desktops with GTK available. Claude Code, OpenCode, and sign-in startup are checked by default. The installer places the binary in `~/.local/bin/agentkey` and starts it for this login. Run `./agentkey install` from a newer extracted release to replace and restart the installed helper. Restart your agent sessions after installing. In Codex, open `/hooks`, review and trust the agent-key hooks, then start a new turn.

**Windows and WSL** — Double-click `agentkey.exe`. The setup window checks Claude Code, OpenCode, sign-in startup, and every detected WSL distribution by default. If WSL has no distributions, it checks native Windows. The installer starts the helper immediately and adds an **agent-key** Start menu shortcut. Restart your agents. Windows handles the USB connection for WSL.

### 3. Try an alert and link a window

Run these commands from a second terminal. On Windows, use PowerShell in the extracted folder.

| Check                                    | Linux                              | Windows                     |
| ---------------------------------------- | ---------------------------------- | --------------------------- |
| Look for **Connected** and a device port | `~/.local/bin/agentkey doctor`     | `.\agentkey.exe doctor`     |
| Make the key blink amber                 | `~/.local/bin/agentkey demo`       | `.\agentkey.exe demo`       |
| Clear the test alert                     | `~/.local/bin/agentkey demo clear` | `.\agentkey.exe demo clear` |

Touch the copper pad to open the dashboard. Agent-key links a detected session when it finds a clear window match. Use **Choose window** on Linux or **Actions** on Windows to replace the match or link a window yourself. Use **Remove** or **Remove session** to hide a session and clear its alerts for the current connection. When an agent reports a parent session, expand **Subagents** under that parent. When a permission request appears, press the mechanical switch to bring that window forward. Answer in the agent. The key never approves a request for you.

### Dashboard and taskbar

On **Linux**, run `agentkey doctor` to check dashboard dependencies and display scaling. The [Linux guide](docs/LINUX.md#nixos) includes a Nix flake and Home Manager setup. The optional system tray icon mirrors the key's light. Open its menu to jump to a linked session, open the dashboard, change light settings, or turn on **Do not disturb**. Closing the dashboard keeps the helper running. The tray requires Ayatana AppIndicator and a compatible desktop panel.

On **Windows**, look for the agent-key icon in the taskbar notification area or under **Show hidden icons**. It mirrors the key’s status. Click it to open the dashboard, or right-click for sessions, **Do not disturb**, and **Quit agent-key**. If Windows blocks a focus change, agent-key flashes the linked window’s taskbar button.

## What the key does

These are the default actions. Each press advances one session and wraps after the last. Link each session to a separate window to see the focus change. If the selected session has no linked window, the dashboard opens so you can choose one.

| Light               | State                               | Pressing the switch                                        |
| ------------------- | ----------------------------------- | ---------------------------------------------------------- |
| Slow blinking red   | No sessions connected               | Opens the dashboard                                        |
| Solid red           | Sessions idle                       | Cycles through connected sessions                          |
| Solid blue          | Sessions working                    | Cycles through connected sessions                          |
| Slow blinking amber | A question or permission is waiting | Cycles through permissions, questions, then ready sessions |
| Slowly pulsing blue | A session is ready for another task | Cycles through finished sessions                           |

Session details stay on the computer. The key receives lighting commands and sends button events over USB.

## Build, test, and customize

With Go 1.26.5 and Python 3 installed, run `python3 scripts/package.py` from the repository root. It verifies the pinned CircuitPython runtime and creates the Linux, Windows and firmware restore ZIPs in `dist/`. Extract the ZIP for your desktop and follow the steps above.

To run the tests on Linux, use the commands below. The last command uses Docker to test Claude Code and OpenCode against a local model.

```sh
go test -buildvcs=false ./...
python3 scripts/test_firmware.py
./scripts/test_agents.sh
```

See the [test guide](docs/TESTING.md) for the hardware, stress and WSL checks.

- To change the Windows dashboard colors, edit [the Windows palette](cmd/agentkey/palette_windows.go) and rebuild.
- To change the physical LED colors and effects on Linux, open **Settings → Lights**. Standalone firmware defaults are in [key_lights.py](firmware/key_lights.py).
- To connect another agent, open **Settings → Agent harnesses** on Linux or **Setup** on Windows, or read the [event format](docs/harness.md).

Project code is [MIT licensed](LICENSE). The release bundles preserve the license notices for CircuitPython, Go, and the dependencies.
