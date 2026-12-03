# Repo artwork

The three committed images in `assets/` are the project's face:

| file | size | used for |
| --- | --- | --- |
| `assets/social-preview.png` | 1280×640 | GitHub **Settings → Social preview** (also the OG card anywhere the repo is shared) |
| `assets/hero.png` | 1440×420 | banner at the top of `README.md` |
| `assets/icon.png` | 1024×1024 | GitHub avatar, favicon, anywhere a square mark is needed |

Only the **background illustration** is AI-generated. Every word — wordmark, tagline, feature strip,
the terminal window — is HTML/CSS rendered by headless Chromium, so the text is pixel-crisp and the
terminal shows *real* `bnb search` output rather than a model's idea of it.

## The layers

```
assets/art/{social,hero,icon}.png      AI background, the only generated pixels
assets/build/{social,hero,icon}.html   the layout: wash, type, terminal window
assets/build/render.mjs                inlines fonts + art, screenshots, downscales
assets/build/fonts/                    Inter + JetBrains Mono (fetched, gitignored)
```

`art/candidates/` is scratch space for extra seeds and is not committed.

## Regenerating

```sh
# 1. one-time: fonts (Inter 400-800, JetBrains Mono 400/500/700)
node assets/build/fetch-fonts.mjs

# 2. render all three (needs chromium + ffmpeg on PATH)
node assets/build/render.mjs
node assets/build/render.mjs social     # or just one: social | hero | icon
```

`DSF=2` (the default) renders at double size and lets `ffmpeg` downscale with lanczos,
which keeps small type sharp on retina screens. `CHROME=/path/to/chromium` overrides the
browser. Anything with `ffmpeg` and Chromium works; no npm dependencies.

## The terminal panel is real output

The `pre` block in `social.html` is the first three rows of an actual run, pasted verbatim
(185 columns, URLs dimmed with a span but not altered — strip the tags and the text matches
byte for byte):

```sh
bnb search "Lisbon, Portugal" --checkin 2026-06-01 --checkout 2026-06-05 --max-price 120 --limit 3
```

The window is 1184 px wide and the table is set at 10.2px JetBrains Mono, the largest size at
which the longest row still fits on one line, so nothing wraps and nothing is cropped
horizontally. The summary and footnote lines that follow the table fall below the window's
viewport, the way they would in a real terminal. **Re-capture the rows and keep the block in
sync** if the text output changes; a stale panel is a false claim about what the tool prints.

## Style

**Flat vector map, daylight** — warm sand paper, terracotta and coral blocks, thin pale streets,
a muted teal shoreline, one big coral pin and a dotted route. The left third is left deliberately
empty because the wordmark, tagline and terminal sit there; the map owns the right side.

It is the inverse of the `snow` banner on purpose: snow is midnight-blue and photographic-feeling,
bnb is warm paper. Both use the same type scale and the same terminal-window motif so the two
repos read as a family without looking like the same template.

The icon is a single pin over an isometric map corner, so it still reads at 32 px. GitHub crops
avatars to a circle; the vignette keeps the mark legible at that crop.

## How the artwork was made

Local, open weights, no hosted API — **Qwen-Image 2.1 turbo** (Q8_0 GGUF, 8 steps, cfg 1.0) on the
RTX 3090 in `pc-dani-debian`, driven through the `open-higgsfield` skill's `comfy.sh still`
(`~/.pi/agent/skills/open-higgsfield/scripts/still.py`, via the `comfy-tunnel` on `:8290`).

Each target was rendered **natively at its own aspect ratio** — no crops and no upscales, the gap
the `snow` artwork still has:

| target | art size | seed |
| --- | --- | --- |
| `art/social.png` | 1280×640 | 41 |
| `art/hero.png` | 1440×420 | 41 |
| `art/icon.png` | 1024×1024 | 41 |

Social prompt (seed 41):

> Flat vector illustrated city map, minimal geometric top-down view: warm sand paper background,
> soft terracotta and dusty coral city blocks, thin pale streets crossing diagonally, two rounded map
> pins in warm coral and deep plum, a small dotted walking route, a band of muted teal water along the
> right edge, flat colour fills with no texture, generous calm empty negative space in the left third,
> poster-like composition, crisp edges, no text, no lettering, no numbers, no watermark, no people.

Hero prompt adds *extreme wide panoramic band*, moves the city to *the right two thirds* and asks for
*empty space in the left half*. Icon prompt swaps the map for *one large rounded map pin … centred …
generous even margins*.

The "no text" instruction matters: image models still misspell wordmarks, which is the other reason
all type is drawn in HTML. Nothing in the art carries a logo, so the mark is the drawn "bnb" wordmark.

**Want a different background?** Drop a new PNG at `assets/art/<target>.png` (same name) and run
`node assets/build/render.mjs`. The `.wash` gradient in each HTML file is what keeps the type column
readable; on art with a busy left side, raise its opacities. To compare styles without touching the
committed images, `--art` and `--out` override the background and destination:

```sh
node assets/build/render.mjs social --art=try.png --out=/tmp/try-card.png
```

## Uploading the social preview

GitHub has no API for this. Open **Settings → Social preview → Edit → Upload** and pick
`assets/social-preview.png`. Until then only the README banner and the icon are visible.
