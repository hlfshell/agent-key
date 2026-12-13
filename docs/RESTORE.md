# Restore the agent-key firmware

Use these files for the **Adafruit NeoKey Trinkey M0, product 5020**. Back up your edited board files to the laptop before replacing them.

For a live check, close agent-key and any serial monitor before flashing. Accept the verification prompt. The flasher compares all three files after reconnecting and then checks the USB handshake and LED acknowledgements. Linux uses Python 3 and the included `test_neokey.py`. If the helper is running or the test is skipped, use `agentkey doctor` (Windows `agentkey.exe doctor`) with the helper running. Look for **Connected** and check again after five seconds. Matching files alone cannot tell you whether the program started.

## Guided Windows flashing

Extract the Windows or restore ZIP, plug in one NeoKey and open PowerShell in the extracted folder. Run:

```powershell
.\flash-neokey.ps1
```

The script detects the NeoKey and asks before writing. It gives reset instructions, saves backups under `%LOCALAPPDATA%\AgentKey\firmware-backups`, and asks whether to verify the files again after a full unplug and reconnect. From a source checkout, run `.\scripts\flash-neokey.ps1`. It finds the files in `firmware/` and downloads the pinned UF2 if needed. If your system blocks PowerShell scripts, use the manual steps.

## Guided Linux flashing

Plug in one NeoKey and run the following from the extracted release folder:

```sh
bash flash-neokey.sh
```

From a source checkout, run `./scripts/flash-neokey.sh`. The script uses Bash, standard Linux utilities, and UDisks (`udisksctl`). It reuses a bundled or cached UF2, or downloads the pinned image with `curl`. Backups go under `$XDG_DATA_HOME/agent-key/firmware-backups`, defaulting to `~/.local/share/agent-key/firmware-backups`.

If an older NeoKey bootloader's `TRINKEYBOOT` drive repeatedly resets or hangs during mounting, Adafruit documents a conflict with `fwupd` 2.x. On a systemd machine with `fwupd` running, temporarily stop it with `sudo systemctl stop fwupd.service`, reconnect the key and retry. Restart the service afterward with `sudo systemctl start fwupd.service`. [Adafruit’s Linux troubleshooting](https://learn.adafruit.com/adafruit-pyportal/update-the-uf2-bootloader)

## Manual flashing

1. Double-click the board's small **reset** button. Look for a drive named **TRINKEYBOOT**.
2. Copy the bundled `adafruit-circuitpython-adafruit_neokey_trinkey_m0-en_US-10.3.2.uf2` onto **TRINKEYBOOT**. The board restarts and mounts **CIRCUITPY**. On a source checkout, `python3 scripts/package.py` fetches and verifies the pinned UF2 in `firmware/runtime/`. [Adafruit’s illustrated instructions](https://learn.adafruit.com/adafruit-neokey-trinkey/circuitpython)
3. Copy **boot.py**, **key_lights.py** and **code.py** (in that order) to the root of **CIRCUITPY**, replacing the old scripts. In the source tree all three are in `firmware/`. The pinned build includes the NeoPixel library and the other imports. Leave the UF2 on the laptop after flashing.
4. Let the writes finish, safely eject the drive and unplug/replug. With the helper stopped, check the startup animation and mechanical press flash. With the helper running, use `agentkey.exe demo`, then touch and press the amber key.
5. For later edits, save `code.py` on **CIRCUITPY**. CircuitPython reloads it after the save. Power-cycle after changing `boot.py`. Restoring just the three scripts is sufficient when the matching runtime is already installed.

The runtime is the English (US) CircuitPython 10.3.2 build for `adafruit_neokey_trinkey_m0`. Its SHA-256 is `0617adf1168c9c57ca14ef9cd7ea9d18d9c2df3643ac62bc3ef5f4c0cf8bcaa9`. [Official board download](https://circuitpython.org/board/adafruit_neokey_trinkey_m0/)
