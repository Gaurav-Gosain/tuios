# tuios/ui

Foundations for terminal interfaces in Go: colour tokens and motion. No
dependencies outside the standard library. tuios/ui is a working name.

| Package | What it does |
| --- | --- |
| `token` | Seven seed colours to a full theme in OKLab, fitted for truecolor, 256, 16 or no colour |
| `motion` | Exact springs, tweens, presence with an exit, sequences, and one clock with no timers |

## token

```go
th, err := token.Derive(token.Seeds{
	Ground: token.Hex("#1a1b26"),
	Ink:    token.Hex("#c0caf5"),
	Accent: token.Hex("#7aa2f7"),
})
f := th.Fit(token.Color256)

fill := f.Fill(token.Surface, token.Selected|token.Hover)
ink := f.Ink(token.Surface, token.Selected|token.Hover)
danger := f.Family(token.Danger, token.Surface, 0)
```

- Only `Accent` is required. A missing ground is a dark neutral. A missing ink is
  the most readable near-neutral on the ground. Missing status colours come from
  the ANSI palette when you give it, else from built-in hues.
- Ink tiers hold 7:1, 4.5:1 and 3:1 on every ground in every state. Family text
  holds 4.5:1. The floors are measured on the colour the depth shows.
- At 256 colours, neighbours on the ramp and the rest, hover and selected fills
  of a ground stay apart. `Fitted.Distinct` reports what you can rely on.
- At 16 colours there are no fills. Hover is underline, selected and pressed are
  reverse video. Status uses bold and underline marks where the palette's
  hues collide. `NoColor` uses attributes only.
- `Fitted.Lerp` crossfades two truecolor themes for a theme change.

## motion

```go
var clock motion.Clock
toast := motion.Presence{Dur: motion.Fast, Ease: motion.OutCubic}
toast.ShowFor(now, 3*time.Second)

// In each draw:
clock.Begin(now)
if toast.Visible(now) {
	f := level.Mover(toast.Value(now)) // Pos for a slide, Alpha for a fade
	_ = f
}
clock.Want(toast.Next(now))
at, gen, ok := clock.End() // schedule one tick at at, tagged gen; nothing when !ok
```

- `Spring` is solved in closed form for under, critical and over damping. A
  step of any length is exact. Changing `Target` keeps the velocity.
- `Presence` stays visible until its exit ends, and turns around from where
  it is when you show or hide it half way.
- `Clock` collects the earliest deadline of one draw. No request lands sooner
  than one frame: 60 frames a second, 20 without focus. Nothing moves, nothing
  wakes.
- `Level` is off, basic or full. At basic a slide becomes a fade of the same
  length. At off every change shows at once.
