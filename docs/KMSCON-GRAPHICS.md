# Images on kmscon

tuios runs well on kmscon, the KMS/DRM console. kmscon draws neither kitty
graphics nor sixel images
([kmscon/kmscon#138](https://github.com/kmscon/kmscon/issues/138)). This
document says what tuios does instead.

## Result

tuios draws pane images as block glyphs when the host terminal has no
graphics protocol. Each image cell becomes one glyph with a foreground and a
background colour. This mode is on by default on hosts that support neither
sixel nor kitty graphics. A host with either protocol gets the real image.

Start kmscon with `--font-engine=unifont` so your terminal can draw octant
glyphs. With another font, set `image_symbols = "quadrant"` under `[appearance]`
in `config.toml`.

The default, `auto`, picks the glyphs from `TERM`:

| `TERM` | Glyphs | Why |
| --- | --- | --- |
| `kmscon` | Octants (2x4) | kmscon's built-in Unifont has them. |
| `linux` | Half blocks (1x2) | Console fonts hold 256 or 512 glyphs: the CP437 block set and nothing finer. |
| anything else | Quadrants (2x2) | In the Basic Multilingual Plane; every font with block elements has them. |

At 16 colours, tuios uses half blocks when image symbols are on.
`appearance.image_symbols` names a set outright, or `off`. See
[CONFIGURATION.md](CONFIGURATION.md#images-on-a-terminal-without-graphics).

## What tuios does

`shot/mosaic` turns a picture into cells. A cell is split into sub-cells:
2x4 for octants, 2x3 for sextants, 2x2 for quadrants and 1x2 for half blocks.
Each sub-cell is the average of the pixels under it, taken in linear light.
The sub-cells are then split into the two groups whose means in OKLab leave
the least error, by trying every split (128 for an octant). The glyph is the
shape of the foreground group. A transparent sub-cell keeps the pane's own
background. At 256 colours the sub-cells are dithered with a 4x4 Bayer matrix
and snapped to the xterm palette (entries 16 to 255), so a gradient between
two palette entries shows as a pattern of both.

The sixel passthrough has a fourth mode, `symbols`, beside `sixel`, `kitty` and
the placeholder box. The image model does not change: the emulator marks the
cells an image covers, and a pass over the composed frame finds the marks and
writes each marked cell as its glyph. So the picture moves with the pane,
scrolls into the scrollback, is cut by popups and other panes, and goes when
its cells are cleared or overwritten, like any text. The pass runs before the
modal scrim and the spotlight, so they shade the glyphs like text, and it gives
each glyph its pane's `dim_unfocused`. Nothing is written to the host after the
frame.

The glyphs are drawn a part at a time. The part a pane shows when the image
arrives is drawn on the pane's PTY reader. Any other cell is drawn by the frame
pass when it first comes into view. The dither is ordered, so the parts meet
without a seam. The glyphs are kept with the image and count toward the pane's
16 MiB image budget.

Drawing has a budget per pane: a quarter of wall time, with a 100 ms burst. A
pane that sends pictures faster than that, such as a video played as sixel,
gets the image box for the pictures past the budget. When the budget is back,
the frame pass draws the part on screen. The frame pass runs on the UI for all
panes, so its draws also spend one budget that every pane shares.

A frame with no colour (`NO_COLOR`, or output that is not a terminal) shows the
box, and its panes are not told sixel.

In this mode a pane is told it can draw sixel (DA1 attribute 4). Programs that
choose between sixel and their own text output, such as chafa, timg, lsix and
yazi, then send sixel. A client that attaches later with real graphics shows
the same image as a picture. In daemon mode the client tells the daemon in its
hello (`symbol_images`) and in later graphics updates after a late DA1 probe
or a change to `appearance.image_symbols` in Settings. An older daemon ignores the field and keeps telling the panes
no sixel.

`appearance.image_symbols` takes `auto`, `octant`, `sextant`, `quadrant`,
`half` or `off`. `auto` reads the host's `TERM` (the local one, or the one an
SSH client sent). `off` is the old behaviour: a box, and no sixel in DA1. A
change in the settings page applies on the next frame, except to images that
arrived while it was `off`: those were never decoded and keep the box.

`tuios screenshot` and the e2e frames draw sextants and octants themselves
(`shot`), as kitty and Ghostty do, since the embedded font has none.

### Kitty graphics

In symbol mode, tuios can draw direct PNG, RGB and RGBA data.
It handles transmission (`a=t`), transmission with placement (`a=T`),
placement (`a=p`) and deletion (`a=d`).
It does not advertise Kitty graphics on a host with only symbol support.
The symbol decoder skips virtual placements, files and shared memory.

### The 16-colour floor

At 16 colours, tuios draws pictures as half blocks.
If you set `appearance.image_symbols` to `"off"`, tuios shows a placeholder box instead.
For each half block, tuios uses a 4x4 Bayer matrix to select a colour from the Linux console's default VGA palette.
It sends the ANSI index so the terminal can use its own palette. Only the eight dark
colours are used as a background: the Linux console gives bright backgrounds to
blink. A cell whose two colours are both bright gives the one that loses least
to its nearest dark colour.

Below a measured fidelity the box is shown instead. Fidelity
(`mosaic.Fidelity`) is the correlation between the picture's lightness and the
cells' lightness, each averaged over 2x2-cell blocks so a dither pattern counts
as the shade it makes. It is measured on the whole picture, or on a window of
about 5,000 cells in the middle of a larger one.
The threshold is `mosaic.MinFidelity = 0.5`. Dithered half blocks scored 0.62
and above on every picture measured, so the box is a safety net.

## Trying it on a real kmscon

The e2e tests stand in for kmscon with a host that answers no graphics and
sets `TERM=kmscon` and `COLORTERM=truecolor`. A real run needs a free VT and
DRM master, so it is a manual step. On a machine where VT 6 is free:

```sh
sudo kmscon --vt=6 --switchvt --font-engine=unifont
# log in, then
tuios
chafa -s 60x20 picture.png    # in a pane
```

`sudo systemctl start kmsconvt@tty6.service` does the same through systemd,
with the options in `/etc/kmscon/kmscon.conf` (`font-engine=unifont`).
