package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// christmasCutoff is the exclusive end of the temporary Christmas edition:
// active through 2027-01-03 23:59:59 local time, then automatically reverts to
// the original appearance on 2027-01-04 00:00:00.
var christmasCutoff = time.Date(2027, time.January, 4, 0, 0, 0, 0, time.Local)

var (
	christmasGold  = ui.Hex("#e8c57a")
	christmasBerry = ui.Hex("#c9384a")
	christmasPine  = ui.Hex("#0d1c17")
	christmasSnow  = ui.Hex("#f7f4ec")
	christmasNow   = time.Now
)

// christmasEnabled reports whether the Christmas limited theme should render.
// When the user hasn't toggled it manually (nil), it defaults to ON until
// christmasCutoff and automatically restores the original theme afterwards.
func (s *settings) christmasEnabled(now time.Time) bool {
	if s.ChristmasTheme != nil {
		return *s.ChristmasTheme
	}
	return now.Before(christmasCutoff)
}

func (a *app) christmasOn() bool {
	return a.settings.christmasEnabled(christmasNow())
}

func christmasPaletteFor(t *ui.Theme) palette {
	if t.Dark {
		return palette{
			dark:      true,
			bg:        ui.Hex("#07110e"),
			sidebar:   ui.Hex("#0b1713"),
			surface:   ui.Hex("#11201b"),
			surfaceHi: ui.Hex("#1a2f27"),
			rim:       christmasGold.Alpha(0.20),
			text:      christmasSnow,
			muted:     ui.RGBA(232, 224, 206, 0.64),
			faint:     ui.RGBA(224, 216, 198, 0.36),
			hairline:  christmasGold.Alpha(0.14),
			hover:     ui.RGBA(232, 197, 122, 0.09),
			press:     ui.RGBA(232, 197, 122, 0.16),
			accent:    christmasBerry,
			onAccent:  christmasSnow,
			cardShade: ui.RGBA(0, 0, 0, 0.64),
		}
	}
	return palette{
		bg:        ui.Hex("#f7f4ed"),
		sidebar:   ui.Hex("#efe9dd"),
		surface:   ui.Hex("#fffdf8"),
		surfaceHi: ui.Hex("#e7dfd0"),
		rim:       ui.RGBA(168, 128, 52, 0.22),
		text:      ui.Hex("#18211d"),
		muted:     ui.RGBA(34, 48, 41, 0.62),
		faint:     ui.RGBA(34, 48, 41, 0.38),
		hairline:  ui.RGBA(168, 128, 52, 0.16),
		hover:     ui.RGBA(168, 128, 52, 0.08),
		press:     ui.RGBA(168, 128, 52, 0.14),
		accent:    ui.Hex("#b83042"),
		onAccent:  ui.Hex("#fffdf8"),
		cardShade: ui.RGBA(24, 33, 29, 0.14),
	}
}

var christmasPosterPalettes = []posterPalette{
	// Midnight Pine & Champagne Gold
	{ui.Hex("#14382c"), ui.Hex("#071510"), ui.Hex("#e8c57a"), ui.RGB(218, 180, 102)},
	// Velvet Berry & Warm Gold
	{ui.Hex("#641b2a"), ui.Hex("#1c070c"), ui.Hex("#f0be74"), ui.RGB(201, 56, 74)},
	// Winter Sapphire & Ice Silver
	{ui.Hex("#1b3556"), ui.Hex("#08121f"), ui.Hex("#cfe4ff"), ui.RGB(130, 178, 232)},
	// Deep Burgundy & Amber Candle
	{ui.Hex("#581f24"), ui.Hex("#1a090b"), ui.Hex("#f2a65a"), ui.RGB(192, 82, 72)},
	// Frosted Spruce & Pearl
	{ui.Hex("#1e443e"), ui.Hex("#091916"), ui.Hex("#d8efe6"), ui.RGB(98, 176, 152)},
	// Fireside Cocoa & Gold Leaf
	{ui.Hex("#4d2c1e"), ui.Hex("#180c07"), ui.Hex("#e8c57a"), ui.RGB(214, 152, 88)},
}

// drawChristmasSnow draws a subtle, low-cost GPU snowfall layer.
// Zero allocations per frame and throttled gently so car head units stay smooth.
func drawChristmasSnow(p *ui.Painter, r ui.Rect, strength float32) {
	if r.W <= 0 || r.H <= 0 || strength <= 0.01 {
		return
	}
	t := float64(p.Now().UnixNano()) / 1e9
	const flakes = 26
	for i := range flakes {
		fi := float64(i)
		seed := lineRandom(fi*7.31, 1.17)
		depth := 0.45 + 0.55*lineRandom(fi*3.9, 2.41)
		speed := float64(12+22*depth) / float64(max(r.H, 320))
		yFrac := math.Mod(float64(seed)+t*speed, 1.0)
		baseX := float64(lineRandom(fi*11.7, 3.89)) * float64(r.W)
		sway := math.Sin(t*(0.55+0.45*float64(depth))+fi*1.9) * (10 + 18*float64(depth))
		x := float32(math.Mod(baseX+sway+float64(r.W), float64(r.W))) + r.X
		y := r.Y + float32(yFrac)*r.H
		rad := float32(1.4 + 2.6*depth)
		alpha := float32(0.16+0.26*depth) * strength
		// Fade near top and bottom edges so flakes enter and exit softly.
		if yFrac < 0.08 {
			alpha *= float32(yFrac / 0.08)
		} else if yFrac > 0.90 {
			alpha *= float32((1.0 - yFrac) / 0.10)
		}
		if alpha <= 0.008 {
			continue
		}
		p.FillRadialGradient(circle(x, y, rad*1.8), ui.RadialGradient{Stops: []ui.GradientStop{
			{Color: christmasSnow.Alpha(alpha), At: 0.0},
			{Color: christmasSnow.Alpha(alpha * 0.35), At: 0.55},
			{Color: christmasSnow.Alpha(0), At: 1.0},
		}}, rad*1.8)
		// Every 5th flake gets a warm champagne-gold twinkle.
		if i%5 == 0 {
			p.Fill(circle(x, y, rad*0.55), christmasGold.Alpha(alpha*0.75), rad*0.55)
		}
	}
	p.After(40 * time.Millisecond)
}

// christmasBadge is a minimal gold festive badge shown in the sidebar header.
func (a *app) christmasBadge(c *ui.Context) {
	if !a.christmasOn() {
		return
	}
	fg := christmasGold
	bg := christmasGold.Alpha(0.14)
	if !a.pal.dark {
		fg = ui.Hex("#9c6d1d")
		bg = ui.RGBA(232, 197, 122, 0.24)
	}
	ui.Row(c.Key("xmas-badge")).Padding(2, 8).Radius(999).Gap(4).AlignItems(ui.Center).
		Background(bg).Border(0.5, fg.Alpha(0.38)).PassThrough().Children(func() {
		ui.Text(c, "✦").FontSize(9).TextColor(fg)
		ui.Text(c, T("Merry Christmas")).FontSize(10).FontWeight(700).TextColor(fg)
	})
}
