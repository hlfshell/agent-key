# Test agent-key

## Development tests

```sh
go test -buildvcs=false ./...
python3 scripts/test_firmware.py
./scripts/test_agents.sh
```

The Docker tests use Claude Code 2.1.238 and OpenCode 1.18.21 with a local model fixture. They hold real permission requests, verify the selected session and request, and check approval, denial, and a text-only turn. Once the images are built, the tests run without network access.

Run the Win32 tests on Windows with `go test -buildvcs=false ./cmd/agentkey`. They exercise window identity, duplicate titles, stale handles, and restoring a minimized window.

## Firmware regression test on Linux

Stop the desktop helper, plug in one flashed NeoKey and run the following after a cold boot. The LED changes rapidly during this test. Cover it if needed.

```sh
python3 scripts/test_neokey.py --connections 10 --cycles 2
python3 scripts/test_neokey.py --stress 3000
```

Each connection requires the full handshake and each cycle checks all six named states and five RGB effects. The stress run uses dim RGB values, checks heartbeat expiry, reconnects with a fragmented hello after an oversized line, then maintains the connection for five heartbeats. Restart the helper afterward and confirm `agentkey doctor` still reports **Connected** after five seconds. Unplug for five seconds and reconnect without reset. The helper should reconnect automatically.

Keep the lighting code in `key_lights.py` so the SAMD21 compiles smaller modules separately. Combining everything into `code.py` caused a startup `MemoryError` on the pinned runtime even when USB storage worked and the files matched. The desktop simulation cannot catch this. Run the physical test after firmware changes.

## ARM64 and hardware check

1. Start with one Adafruit NeoKey Trinkey M0. In the release folder, run `.\flash-neokey.ps1` on Windows or `bash flash-neokey.sh` on Linux and accept the reconnect test. It checks the USB runtime, CircuitPython version and all three script files.
2. Follow the [quick start](QUICKSTART.md). Check that `doctor` reports a connected COM port. Unplug and reconnect while an alert is pending, then confirm the amber state returns.
3. Start two agent sessions in separate windows and link both from the dashboard. While they are idle and the light is solid red, press three times to verify that focus moves from the first window to the second and back. Start work without a permission prompt and repeat while the light is solid blue. Then leave a permission prompt open in each agent and repeat while the light blinks amber. Answering one prompt should leave the other alert active.
4. Resolve the second request. Check the blue completion pulse, then send a new prompt and check for solid blue while the agent works.
5. Close the sessions, check for blinking red, and press to open the dashboard.

## Repeatable WSL prompt

Install the agent-key adapter for your WSL distro on Windows. Extract `agent-key-wsl-test.zip` in WSL, then run `python3 wsl_demo.py` with OpenCode 1.18.21. This starts a throwaway project and a local model. Type `test the key`, leave the permission prompt open and check `agentkey.exe doctor` on Windows. Run once with **Allow once** and again with **Reject**. The approved test should execute exactly once and the denied test should leave no output file.

## Windows virtual desktop check

On Windows 11 24H2 or 25H2, link two sessions to terminal windows on different virtual desktops. Keep both sessions idle and press the key three times. Verify that each press switches to the linked desktop, focuses its terminal, and leaves the terminal on its original desktop. Repeat with one window minimized. On other Windows builds, an off-desktop link should show a message with the **Win+Tab** shortcut.

### Linux window and question checks

Run `go test ./cmd/agentkey ./internal/attention`. The tests cover matching Codex terminal titles alongside a shell and browser, genuinely ambiguous windows, a press before the first desktop scan, nested agents, and a fresh question after a previous cycle. The Hyprland test uses a temporary command stub and does not move real windows.

For a desktop check, start two sessions in separate terminals. Run `agentkey doctor` and check the linked count. Ask one agent to post a selectable question while it continues working. Confirm **Question waiting** remains visible through other tool calls. Use `agentkey demo press` to exercise the same focus handler without a USB key. Answer the question and check that the alert clears. With duplicate terminal titles, verify the helper asks you to choose a window rather than guessing.
