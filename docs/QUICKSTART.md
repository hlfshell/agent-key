# agent-key

agent-key shows which agent sessions are idle, working, waiting for you, or ready for another task. It opens the terminal or editor window you already use.

## Install and connect

1. Extract the ZIP on Windows 11 (x64 or ARM64) and plug in the NeoKey. For an unflashed board, run `.\flash-neokey.ps1` in PowerShell and follow the prompts. If you are upgrading an existing board, copy `restore/key_lights.py` and then `restore/code.py` to the root of **CIRCUITPY**, eject the drive, and unplug/replug. The included CircuitPython runtime and `boot.py` can stay in place if they are already installed.
2. Double-click **agentkey.exe** under your usual Windows account. The setup window checks Claude Code, OpenCode, start at sign-in, and all detected WSL distributions by default. If WSL has no distributions, native Windows is checked. Choose **Install**. The installer starts the helper and adds **agent-key** to the Start menu so you can reopen it after quitting. Run `.\agentkey.exe install --text` for terminal setup.
3. Restart your agents. Agent-key automatically links an unambiguous window match. Use **Actions** beside a session to change the link, focus its window, or remove the session from agent-key. Expand **Subagents** when the parent relationship is available.

## Use the key

The agent-key icon in the taskbar notification area mirrors the key’s status. Windows may place it under **Show hidden icons**. Click it to open the dashboard, or right-click to jump to a session, toggle **Do not disturb**, or quit. Closing the dashboard keeps the helper running.

| Light | Meaning | Mechanical switch |
|---|---|---|
| Slow blinking red | No sessions connected | Open agent-key. |
| Solid red | Connected sessions are idle | Cycle through connected sessions. |
| Solid blue | Sessions are working | Cycle through connected sessions. |
| Slow blinking amber | Permissions or questions are waiting | Cycle through permissions, questions, then ready sessions. |
| Slowly pulsing blue | A session has finished and there are no alerts | Cycle through finished sessions. |

Each press tries to bring the selected existing window forward. The light continues reflecting the agent’s state until the agent reports a change. Answer requests in the agent. Touching the copper pad always opens agent-key for window assignment.

Native consoles can link directly. WSL and editor sessions can also match by title. Choose the window manually if several candidates match. The switch targets the outer window, so in a window with several tabs or panes you may need to switch tabs or panes yourself. If Windows declines foreground activation, agent-key flashes the linked window’s taskbar button. On Windows 11 24H2 and 25H2, a press tries to switch directly to the linked window’s virtual desktop. If the switch is unavailable, the dashboard prompts you to use **Win+Tab**.

## Test the installation

In PowerShell, open the extracted folder and run:

```powershell
.\agentkey.exe doctor
.\agentkey.exe demo
```

The helper should report its COM port and the simulated session should blink amber. Touch the pad to see **agent-key test alert**. Run `.\agentkey.exe demo clear` to remove it before testing real sessions. You can use `.\agentkey.exe show` to open the dashboard and `.\agentkey.exe demo touch` or `.\agentkey.exe demo press` to simulate inputs.

For a real focus test, leave an agent’s permission prompt open, link its window if needed, then minimize that window and press the switch. If the helper is waiting for the key, close any serial monitor and replug. If the helper is unavailable, rerun installation. To remove the integration, run `.\agentkey.exe uninstall` and restart the agents.
