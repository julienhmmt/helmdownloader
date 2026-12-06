---
name: screenshots
description: Capture or refresh HelmDownloader README screenshots from the real TUI using tmux captures, ANSI-to-HTML rendering, and headless Chrome. Invoke when updating images under img/.
triggers:
  - user
  - model
---

# Screenshots

Use this when refreshing README/release images under `img/`.

## Output contract

- PNG size: **2150×1458**.
- Names: `img/helmdownload-<version>-<screen>.png`.
- Workflow set: `1-search-chart`, `2-list-charts`, `3-version-picker`,
  `4-image-selector`, `5-downloading-images`, `6-bundle-created`.
- Theme set: `theme-light`, `theme-dark`, `theme-high-contrast`,
  `theme-ocean`, `theme-matrix`. Do **not** make an `auto` image; the v0.3.0
  set did not have one because auto follows the host terminal.
- A `version` image can document `helmdownloader version` plus `verify`.
- Remove superseded screenshot versions only when the user asks.

## Capture the real TUI

Build with the release version embedded:

```bash
make build VERSION=0.6.1
./helmdownloader version   # must print helmdownloader 0.6.1
```

Run the TUI in a detached tmux session. Explicit socket and size avoid depending
on a visible Terminal window:

```bash
tmux -S /tmp/hdshot.sock new-session -d -s hdshot -x 113 -y 35
tmux -S /tmp/hdshot.sock send-keys \
  'cd /path/to/helmdownloader && ./helmdownloader -theme dark' Enter
```

Drive it with `tmux send-keys`; capture the screen with:

```bash
tmux -S /tmp/hdshot.sock capture-pane -e -p > /tmp/capture.ansi
```

A good small workflow is `podinfo`: four images, about 57 MiB total. Capture the
search screen after typing `podinfo` but before Enter. For the download screen,
press Enter on Review, wait about **1.8 s**, and capture the raw ANSI immediately;
render it later. At 0.7 s it often still says “waiting for first bytes”, and a few
seconds later the small bundle is already done.

For themes, start with `./helmdownloader -theme ocean`, press `Ctrl+T`, then
press `2` through `6` and capture each live preview. Like the v0.3.0 images, the
menu still marks ocean as `(was)`.

For the version image, use a clean shell inside tmux:

```bash
bash --noprofile --norc
export PS1='$ '
clear
./helmdownloader version
./helmdownloader verify archives/podinfo-6.17.0-bundle.tar.gz
```

Clean up bundles created only for screenshots (usually
`archives/podinfo-*-bundle.tar.gz`) and kill the temporary tmux session.

## Render the capture

Direct `screencapture` can fail with `could not create image from display/window`
when macOS Screen Recording permission is missing. The reliable workaround used
for v0.6.1 was:

1. Render `capture-pane -e -p` ANSI to a static HTML page that mimics the macOS
   terminal chrome: black desktop, rounded window, traffic lights, titlebar,
   dark terminal content.
2. Screenshot that HTML with headless Chrome/Chromium:

```bash
'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome for Testing' \
  --headless=new --disable-gpu --no-first-run \
  --user-data-dir=/tmp/chrome-shot-profile \
  --window-size=2150,1458 \
  --screenshot=/path/to/output.png \
  file:///tmp/capture.html
```

Renderer requirements that matter:

- Parse SGR reset/bold/dim/italic/underline/reverse and `38/48;5;n` or
  `38/48;2;r;g;b` colors.
- Render **one inline-block per terminal cell** with `width: 1ch`. Do not render
  whole text runs as one span: box/progress glyphs (`━`, `▌`, `░`) fall back to
  other fonts and break alignment.
- Use Menlo/SF Mono around `27.5px`, `line-height: 32px` for the 2150×1458
  mockup. The v0.6.1 captures were 113 columns × 35 rows.
- tmux captures nested lipgloss resets literally: `\x1b[0m` and `\x1b[49m` can
  drop the frame surface in the middle of a bordered row. On rows containing
  `│` and the theme surface background, reapply the surface after resets and
  remove interior `49m` resets, otherwise panels become striped or half-black.
- tmux quantizes the TUI true colors. Map the observed indexes back to the exact
  theme palette instead of using the raw xterm palette.

## Observed tmux color maps

Format: `index: exact hex (role)`.

| Theme | Mapping |
| ----- | ------- |
| dark | `238:#39414F border`, `234:#1A1E26 surface`, `179:#E0B84A accent`, `195:#E8EBF1 primary`, `145:#A2ABC0 secondary`, `102:#79839B muted`, `59:#525C72 faint`, `23:#2A3344 hover`, `79:#4FC9A6 success`, `173:#E8786B warning/error` |
| light | `109:#9AA3B5 border`, `255:#F4F1EA surface`, `58:#6B5314 accent`, `234:#141820 primary`, `238:#3A4558 secondary`, `60:#5A6478 muted`, `103:#8A93A6 faint`, `187:#E4D9BE hover` |
| high-contrast | `231:#FFFFFF border/primary`, `16:#000000 surface`, `220:#FFD400 accent`, `254:#E0E0E0 secondary`, `145:#B0B0B0 muted`, `244:#808080 faint`, `235:#2A2A2A hover` |
| ocean | `23:#2A4A5C border/hover`, `234:#0D1B24 surface`, `81:#3DDCFF accent`, `195:#E8F4FA primary`, `110:#8FB8C9 secondary`, `67:#6A91A3 muted`, `240:#3F5F70 faint` |
| matrix | `35:#1FA84A border/muted`, `232:#050A05 surface`, `82:#39FF14 accent`, `47:#00FF66 primary`, `41:#00CC52 secondary`, `22:#0F6B2E faint`, `234:#0A2A12 hover` |

Terminal backgrounds: light `#E6E2D8`, dark `#12151C`, high-contrast `#000000`,
ocean `#081118`, matrix `#000000`.

## README updates

Replace image references with the new versioned names. Verify every Markdown
image exists before committing:

```bash
python3 - <<'PY'
import re
from pathlib import Path
s = Path('README.md').read_text()
missing = [ref for ref in re.findall(r'!\[[^]]*\]\(([^)]+)\)', s)
           if ref.startswith('img/') and not Path(ref).exists()]
print('missing image refs:', missing if missing else 'none')
PY
```
