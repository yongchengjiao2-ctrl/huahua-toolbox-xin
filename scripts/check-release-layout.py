"""Reject incomplete or stale Windows payloads before publishing."""
import hashlib
import sys
from pathlib import Path


def verify(root):
    index = root / "managed-files.sha256"
    entries = {}
    for row in index.read_text(encoding="utf-8-sig").splitlines():
        digest, name = row.split("  ", 1)
        name = name.replace("\\", "/")
        if name.casefold() in entries or ".." in name.split("/") or ":" in name or name.startswith("/"):
            raise ValueError(name)
        entries[name.casefold()] = digest.lower()
    files = [p for p in root.rglob("*") if p.is_file() and p != index]
    if len(files) != len(entries):
        raise ValueError("unmanaged or missing files")
    for path in files:
        key = path.relative_to(root).as_posix().casefold()
        if path.is_symlink() or "/proxy-clients/" in key or key.endswith((".pdb", ".part", ".tmp")):
            raise ValueError(key)
        with path.open("rb") as f:
            actual = hashlib.file_digest(f,"sha256").hexdigest()
        if entries.pop(key, None) != actual:
            raise ValueError("missing or invalid digest: " + key)
    tool = root / "tools/tiktok-drama-downloader"
    for required in [root / "tools/yt-dlp/yt-dlp.exe", tool / "TikTokDramaDownloader.exe",
                     tool / "runtime/ffmpeg/ffmpeg.exe", tool / "runtime/mihomo/mihomo.exe",
                     tool / "runtime/yt-dlp/qjs.exe",
                     root / "core-engine.exe", root / "cut-engine.exe", root / "admin/ai-preferences.js"]:
        if not required.is_file():
            raise ValueError("missing component: " + str(required))
    for exe in ("yt-dlp.exe", "ffmpeg.exe"):
        if sum(p.name.casefold() == exe for p in files) != 1:
            raise ValueError("duplicate or missing " + exe)
    if b"/api/v1/updater/download/pause" not in (root / "ui/app.js").read_bytes():
        raise ValueError("stale updater UI")
    print("Verified", len(files), "managed files")


if __name__ == "__main__":
    verify(Path(sys.argv[1]).resolve(strict=True))
