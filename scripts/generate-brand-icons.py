#!/usr/bin/env python3
"""Regenerate MIM DevLab product icons from favicon.svg on macOS using sips."""

import pathlib
import shutil
import struct
import subprocess
import tempfile
import xml.etree.ElementTree as ET


ROOT = pathlib.Path(__file__).resolve().parent.parent
UI = ROOT / "server" / "ui"
SOURCE = UI / "favicon.svg"
SVG_NS = "http://www.w3.org/2000/svg"
ET.register_namespace("", SVG_NS)


def render(size: int, destination: pathlib.Path, maskable: bool, temporary: pathlib.Path) -> None:
    root = ET.fromstring(SOURCE.read_bytes())
    if root.get("viewBox") != "0 0 64 64":
        raise ValueError("Unexpected product-mark viewBox")
    background = root.find(f"{{{SVG_NS}}}rect[@id='background']")
    if background is None:
        raise ValueError("Missing product-mark background")
    root.set("width", str(size))
    root.set("height", str(size))
    if maskable:
        # The opaque background covers the whole mask; the mark stays centered.
        background.set("rx", "0")
    svg = temporary / f"mark-{size}-{'mask' if maskable else 'icon'}.svg"
    ET.ElementTree(root).write(svg, encoding="utf-8", xml_declaration=True)
    subprocess.run(
        ["sips", "-s", "format", "png", str(svg), "--out", str(destination)],
        check=True,
        stdout=subprocess.DEVNULL,
    )


def main() -> None:
    if shutil.which("sips") is None:
        raise SystemExit("Icon generation requires macOS sips")
    with tempfile.TemporaryDirectory(prefix="devlab-icons-") as directory:
        temporary = pathlib.Path(directory)
        for size in (192, 512):
            render(size, UI / f"pwa-icon-{size}.png", True, temporary)
        shutil.copyfile(UI / "pwa-icon-192.png", UI / "notification.png")
        shutil.copyfile(SOURCE, UI / "messagepit.svg")
        images = []
        for size in (16, 32, 64):
            png = temporary / f"favicon-{size}.png"
            render(size, png, False, temporary)
            images.append((size, png.read_bytes()))
        offset = 6 + 16 * len(images)
        entries = []
        for size, data in images:
            entries.append(struct.pack("<BBBBHHII", size, size, 0, 0, 1, 32, len(data), offset))
            offset += len(data)
        (UI / "favicon.ico").write_bytes(
            struct.pack("<HHH", 0, 1, len(images))
            + b"".join(entries)
            + b"".join(data for _, data in images)
        )


if __name__ == "__main__":
    main()
