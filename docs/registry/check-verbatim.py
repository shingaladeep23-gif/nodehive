#!/usr/bin/env python3
"""Verbatim-lock diff (landing-plan test `verbatim-lock-diff`; launch
checklist #3/#5, mechanized): every locked block embedded on a public surface
must match copy-registry.md after normalization — HTML tags stripped, markdown
bold stripped, entities unescaped, whitespace collapsed. Exit 1 on any drift
or missing required placement."""

import html
import pathlib
import re
import sys

HERE = pathlib.Path(__file__).resolve().parent
ROOT = HERE.parents[1]
REGISTRY = HERE / "copy-registry.md"

# block id -> surfaces (repo-relative) that MUST embed it
REQUIRED = {
    "trust-box": ["site/index.html", "site/pricing/index.html"],
    "interruption-semantics": ["site/pricing/index.html"],
    "durability-statement": ["docs/docs/durability.md"],
}


def norm(s: str) -> str:
    s = re.sub(r"<[^>]+>", " ", s)
    s = html.unescape(s)
    s = s.replace("**", "")
    return re.sub(r"\s+", " ", s).strip()


def registry_blocks() -> dict:
    text = REGISTRY.read_text(encoding="utf-8")
    return {
        m.group(1): norm(m.group(2))
        for m in re.finditer(r"^## (\S+)$.*?^```$\n(.*?)^```$", text, re.S | re.M)
    }


def embedded_blocks(path: pathlib.Path) -> dict:
    text = path.read_text(encoding="utf-8")
    return {
        m.group(1): norm(m.group(2))
        for m in re.finditer(r"<!-- source: (\S+)[^>]*-->(.*?)<!-- /source -->", text, re.S)
    }


def main() -> int:
    reg = registry_blocks()
    rc = 0
    seen_ids = set()
    for block, surfaces in REQUIRED.items():
        if block not in reg:
            print(f"registry missing block: {block}")
            rc = 1
            continue
        for surf in surfaces:
            found = embedded_blocks(ROOT / surf)
            if block not in found:
                print(f"{surf}: required locked block '{block}' not embedded")
                rc = 1
            elif found[block] != reg[block]:
                print(f"{surf}: locked block '{block}' DRIFTED from registry")
                rc = 1
    # any embedded block anywhere must exist in the registry and match it
    for path in list((ROOT / "site").rglob("*.html")) + list((ROOT / "docs" / "docs").rglob("*.md")):
        for block, text in embedded_blocks(path).items():
            seen_ids.add(block)
            if block not in reg:
                print(f"{path}: embeds unknown block '{block}' (not in registry)")
                rc = 1
            elif text != reg[block]:
                print(f"{path}: locked block '{block}' DRIFTED from registry")
                rc = 1
    if rc == 0:
        print(f"verbatim locks clean ({len(seen_ids)} block ids verified)")
    return rc


sys.exit(main())
