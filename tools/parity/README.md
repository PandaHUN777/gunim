# Look check

This folder checks how close gunim's stock widgets come to an HTML mockup of the same screen. Each step of #543
is measured with it, the same way each time.

- `mockup/` holds the mockup: kakel's Sharing page as HTML (`index.html`, with its icons in `icons.js`). It loads
  Inter from `text/fonts/` and DejaVu Sans Mono from `mockup/fonts/` (Bitstream Vera licence, in
  `LICENSE-DejaVu.txt`).
- `main.go` and `screen.go` build the same page from gunim's stock widgets, styled through theme tokens, and save
  a shot of it from a real window.
- `compare/` renders the mockup with headless Chrome and sets each render beside gunim's.

## Run it

From the repo's root:

```sh
go run ./tools/parity            # gunim-1x.png and gunim-2x.png
go run ./tools/parity/compare    # html-*, side-* and diff-* for both zooms
```

The files go to `gunim-parity` in the system's temp folder (`$TMPDIR`, or `/tmp`), outside the repo. Both
commands take `-out <folder>` to write somewhere else. `parity` also takes `-zoom 1` or `-zoom 2` to draw one zoom
only.

`parity` opens a real window, because an offscreen window's `Pixels()` skips the window's text settings (#549). On
a Linux box with no desktop, give it a private X server:

```sh
Xvfb :88 -screen 0 3000x2200x24 &
DISPLAY=:88 go run ./tools/parity
```

`compare` needs Chrome or Chromium. It finds `google-chrome`, `chromium` and the usual install paths, or takes
`-chrome <path>`. It writes, for each zoom N:

- `html-Nx.png`: the mockup as Chrome draws it, 1280 by 940 CSS px.
- `side-Nx.png`: the HTML on the left, gunim on the right.
- `diff-Nx.png`: both in one image, the HTML in red and gunim in cyan. Where they agree it is grey, and a part
  that moved shows as a red and a cyan edge.

It also prints the mean grey difference of the two renders, from 0 (the same) to 255.

## Rules for the port

The port is the screen an app author would build today. It uses stock widgets only, styled through theme tokens.
`TestScreenIsStock` walks the tree and fails on any node from outside package `widget`. Where the mockup has a part
no stock widget draws, the port leaves the part out, and a comment names the issue that adds it. Parts out now:

- the tooltip over "New link" (#558),
- the round avatars with initials,
- the status dots before "On through" and "You changed 2 things",
- the coloured words in the sidebar's badges ("1 in", "Anna in", "Off"): a `NavItem` shows a number only.

Each `NavList` in the sidebar lights a row, so four rows show as chosen; `NavList` has no groups yet (#556).

As widgets gain options (#554 to #560), the port takes them up and keeps every part it has. It sets `widget.Font`
to Inter itself until Inter is the default (#545).

## Score it blind

Give a judge agent, with no other context, the two 1x renders (`html-1x.png` and `gunim-1x.png`) and, for
detail, the two 2x renders. Copy them to neutral names first, such as `P-1x.png` and `Q-1x.png`, in a random
order, so the judge can't tell which is which. Then send:

> These are renders of one app screen by two UI toolkits, at 1x and at 2x. Judge each as a user would see it on
> a desktop. Score each out of 10 on: text (sharpness, weight, spacing), typography (sizes, weights and line
> heights as a system), alignment (edges, baselines, spacing), colour (contrast, palette, states), widget polish
> (controls look finished and consistent), and overall. Give one line of reasons per score, then the scores as a
> table.

Baseline, 2026-12-07, two judges each:

| Screen | Judge A | Judge B |
|---|---|---|
| HTML mockup in Chrome | 7.5 | 7.5 |
| gunim, stock widgets | 5.5 | 6 |

The goal of #543 is a stock-widget score at least as high as the HTML's.
