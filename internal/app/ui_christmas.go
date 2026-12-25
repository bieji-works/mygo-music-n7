package app

import (
	"context"
	"math"
	"runtime"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/n7car"
)

// christmasCutoff is the exclusive end of the temporary Christmas edition:
// active through 2027-01-03 23:59:59 local time, then automatically reverts to
// the original appearance on 2027-01-04 00:00:00.
var christmasCutoff = time.Date(2027, time.January, 4, 0, 0, 0, 0, time.Local)

var (
	christmasGold    = ui.Hex("#e8c57a")
	christmasBerry   = ui.Hex("#c9384a")
	christmasPine    = ui.Hex("#0d1c17")
	christmasSnow    = ui.Hex("#f7f4ec")
	christmasEmerald = ui.Hex("#2e8565")
	christmasNow     = time.Now
)

const (
	xmasSplashDuration    = 3000 * time.Millisecond
	xmasSplashFade        = 600 * time.Millisecond
	xmasFlybyDuration     = 6500 * time.Millisecond
	xmasFlybyInterval     = 28 * time.Second
	galaxyTreeSplashURL   = "https://zwxll.github.io/galaxy-christmas-tree/"
	galaxyTreeSplashTimer = 8500 * time.Millisecond
)

type christmasState struct {
	splashStart      time.Time
	splashDismissed  bool
	webSplashStarted bool
	flybyStart       time.Time
	flybyTrack       string
}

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
	const flakes = 28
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
		alpha := float32(0.18+0.26*depth) * strength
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
		if i%5 == 0 {
			p.Fill(circle(x, y, rad*0.55), christmasGold.Alpha(alpha*0.80), rad*0.55)
		}
	}
	p.After(40 * time.Millisecond)
}

// drawSantaHat paints a crisp mini Santa hat centered around (cx, cy).
func drawSantaHat(p *ui.Painter, cx, cy, s float32, alpha float32) {
	hat := (&ui.Path{}).
		MoveTo(cx-s*0.52, cy+s*0.18).
		QuadTo(cx-s*0.15, cy-s*0.62, cx+s*0.42, cy-s*0.36).
		QuadTo(cx+s*0.58, cy-s*0.24, cx+s*0.52, cy+s*0.02).
		LineTo(cx+s*0.32, cy+s*0.18).
		Close()
	p.FillPath(hat, christmasBerry.Alpha(alpha))
	// White fur brim.
	p.Fill(ui.Rect{X: cx - s*0.58, Y: cy + s*0.08, W: s * 0.96, H: s * 0.24}, christmasSnow.Alpha(alpha), s*0.12)
	// Fluffy pom-pom.
	pr := s * 0.15
	p.Fill(circle(cx+s*0.56, cy+s*0.04, pr), christmasSnow.Alpha(alpha), pr)
}

func strokeLine(p *ui.Painter, x1, y1, x2, y2, width float32, color ui.Color) {
	p.StrokePath((&ui.Path{}).MoveTo(x1, y1).LineTo(x2, y2), width, color)
}

