"""Downloads the voices for the text-to-speech service.

    python tools/install_tts.py <folder>

Safe to repeat: files that are already complete are kept.
"""
import hashlib
import json
import sys
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

# Pinned, so an update of the repository can't change what we run.
BASE = "https://huggingface.co/rhasspy/piper-voices/resolve/6992629d6fdfcf57cbf19cae34e747a532a390f6/"
# Keep in sync with backend/internal/tts/voices.go
VOICES = """
ru_RU-irina-medium ru_RU-natasha-medium ru_RU-denis-medium ru_RU-dmitri-medium ru_RU-ruslan-medium
uk_UA-lada-medium uk_UA-tetiana-high uk_UA-mykyta-high uk_UA-oleksa-high
en_US-kristin-medium en_US-john-medium
""".split()


def md5(path: Path) -> str:
    with path.open("rb") as f:
        return hashlib.file_digest(f, "md5").hexdigest()


def fetch(job):
    url, target, want = job
    if target.exists() and md5(target) == want:
        return f"  есть     {target.name}"
    part = target.with_name(target.name + ".part")
    with urllib.request.urlopen(url, timeout=60) as r, part.open("wb") as f:
        while chunk := r.read(1 << 20):
            f.write(chunk)
    if md5(part) != want:
        part.unlink()
        raise SystemExit(f"Файл {target.name} скачался с ошибкой, запустите ещё раз")
    part.rename(target)
    return f"  скачан   {target.name}"


def main():
    folder = Path(sys.argv[1])
    folder.mkdir(parents=True, exist_ok=True)
    with urllib.request.urlopen(BASE + "voices.json", timeout=60) as r:
        index = json.load(r)
    jobs = [
        (BASE + name, folder / Path(name).name, info["md5_digest"])
        for v in VOICES
        for name, info in index[v]["files"].items()
        if name.endswith((".onnx", ".onnx.json"))
    ]
    with ThreadPoolExecutor(6) as pool:
        for line in pool.map(fetch, jobs):
            print(line, flush=True)


main()
