# Restore the Agent Key firmware

Use these files for the **Adafruit NeoKey Trinkey M0, product 5020**. Back up your edited board files to the laptop before replacing them.

## Guided Windows flashing

Extract either release ZIP, plug in one NeoKey and open PowerShell in the extracted folder. Run:

```powershell
.\flash-neokey.ps1
```

The script detects the NeoKey and asks before writing. It gives reset instructions, saves backups under `%LOCALAPPDATA%\AgentKey\firmware-backups`, and asks whether to verify the files again after a full unplug and reconnect. From a source checkout with a cached UF2, run `.\scripts\flash-neokey.ps1 -FirmwareDirectory .\firmware` instead. If your system blocks PowerShell scripts, use the manual steps.

## Manual flashing

1. Double-click the board's small **reset** button. Look for a drive named **TRINKEYBOOT**.
2. Copy the bundled `adafruit-circuitpython-adafruit_neokey_trinkey_m0-en_US-10.3.2.uf2` onto **TRINKEYBOOT**. The board restarts and mounts **CIRCUITPY**. On a source checkout, `python3 scripts/package.py` fetches and verifies the pinned UF2 in `firmware/runtime/`. [Adafruit’s illustrated instructions](https://learn.adafruit.com/adafruit-neokey-trinkey/circuitpython)
3. Copy **boot.py** and **code.py** to the root of **CIRCUITPY**, replacing the gift scripts. In the source tree both are in `firmware/`. The pinned build includes the NeoPixel library and the other imports. Leave the UF2 on the laptop after flashing.
4. Let the writes finish, safely eject the drive and unplug/replug. With the helper stopped, check the startup animation and mechanical press flash. With the helper running, use `agentkey.exe demo`, then touch and press the amber key.
5. For later edits, save `code.py` on **CIRCUITPY**. CircuitPython reloads it after the save. Power-cycle after changing `boot.py`. Restoring just the two scripts is sufficient when the matching runtime is already installed.

The runtime is the English (US) CircuitPython 10.3.2 build for `adafruit_neokey_trinkey_m0`. Its SHA-256 is `0617adf1168c9c57ca14ef9cd7ea9d18d9c2df3643ac62bc3ef5f4c0cf8bcaa9`. [Official board download](https://circuitpython.org/board/adafruit_neokey_trinkey_m0/)