// drawSantaSleigh renders Santa riding his sleigh pulled by a leaping reindeer
// with a glowing red nose and champagne-gold stardust trail. Origin (cx, cy) is
// roughly the center between sleigh and reindeer, flying left-to-right.
func drawSantaSleigh(p *ui.Painter, cx, cy, s, alpha float32, now time.Time) {
	if alpha <= 0.01 {
		return
	}
	t := float64(now.UnixNano()) / 1e9
	pt := func(dx, dy float32) (float32, float32) { return cx + dx*s, cy + dy*s }

	// Sparkling golden stardust trail streaming behind the sleigh.
	for i := range 16 {
		fi := float32(i)
		tx := cx - (22+fi*9.5)*s
		ty := cy + (6+float32(math.Sin(t*4.5+float64(fi)*0.7))*6.5-fi*0.35)*s
		fade := (1 - fi/16) * alpha
		rad := (2.6 - fi*0.12) * s
		if rad < 0.8 {
			rad = 0.8
		}
		p.FillRadialGradient(circle(tx, ty, rad*2.2), ui.RadialGradient{Stops: []ui.GradientStop{
			{Color: christmasGold.Alpha(0.55 * fade), At: 0.0},
			{Color: christmasGold.Alpha(0), At: 1.0},
		}}, rad*2.2)
		if i%2 == 0 {
			p.Fill(circle(tx, ty, rad*0.55), christmasSnow.Alpha(0.85*fade), rad*0.55)
		}
	}

	// Golden reins between sleigh and reindeer.
	x1, y1 := pt(10, 0)
	x2, y2 := pt(44, -6)
	reins := (&ui.Path{}).MoveTo(x1, y1).QuadTo(cx+26*s, cy+8*s, x2, y2)
	p.StrokePath(reins, max(1, 1.4*s), christmasGold.Alpha(0.75*alpha))

	// Sleigh golden runner curving up at the front.
	rx0, ry0 := pt(-38, 16)
	rx1, ry1 := pt(12, 16)
	rx2, ry2 := pt(21, 7)
	runner := (&ui.Path{}).MoveTo(rx0, ry0).LineTo(rx1, ry1).QuadTo(cx+20*s, cy+16*s, rx2, ry2)
	p.StrokePath(runner, max(1.5, 2.5*s), christmasGold.Alpha(0.95*alpha))
	// Runner struts.
	strokeLine(p, cx-26*s, cy+10*s, cx-26*s, cy+16*s, max(1, 2*s), christmasGold.Alpha(0.9*alpha))
	strokeLine(p, cx-2*s, cy+10*s, cx-2*s, cy+16*s, max(1, 2*s), christmasGold.Alpha(0.9*alpha))

	// Wrapped gift sack in the rear of the sleigh.
	p.Fill(ui.Rect{X: cx - 34*s, Y: cy - 8*s, W: 11*s, H: 14*s}, christmasGold.Alpha(0.92*alpha), 3*s)
	p.Fill(ui.Rect{X: cx - 28*s, Y: cy - 11*s, W: 8*s, H: 10*s}, christmasEmerald.Alpha(0.95*alpha), 2*s)

	// Velvet-berry sleigh body with curved back and front lip.
	sleigh := (&ui.Path{}).
		MoveTo(cx-36*s, cy+2*s).
		LineTo(cx-30*s, cy+11*s).
		LineTo(cx+10*s, cy+11*s).
		QuadTo(cx+16*s, cy+6*s, cx+14*s, cy-1*s).
		LineTo(cx+2*s, cy+2*s).
		LineTo(cx-22*s, cy+2*s).
		Close()
	p.FillPath(sleigh, christmasBerry.Alpha(alpha))
	p.StrokePath(sleigh, max(0.8, 1.1*s), christmasGold.Alpha(0.75*alpha))

	// Santa Claus torso, white beard, face, and hat.
	p.Fill(circle(cx-10*s, cy-3*s, 8.5*s), christmasBerry.Alpha(alpha), 8.5*s)
	// White fur coat trim.
	p.Fill(ui.Rect{X: cx - 18*s, Y: cy + 1*s, W: 16*s, H: 3.2*s}, christmasSnow.Alpha(0.95*alpha), 1.6*s)
	// Face & flowing beard.
	p.Fill(circle(cx-8*s, cy-13*s, 5.2*s), ui.Hex("#f5cba7").Alpha(alpha), 5.2*s)
	p.Fill(circle(cx-6*s, cy-9.5*s, 4.6*s), christmasSnow.Alpha(alpha), 4.6*s)
	// Mini Santa hat perched on head.
	drawSantaHat(p, cx-8.5*s, cy-17*s, 11*s, alpha)

	// Reindeer leaping ahead with subtle leg stride animation.
	stride := float32(math.Sin(t*7.0)) * 5.0 * s
	deerColor := ui.Hex("#8f5e3c").Alpha(alpha)
	// Body.
	p.Fill(ui.Rect{X: cx + 36*s, Y: cy - 3*s, W: 22*s, H: 10.5*s}, deerColor, 5.2*s)
	// Front and rear leaping legs.
	strokeLine(p, cx+53*s, cy+5*s, cx+62*s+stride, cy+13*s, max(1.4, 2.4*s), deerColor)
	strokeLine(p, cx+51*s, cy+6*s, cx+56*s-stride*0.7, cy+15*s, max(1.4, 2.2*s), deerColor)
	strokeLine(p, cx+40*s, cy+5*s, cx+32*s-stride, cy+14*s, max(1.4, 2.4*s), deerColor)
	strokeLine(p, cx+42*s, cy+6*s, cx+36*s+stride*0.7, cy+16*s, max(1.4, 2.2*s), deerColor)
	// Tiny tail.
	p.Fill(circle(cx+35*s, cy-1*s, 2.4*s), christmasSnow.Alpha(0.85*alpha), 2.4*s)
	// Neck & head.
	strokeLine(p, cx+55*s, cy-1*s, cx+62*s, cy-12*s, max(2.2, 4.8*s), deerColor)
	p.Fill(ui.Rect{X: cx + 59*s, Y: cy - 17.5*s, W: 11*s, H: 6.5*s}, deerColor, 3.2*s)
	// Golden branching antlers.
	antler := christmasGold.Alpha(0.92 * alpha)
	strokeLine(p, cx+61*s, cy-17*s, cx+57*s, cy-27*s, max(1, 1.6*s), antler)
	strokeLine(p, cx+59*s, cy-22*s, cx+54*s, cy-24*s, max(1, 1.2*s), antler)
	strokeLine(p, cx+63*s, cy-17*s, cx+65*s, cy-26*s, max(1, 1.6*s), antler)
	strokeLine(p, cx+64*s, cy-22*s, cx+69*s, cy-24*s, max(1, 1.2*s), antler)
	// Rudolph's glowing red nose!
	nx, ny := cx+70.5*s, cy-14.5*s
	p.FillRadialGradient(circle(nx, ny, 7.5*s), ui.RadialGradient{Stops: []ui.GradientStop{
		{Color: ui.Hex("#ff3b4f").Alpha(0.75 * alpha), At: 0.0},
		{Color: ui.Hex("#ff3b4f").Alpha(0), At: 1.0},
	}}, 7.5*s)
	p.Fill(circle(nx, ny, 2.2*s), ui.Hex("#ff5263").Alpha(alpha), 2.2*s)
}

