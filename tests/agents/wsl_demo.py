"""Run a repeatable OpenCode permission prompt through the installed Windows helper."""
import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

from model import local_model


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--opencode", default="opencode", help="OpenCode 1.18.21 executable")
    parser.add_argument("--plugin", type=Path, help="path printed by the Agent Key WSL installer, in Linux form")
    args = parser.parse_args()
    executable = shutil.which(args.opencode)
    if not executable:
        parser.error("OpenCode was not found. Install 1.18.21 or supply --opencode.")
    version = subprocess.check_output([executable, "--version"], text=True).strip()
    if version != "1.18.21":
        parser.error(f"found OpenCode {version}; this test is pinned to 1.18.21")
    config_home = Path(os.environ.get("XDG_CONFIG_HOME") or Path.home() / ".config")
    installed_config = Path(os.environ.get("OPENCODE_CONFIG_DIR") or config_home / "opencode")
    plugin = args.plugin or installed_config / "plugins" / "agent-key.js"
    if not plugin.is_file():
        parser.error(f"{plugin} is missing. Run Agent Key install in Windows and select this WSL distro.")

    with tempfile.TemporaryDirectory(prefix="agent-key-wsl-") as scratch, local_model() as model:
        root = Path(scratch)
        project = root / "agent-key-demo"
        project.mkdir()
        config = root / "config" / "opencode"
        (config / "plugins").mkdir(parents=True)
        shutil.copyfile(plugin, config / "plugins" / "agent-key.js")
        (config / "opencode.json").write_text(json.dumps({
            "model": "local/test",
            "permission": {"bash": "ask"},
            "provider": {"local": {
                "npm": "@ai-sdk/anthropic",
                "name": "Agent Key local test",
                "options": {"baseURL": f"http://127.0.0.1:{model.server_port}/v1", "apiKey": "fixture"},
                "models": {"test": {"name": "Agent Key test", "limit": {"context": 100000, "output": 1000}}},
            }},
        }), encoding="utf-8")
        env = {key: value for key, value in os.environ.items() if not key.startswith("OPENCODE_")}
        env.update(XDG_CONFIG_HOME=str(root / "config"), XDG_DATA_HOME=str(root / "data"),
                   XDG_STATE_HOME=str(root / "state"), OPENCODE_CONFIG_DIR=str(config),
                   OPENCODE_DISABLE_DEFAULT_PLUGINS="1", OPENCODE_DISABLE_AUTOUPDATE="1",
                   OPENCODE_DISABLE_MODELS_FETCH="1")
        print("Type 'test the key' in OpenCode and leave the shell approval prompt open.", flush=True)
        print("Choose Allow once or Reject, then exit OpenCode to see the result.", flush=True)
        model.armed = True
        result = subprocess.run([executable], env=env, cwd=project, check=False)
        proof = project / "agent-key-proof"
        if proof.exists():
            print(f"Approved test command ran {len(proof.read_text())} time(s).")
        elif not model.armed:
            print("The local model requested the test command. It did not execute.")
        else:
            print("The local model did not receive a tool-enabled prompt.")
        return result.returncode


if __name__ == "__main__":
    raise SystemExit(main())
