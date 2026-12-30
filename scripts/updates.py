"""Stage standalone client assets for the GitHub release."""
import hashlib
import json
import shutil
import sys
from pathlib import Path

dist = Path("dist")
hashes = {}
for platform in ("linux-amd64", "darwin-amd64", "darwin-arm64", "windows-amd64"):
    suffix = ".exe" if platform.startswith("windows") else ""
    for client in ("wowsync", "wowsync-gui"):
        target = dist / f"{client}-{platform}{suffix}"
        source = Path("bin") / platform / (client + suffix)
        if not source.exists():
            continue
        shutil.copyfile(source, target)
        hashes[target.name] = hashlib.sha256(target.read_bytes()).hexdigest()
(dist / "updates.json").write_text(json.dumps({"version": sys.argv[1], "sha256": hashes}))