// drawPineForest draws a delicate pine tree horizon with tiny twinkling lights.
func drawPineForest(p *ui.Painter, r ui.Rect, alpha float32, now time.Time) {
	if r.W <= 0 || alpha <= 0.01 {
		return
	}
	t := float64(now.UnixNano()) / 1e9
	treeCol := ui.Hex("#050d0a").Alpha(0.92 * alpha)
	lightCols := []ui.Color{christmasGold, christmasBerry, christmasSnow, christmasEmerald}
	baseY := r.Y + r.H
	step := max(float32(58), r.W/22)
	for i := 0; float32(i)*step <= r.W+step; i++ {
		tx := r.X + float32(i)*step + (lineRandom(float64(i)*3.1, 0.7)-0.5)*18
		h := float32(46 + lineRandom(float64(i)*5.3, 1.9)*58)
		w := h * 0.62
		// Layered triangle pine silhouette.
		tree := (&ui.Path{}).
			MoveTo(tx, baseY-h).
			LineTo(tx-w*0.5, baseY).
			LineTo(tx+w*0.5, baseY).
			Close()
		p.FillPath(tree, treeCol)
		// Subtle warm fairy dot near the crown on alternating trees.
		if i%2 == 0 {
			twinkle := 0.45 + 0.55*float32(math.Sin(t*2.6+float64(i)*1.3))
			col := lightCols[i%len(lightCols)].Alpha(0.85 * twinkle * alpha)
			ly := baseY - h*0.62
			p.FillRadialGradient(circle(tx, ly, 5.5), ui.RadialGradient{Stops: []ui.GradientStop{
				{Color: col, At: 0.0},
				{Color: col.Alpha(0), At: 1.0},
			}}, 5.5)
			p.Fill(circle(tx, ly, 1.8), christmasSnow.Alpha(0.8*twinkle*alpha), 1.8)
		}
	}
}

