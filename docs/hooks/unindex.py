"""MkDocs hook (T17, R-39): the host runbook (D9) is reachable by direct URL
only — never in the nav, never in the sitemap, noindex to crawlers. The build
fails loudly rather than silently publishing an indexed D9."""

import pathlib
import re


def on_nav(nav, config, files):
    def walk(items):
        for it in items:
            if getattr(it, "children", None):
                walk(it.children)
            url = getattr(getattr(it, "file", None), "url", "")
            if url.startswith("host/"):
                raise SystemExit("D9 host runbook must not appear in nav (R-39)")

    walk(nav.items)
    return nav


def on_post_build(config):
    site = pathlib.Path(config["site_dir"])

    sitemap = site / "sitemap.xml"
    if sitemap.exists():
        text = sitemap.read_text(encoding="utf-8")
        text = re.sub(r"<url>(?:(?!</url>).)*?host/runbook(?:(?!</url>).)*?</url>\s*", "", text, flags=re.S)
        if "host/runbook" in text:
            raise SystemExit("failed to strip D9 from sitemap.xml")
        sitemap.write_text(text, encoding="utf-8")

    page = site / "host" / "runbook" / "index.html"
    if not page.exists():
        raise SystemExit("D9 host runbook missing from build output")
    html = page.read_text(encoding="utf-8")
    if 'name="robots"' not in html:
        html = html.replace("<head>", '<head><meta name="robots" content="noindex">', 1)
        page.write_text(html, encoding="utf-8")