// drawFairyLights draws a subtle warm twinkling light strand along the top edge
// of the bottom player dock.
func drawFairyLights(p *ui.Painter, r ui.Rect, now time.Time, alpha float32) {
	if r.W < 120 || alpha <= 0.01 {
		return
	}
	t := float64(now.UnixNano()) / 1e9
	colors := []ui.Color{christmasGold, christmasBerry, ui.Hex("#ffefc2"), christmasEmerald}
	n := int(r.W / 56)
	if n < 6 {
		n = 6
	}
	if n > 24 {
		n = 24
	}
	padX := float32(26)
	span := r.W - 2*padX
	for i := range n {
		frac := float32(i) / float32(max(1, n-1))
		lx := r.X + padX + span*frac
		ly := r.Y + 1.5
		twinkle := 0.50 + 0.50*float32(math.Sin(t*2.2+float64(i)*0.95))
		col := colors[i%len(colors)].Alpha(0.82 * twinkle * alpha)
		p.FillRadialGradient(circle(lx, ly, 7.5), ui.RadialGradient{Stops: []ui.GradientStop{
			{Color: col.Alpha(0.55 * twinkle * alpha), At: 0.0},
			{Color: col.Alpha(0), At: 1.0},
		}}, 7.5)
		p.Fill(circle(lx, ly, 1.9), col, 1.9)
	}
}

// christmasBadge is a minimal gold festive badge shown in the sidebar header,
// topped with a cute mini Santa hat.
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
	badge := ui.Row(c.Key("xmas-badge")).Padding(3, 10, 3, 18).Radius(999).Gap(4).AlignItems(ui.Center).
		Background(bg).Border(0.5, fg.Alpha(0.42)).PassThrough()
	badge.Draw(func(p *ui.Painter, r ui.Rect) {
		drawSantaHat(p, r.X+10, r.Y+r.H/2-1, 13, 1)
	})
	badge.Children(func() {
		ui.Text(c, T("Merry Christmas")).FontSize(10.5).FontWeight(700).TextColor(fg)
	})
}

// christmasSplashOverlay renders a full-screen festive welcome screen when the
// app launches during the Christmas window. On Android, it plays the interactive
// 3D Galaxy Christmas Tree WebView splash with a Skip button and auto-enters
// when finished (falling back to the native Santa splash if offline).
func (a *app) christmasSplashOverlay(c *ui.Context) {
	if !a.christmasOn() || a.win == nil {
		return
	}
	if runtime.GOOS == "android" && n7car.Available() && !a.xmas.webSplashStarted {
		a.xmas.webSplashStarted = true
		a.xmas.splashDismissed = true
		go func() {
			shown, err := n7car.ShowWebSplash(context.Background(), galaxyTreeSplashURL, galaxyTreeSplashTimer)
			if err != nil || !shown {
				a.post(func() {
					a.xmas.splashStart = time.Time{}
					a.xmas.splashDismissed = false
				})
			}
		}()
		return
	}
	if a.xmas.splashDismissed {
		return
	}
	now := c.Now()
	if a.xmas.splashStart.IsZero() {
		a.xmas.splashStart = now
	}
	elapsed := now.Sub(a.xmas.splashStart)
	if elapsed >= xmasSplashDuration {
		a.xmas.splashDismissed = true
		return
	}
	alpha := float32(1)
	if rem := xmasSplashDuration - elapsed; rem < xmasSplashFade {
		alpha = clamp01(float32(rem.Seconds() / xmasSplashFade.Seconds()))
		alpha = alpha * alpha * (3 - 2*alpha)
	}
	prog := clamp01(float32(elapsed.Seconds() / xmasSplashDuration.Seconds()))

	splash := ui.Box(c.Key("christmas-splash")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Opacity(alpha)
	if splash.Clicked() {
		a.xmas.splashDismissed = true
		return
	}
	splash.Draw(func(p *ui.Painter, r ui.Rect) {
		p.FillGradient(r, ui.LinearGradient{
			Angle: 180,
			Oklab: true,
			From:  ui.Hex("#071512"),
			To:    ui.Hex("#140b10"),
		}, 0)

		// Soft champagne-gold crescent moon in top-right sky.
		mx, my, mr := r.X+r.W*0.78, r.Y+r.H*0.22, min(r.W, r.H)*0.075
		p.FillRadialGradient(circle(mx, my, mr*3.2), ui.RadialGradient{Stops: []ui.GradientStop{
			{Color: christmasGold.Alpha(0.26), At: 0.0},
			{Color: christmasGold.Alpha(0), At: 1.0},
		}}, mr*3.2)
		p.Fill(circle(mx, my, mr), christmasGold.Alpha(0.92), mr)
		p.Fill(circle(mx+mr*0.36, my-mr*0.18, mr*0.92), ui.Hex("#0a1614"), mr*0.92)

		// Gentle snowfall.
		drawChristmasSnow(p, r, 0.95)

		// Santa riding his sleigh across the starry sky.
		sx := r.X - 110 + (r.W+220)*(0.08+0.84*prog)
		sy := r.Y + r.H*0.30 - float32(math.Sin(float64(prog)*math.Pi))*r.H*0.06
		scale := max(float32(1.15), min(float32(1.95), r.W/700))
		drawSantaSleigh(p, sx, sy, scale, 1, p.Now())

		// Pine tree silhouette along the bottom with twinkling lights.
		drawPineForest(p, ui.Rect{X: r.X, Y: r.Y + r.H - 110, W: r.W, H: 110}, 0.95, p.Now())
	})
	splash.Children(func() {
		ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(10).Padding(80, 24, 0, 24).PassThrough().Children(func() {
			ui.Text(c, "Merry Christmas").FontSize(42).FontWeight(800).LetterSpacing(1.2).TextColor(christmasGold)
			ui.Text(c, T("Merry Christmas")).FontSize(26).FontWeight(700).TextColor(christmasSnow)
			ui.Text(c, "MyGo Music").FontSize(14).FontWeight(600).LetterSpacing(2).TextColor(christmasSnow.Alpha(0.55)).Margin(6, 0, 0, 0)
		})
		ui.Row(c).Absolute().Left(0).Right(0).Bottom(24).Justify(ui.Center).PassThrough().Children(func() {
			ui.Text(c, T("Tap anywhere to enter")).FontSize(12).TextColor(christmasSnow.Alpha(0.45))
		})
	})
	c.After(33 * time.Millisecond)
}

// christmasSantaFlyby periodically sends Santa on his sleigh across the upper
// sky while music is playing (and shortly after switching to a new track).
func (a *app) christmasSantaFlyby(c *ui.Context, strength float32) {
	if !a.christmasOn() || !a.pl.Playing() || strength <= 0.01 {
		return
	}
	now := c.Now()
	curID := ""
	if tr := a.pl.Current(); tr != nil {
		curID = tr.ID
	}
	if curID != "" && curID != a.xmas.flybyTrack {
		a.xmas.flybyTrack = curID
		// Start a cheerful flyby ~1.5s after a new song begins.
		a.xmas.flybyStart = now.Add(1500 * time.Millisecond)
	}
	if a.xmas.flybyStart.IsZero() {
		a.xmas.flybyStart = now.Add(2 * time.Second)
	}
	elapsed := now.Sub(a.xmas.flybyStart)
	if elapsed < 0 {
		c.After(min(-elapsed, 500*time.Millisecond))
		return
	}
	if elapsed >= xmasFlybyDuration {
		if elapsed >= xmasFlybyInterval {
			a.xmas.flybyStart = now
			elapsed = 0
		} else {
			c.After(min(xmasFlybyInterval-elapsed, time.Second))
			return
		}
	}
	prog := clamp01(float32(elapsed.Seconds() / xmasFlybyDuration.Seconds()))
	alpha := strength
	if prog < 0.08 {
		alpha *= prog / 0.08
	} else if prog > 0.90 {
		alpha *= (1 - prog) / 0.10
	}
	ui.Box(c.Key("santa-flyby")).Absolute().Top(0).Left(0).Right(0).Height(220).PassThrough().Draw(func(p *ui.Painter, r ui.Rect) {
		sx := r.X - 100 + (r.W+200)*prog
		sy := r.Y + 84 + float32(math.Sin(float64(prog)*math.Pi*2.0))*18
		scale := max(float32(0.85), min(float32(1.25), r.W/980))
		drawSantaSleigh(p, sx, sy, scale, alpha, p.Now())
	})
	c.After(33 * time.Millisecond)
}
