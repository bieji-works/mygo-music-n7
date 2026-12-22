package app

import (
	"math"
	"runtime"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// scrubState is a progress bar's own: the value dragged, while it is, and
// the levels of the music its smoke follows.
type scrubState struct {
	v float64
	// held is set while the pointer pressed on the bar is down, wherever
	// it has gone since: Pressed is false off the bar, which is thin.
	held   bool
	active bool // dragged since the last frame, to seek once let go
	level  barState
	bass   float32
	bassAt time.Time
}

func secs(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

// scrubber shows how far the track is, and seeks where it is dragged or
// clicked: the bar thickens under the pointer, and its knob shows. With a
// smoke color, the bar is a comet while music plays: what has played is a
// streak brightening to the playhead, which glows and trails smoke that
// rises and fades, thicker as the music is louder.
func (a *app) scrubber(c *ui.Context, st *scrubState, track, fill ui.Color, height float32, smoke ui.Color) ui.Element {
	pl := a.pl
	dur := pl.Duration().Seconds()
	if !st.active && !st.held {
		st.v = pl.Position().Seconds()
	}
	s := ui.SliderBase(c, &st.v, 0, max(dur, 1)).Height(height).FocusRing(false).Label(T("Progress")).Cursor(ui.CursorPointer)
	// The press and its release come to the bar wherever the pointer is,
	// and go on to the slider, which follows the pointer.
	s.HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputPointerDown:
			st.held = ev.Button == 0
		case ui.InputPointerUp:
			st.held = false
		}
		return false
	})
	pressed := st.held
	switch {
	case pressed:
		st.active = true
	case st.active:
		// Let go: there, but not right at the end, which would end the
		// song as it begins to play.
		st.active = false
		pl.Seek(secs(min(st.v, max(0, dur-1))))
	case s.Changed():
		pl.Seek(secs(min(st.v, max(0, dur-1))))
	}
	hot := s.Hovered() || pressed
	thick := float32(4)
	if runtime.GOOS == "android" {
		thick = 6
	}
	if hot {
		thick += 2
	}
	thick = s.AnimateTo("thick", thick, ui.Snappy)
	knob := float32(0)
	if runtime.GOOS == "android" {
		knob = 0.9
	}
	if hot {
		knob = 1.15
	}
	knob = s.AnimateTo("knob", knob, ui.Snappy)
	// The smoke settles away as the music pauses, and while dragging.
	smoking := float32(0)
	if smoke.A > 0 && a.settings.Smoke && pl.Playing() && !pl.Loading() && !st.active {
		smoking = 1
	}
	smoking = s.AnimateTo("smoke", smoking, ui.Animation{Duration: 600 * time.Millisecond})
	s.Draw(func(p *ui.Painter, r ui.Rect) {
		at := st.v
		if !st.active {
			at = pl.Position().Seconds()
		}
		frac := float32(0)
		if dur > 0 {
			frac = float32(min(1, max(0, at/dur)))
		}
		y := r.Y + (r.H-thick)/2
		head, cy := r.X+r.W*frac, r.Y+r.H/2
		p.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: thick}, track, thick/2)
		// What has downloaded, a shade lighter.
		if got, ok := pl.Downloaded(); ok && float32(got) < 1 {
			p.Fill(ui.Rect{X: r.X, Y: y, W: r.W * float32(got), H: thick}, track, thick/2)
		}
		played := ui.Rect{X: r.X, Y: y, W: max(thick, head-r.X), H: thick}
		if smoking > 0.01 {
			lv, live := pl.Levels()
			now := p.Now()
			st.level.step(now, lv, live)
			dt := float32(now.Sub(st.bassAt).Seconds())
			if st.bassAt.IsZero() || dt <= 0 || dt > 0.2 {
				dt = 1.0 / 60
			}
			st.bassAt = now
			rawBass := st.level.group(0, 6)
			rate := float32(5.5)
			if rawBass > st.bass {
				rate = 16.0
			}
			st.bass += (rawBass - st.bass) * min(1, rate*dt)
			bass := st.bass

			// Soft outer comet aura ribbon along the played track.
			auraW := min(float32(84), played.W)
			if auraW > 2 {
				auraRect := ui.Rect{X: head - auraW, Y: y - thick*0.65, W: auraW, H: thick * 2.3}
				p.FillGradient(auraRect, ui.LinearGradient{
					Angle: 90,
					From:  smoke.Alpha(0),
					To:    smoke.Alpha(0.28 * smoking),
				}, auraRect.H/2)
			}
			// A streak of light, brightest at the head.
			p.FillGradient(played, ui.LinearGradient{Angle: 90, Oklab: true,
				From: fill.Mix(smoke, smoking).Alpha(0.35), To: fill.Mix(smoke, 0.85*smoking)}, thick/2)
			drawSmoke(p, head, cy, now, bass, smoke, smoking)
			// Layered radial GPU bloom around the playhead and its pearl core.
			outerR := (14 + 10*bass) * smoking
			p.FillRadialGradient(circle(head, cy, outerR), ui.RadialGradient{Stops: []ui.GradientStop{
				{Color: smoke.Alpha(0.32 * smoking), At: 0.0},
				{Color: smoke.Alpha(0.10 * smoking), At: 0.45},
				{Color: smoke.Alpha(0), At: 1.0},
			}}, outerR)
			innerR := (6.5 + 4.5*bass) * smoking
			p.FillRadialGradient(circle(head, cy, innerR), ui.RadialGradient{Stops: []ui.GradientStop{
				{Color: white.Alpha(0.85 * smoking), At: 0.0},
				{Color: smoke.Alpha(0.55 * smoking), At: 0.45},
				{Color: smoke.Alpha(0), At: 1.0},
			}}, innerR)
			core := thick * (1.1 + 0.30*bass)
			p.Fill(ui.Rect{X: head - core/2, Y: cy - core/2, W: core, H: core}, white.Mix(smoke, 0.12).Alpha(smoking), core/2)
		} else {
			p.Fill(played, fill, thick/2)
		}
		if knob > 0.01 {
			k := 12 * knob
			p.Shadow(ui.Rect{X: head - k/2, Y: r.Y + (r.H-k)/2, W: k, H: k}, k/2, 0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.3))
			p.Fill(ui.Rect{X: head - k/2, Y: r.Y + (r.H-k)/2, W: k, H: k}, fill, k/2)
		}
		switch {
		case smoking > 0.01 && (pl.Playing() || smoking < 1):
			p.AnimationFrameRate(60)
		case pl.Playing() && !st.active && dur > 0:
			// Again when the fill has moved a pixel of the screen, which
			// takes a good part of a second, rather than every frame.
			perPixel := dur / float64(r.W*p.Scale())
			p.After(max(16*time.Millisecond, secs(perPixel)))
		}
	})
	return s
}

// Smoke from the playhead: continuous silk wisps shed smoothly with zero
// popping, drifting back and rising with delicate optical sparks.
const (
	smokeLife  = 1.35 // seconds
	smokeWisps = 22   // alive at once
)

// drawSmoke draws smooth radial silk wisps and micro-sparks trailing from (x, y).
func drawSmoke(p *ui.Painter, x, y float32, now time.Time, loud float32, color ui.Color, shown float32) {
	t := float64(now.UnixNano()) / 1e9
	interval := smokeLife / smokeWisps
	first := math.Floor(t / interval)
	mistTint := color.Mix(white, 0.22)
	for j := range smokeWisps {
		k := first - float64(j)
		age := float32(t - k*interval)
		if age < 0 || age > smokeLife {
			continue
		}
		r := func(o float64) float32 { return lineRandom(k, o) }
		f := age / smokeLife
		// Smooth fade-in over first 14% of life, gentle exponential dissolve afterwards.
		enter := clamp01(f / 0.14)
		enter = enter * enter * (3 - 2*enter)
		fade := float32(math.Pow(float64(1-f), 1.55)) * enter

		riseBoost := 1 + 0.45*loud
		wx := x - age*(14+24*r(1))
		wy := y - age*(10+16*r(2))*riseBoost + float32(math.Sin(float64(age)*(2.2+2.0*float64(r(3)))+float64(r(4))*2*math.Pi))*5.5*f*(0.8+0.4*loud)
		rad := (4.5 + f*(13+10*r(4))) * (0.9 + 0.28*loud)
		alpha := (0.20 + 0.24*loud) * fade * shown
		if alpha > 0.006 {
			p.FillRadialGradient(circle(wx, wy, rad), ui.RadialGradient{Stops: []ui.GradientStop{
				{Color: mistTint.Alpha(alpha), At: 0.0},
				{Color: color.Alpha(alpha * 0.42), At: 0.48},
				{Color: color.Alpha(0), At: 1.0},
			}}, rad)
		}
		// Subtle crisp starlight micro-spark on every 4th particle.
		if int(k)%4 == 0 && f < 0.72 {
			spAlpha := (0.45 + 0.40*loud) * (1 - f/0.72) * enter * shown
			sr := 1.1 + 0.7*r(6)
			p.Fill(circle(wx+2*(r(5)-0.5), wy-2*f, sr), white.Alpha(spAlpha), sr)
		}
	}
}

// tickTimes redraws the view as the next second of the track begins, for
// the times shown.
func (a *app) tickTimes(c *ui.Context) {
	if a.pl.Playing() && a.pl.Ready() {
		pos := a.pl.Position()
		c.After(time.Second - pos%time.Second + 10*time.Millisecond)
	}
}

// volumeButton is the speaker, which opens the volume in a popover above
// it, as an AppKit popover: a native slider standing up, the volume in
// percent over it. The wheel over the speaker turns it up and down
// without opening it.
func (a *app) volumeButton(c *ui.Context, color ui.Color) {
	iconSize := float32(16)
	if runtime.GOOS == "android" {
		iconSize = 22
	}
	b := iconButton(c.Key("volume-button"), volumeIcon(a.volume), iconSize, color, T("Volume"))
	if b.Clicked() {
		a.volumeOpen = !a.volumeOpen
	}
	b.HandleInput(func(ev ui.InputEvent) bool { return a.scrollVolume(ev) })
	pop := popoverColors(a.pal.dark)
	ui.PopoverBase(c.Key("volume-popover"), b, &a.volumeOpen, func(panel ui.Element) {
		const arrow = 7
		panel.AttachTo(b, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, arrow+3, 0).Width(52).Padding(11, 0, 12, 0).
			Radius(12).Background(pop.fill).Border(0.5, pop.edge).Shadow(0, 8, 24, -4, ui.RGBA(0, 0, 0, 0.2)).
			AlignItems(ui.Center).Gap(8).Label(T("Volume"))
		panel.Draw(func(p *ui.Painter, r ui.Rect) {
			// The arrow pointing at the speaker, its sides edged as the
			// panel is, over the panel's border.
			cx, foot := r.X+r.W/2, r.Y+r.H
			tip := (&ui.Path{}).MoveTo(cx-arrow-1, foot-0.75).LineTo(cx-1.2, foot+arrow-1.2).
				QuadTo(cx, foot+arrow, cx+1.2, foot+arrow-1.2).LineTo(cx+arrow+1, foot-0.75).Close()
			p.FillPath(tip, pop.fill)
			edge := (&ui.Path{}).MoveTo(cx-arrow-1, foot).LineTo(cx-1.2, foot+arrow-1.2).
				QuadTo(cx, foot+arrow, cx+1.2, foot+arrow-1.2).LineTo(cx+arrow+1, foot)
			p.StrokePath(edge, 0.5, pop.edge)
		})
		ui.Textf(c, "%d%%", int(a.volume*100+0.5)).FontSize(11).FontWeight(500).FontFeatures("tnum").TextColor(a.pal.muted)
		a.nativeVolumeSlider(c, pop)
	})
}

// popover holds the colors of a popover as AppKit draws them.
type popover struct {
	fill, edge, track, knob ui.Color
}

func popoverColors(dark bool) popover {
	if dark {
		return popover{fill: ui.Hex("#1a1c24"), edge: ui.RGBA(255, 255, 255, 0.13), track: ui.RGBA(255, 255, 255, 0.16), knob: ui.Hex("#f5f7fb")}
	}
	return popover{fill: ui.Hex("#ffffff"), edge: ui.RGBA(15, 23, 42, 0.10), track: ui.RGBA(15, 23, 42, 0.12), knob: ui.Hex("#ffffff")}
}

// nativeVolumeSlider is a vertical slider as AppKit draws one: a thin
// track, filled with the accent from the foot to a round knob.
func (a *app) nativeVolumeSlider(c *ui.Context, pop popover) {
	const knob, track = 20, 4
	s := ui.SliderBase(c.Key("volume"), &a.volume, 0, 1).Vertical().Size(knob+8, 124).PaddingY(knob / 2).
		Step(0.01).AutoFocus().FocusRing(false).Label(T("Volume"))
	if s.Changed() {
		a.pl.SetVolume(a.volume)
	}
	s.HandleInput(func(ev ui.InputEvent) bool { return a.scrollVolume(ev) })
	pressed := s.Pressed()
	v := float32(a.volume)
	accent := a.pal.accent
	s.Draw(func(p *ui.Painter, r ui.Rect) {
		top, foot := r.Y+knob/2, r.Y+r.H-knob/2
		x := r.X + (r.W-track)/2
		y := foot - (foot-top)*v
		p.Fill(ui.Rect{X: x, Y: top - track/2, W: track, H: foot - top + track}, pop.track, track/2)
		p.Fill(ui.Rect{X: x, Y: y, W: track, H: foot - y + track/2}, accent, track/2)
		k := ui.Rect{X: r.X + (r.W-knob)/2, Y: y - knob/2, W: knob, H: knob}
		p.Shadow(k, knob/2, 0, 0.5, 1.5, 0, ui.RGBA(0, 0, 0, 0.3))
		p.Shadow(k, knob/2, 0, 1, 4, 0, ui.RGBA(0, 0, 0, 0.12))
		fill := pop.knob
		if pressed {
			fill = fill.Mix(ui.RGB(0, 0, 0), 0.06)
		}
		p.Fill(k, fill, knob/2)
		p.Stroke(k, ui.RGBA(0, 0, 0, 0.08), knob/2, 0.5)
	})
}

// wheelVolumeStep is how much one mouse-wheel event turns the volume.
const wheelVolumeStep = 0.03

// scrollVolume turns the volume up as the wheel or the fingers scroll up.
// Fingers on a touchpad turn it as far as they scroll; a mouse wheel turns
// it a fixed step per event, as how far a notch scrolls depends on the
// system's lines-per-notch setting, so a notch was a third of the volume
// on some machines.
func (a *app) scrollVolume(ev ui.InputEvent) bool {
	if ev.Kind != ui.InputScroll {
		return false
	}
	a.volume = min(1, max(0, a.volume-volumeScroll(ev)))
	a.pl.SetVolume(a.volume)
	return true
}

// volumeScroll is how much a scroll turns the volume down.
func volumeScroll(ev ui.InputEvent) float64 {
	if ev.Precise {
		return float64(ev.DY) / 400
	}
	switch {
	case ev.DY > 0:
		return wheelVolumeStep
	case ev.DY < 0:
		return -wheelVolumeStep
	}
	return 0
}

// volumeIcon is the speaker for volume v: silent, or with one or two waves.
func volumeIcon(v float64) *ui.SVG {
	switch {
	case v == 0:
		return iconMute
	case v < 0.4:
		return iconVolumeLow
	default:
		return iconVolume
	}
}

// muteButton is the speaker, which mutes and unmutes.
func (a *app) muteButton(c *ui.Context, color ui.Color) {
	icon := iconVolume
	if a.volume == 0 {
		icon = iconMute
	}
	if iconButton(c.Key("mute"), icon, 16, color, T("Mute")).Clicked() {
		if a.volume > 0 {
			a.mutedFrom, a.volume = a.volume, 0
		} else {
			a.volume = max(a.mutedFrom, 0.5)
		}
		a.pl.SetVolume(a.volume)
	}
}

// volumeSlider is a slim slider with the speaker before it, which mutes.
func (a *app) volumeSlider(c *ui.Context, color, track ui.Color, width float32) {
	ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
		a.muteButton(c, color)
		s := ui.SliderBase(c.Key("volume"), &a.volume, 0, 1).Width(width).Height(16).FocusRing(false).Label(T("Volume"))
		if s.Changed() {
			a.pl.SetVolume(a.volume)
		}
		hot := s.Hovered() || s.Pressed()
		thick := float32(4)
		if hot {
			thick = 5
		}
		thick = s.AnimateTo("thick", thick, ui.Snappy)
		v := float32(a.volume)
		s.Draw(func(p *ui.Painter, r ui.Rect) {
			y := r.Y + (r.H-thick)/2
			p.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: thick}, track, thick/2)
			p.Fill(ui.Rect{X: r.X, Y: y, W: max(thick, r.W*v), H: thick}, color, thick/2)
		})
	})
}

// transport is the row of controls: shuffle, previous, play, next, repeat.
func (a *app) transport(c *ui.Context, color, dim, on ui.Color, size float32) {
	pl := a.pl
	discBg, discFg := ui.Hex("#14161d"), ui.Hex("#ffffff")
	if a.pal.dark || color == white {
		discBg, discFg = ui.Hex("#f6f7fa"), ui.Hex("#101218")
	}
	if a.christmasOn() {
		discBg, discFg = christmasBerry, christmasSnow
	}
	ui.Row(c).Gap(size * 0.55).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		shuffle := dim
		if pl.Shuffle() {
			shuffle = on
		}
		if iconButton(c.Key("shuffle"), iconShuffle, size*0.64, shuffle, T("Shuffle")).Clicked() {
			pl.ToggleShuffle()
		}
		if iconButton(c.Key("prev"), iconPrev, size*0.86, color, T("Previous")).Clicked() {
			pl.Prev()
		}
		if heroPlayButton(c.Key("play"), pl.Playing(), size*1.95, discBg, discFg).Clicked() {
			pl.TogglePlay()
		}
		if iconButton(c.Key("next"), iconNext, size*0.86, color, T("Next")).Clicked() {
			pl.Next()
		}
		repeat, ricon := dim, iconRepeat
		switch pl.Repeat() {
		case player.RepeatAll:
			repeat = on
		case player.RepeatOne:
			repeat, ricon = on, iconRepeat1
		}
		if iconButton(c.Key("repeat"), ricon, size*0.64, repeat, T("Repeat")).Clicked() {
			pl.CycleRepeat()
		}
	})
}

// playerBar runs along the foot of the content: what plays, its controls
// and its progress, and the volume.
func (a *app) playerBar(c *ui.Context) {
	p := a.pal
	pl := a.pl
	tr := pl.Current()
	a.tickTimes(c)
	// Over the foot of the page: while content is under it, its edge frosts
	// it, with a hairline along the top.
	barH := playerBarH()
	edge := ui.Box(c.Key("bottom-edge")).Absolute().Left(0).Right(0).Bottom(0).Height(barH).
		Material(glass.ScrollEdge{Hard: true, Bottom: true, Background: p.bg})
	edge.Opacity(edgeShown(edge, a.underBottom))
	if carNarrow(c) {
		a.compactPlayerBar(c, tr)
		return
	}
	car := runtime.GOOS == "android"
	dockH, dockPadX, dockRadius, dockGap := float32(68), float32(16), float32(18), float32(18)
	coverSize, titleSize, subSize, likeSize := float32(48), float32(14), float32(12), float32(16)
	ctrlW, ctrlMinW, transportSize, scrubH, timeSize, timeW := float32(450), float32(300), float32(18), float32(14), float32(11), float32(34)
	sideIconSize, sideGap := float32(16), float32(6)
	if car {
		dockH, dockPadX, dockRadius, dockGap = 92, 20, 22, 20
		coverSize, titleSize, subSize, likeSize = 58, 15.5, 13, 20
		ctrlW, ctrlMinW, transportSize, scrubH, timeSize, timeW = 540, 360, 26, 24, 12.5, 40
		sideIconSize, sideGap = 22, 10
	}
	dockBg := p.surface
	if p.dark && tr != nil && a.npArt != nil && !a.npArt.failed {
		dockBg = p.surface.MixOklab(a.npArt.tint, 0.08)
	}
	// The controls keep the middle, between sides that share what is left:
	// narrower, the middle gives up to 140 DIPs, and what plays keeps room
	// for its cover, some of its title and its heart.
	controls := 3*(sideIconSize+16) + 2*sideGap // lyrics, queue and the speaker
	dock := ui.Row(c.Key("player-dock")).Absolute().Left(14).Right(14).Bottom(8).Height(dockH).PaddingX(dockPadX).Gap(dockGap).
		Radius(dockRadius).AlignItems(ui.Center).Background(dockBg).Border(0.5, p.rim).Shadow(0, 10, 28, -6, p.cardShade)
	if a.christmasOn() {
		dock.Draw(func(painter *ui.Painter, r ui.Rect) {
			drawFairyLights(painter, r, painter.Now(), 0.90)
		})
	}
	dock.Children(func() {
		// What plays.
		ui.Row(c).Grow(1).Basis(0).MinWidth(150).Children(func() {
			if tr == nil {
				ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(coverSize, coverSize).Radius(10).Background(p.hover).Border(0.5, p.rim).Center().Children(func() {
						ui.Icon(c, iconNote).Size(18, 18).TextColor(p.faint)
					})
					ui.Text(c, T("Not Playing")).FontSize(titleSize - 1).TextColor(p.muted)
				})
				return
			}
			info := ui.ButtonBase(c.Key("info")).Gap(12).AlignItems(ui.Center).FocusRing(false).Shrink(1).MinWidth(0).Label(T("Open Now Playing"))
			hovered := info.Hovered()
			info.Children(func() {
				// Now Playing grows out of the cover, which is gone from the
				// bar while it shows.
				mini := ui.Box(c.Key("mini-cover")).Size(coverSize, coverSize).Shrink(0)
				if b := mini.LayoutBounds(); b.W > 0 {
					a.npFrom = b
				}
				if a.npT > 0 && !a.npStill {
					mini.Opacity(0)
				}
				mini.Children(func() {
					a.trackCover(c, tr, 120, coverSize, npFromRadius, false).Shadow(0, 2, 8, 0, p.cardShade)
					if hovered {
						ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Radius(npFromRadius).Center().
							Background(ui.RGBA(0, 0, 0, 0.35)).TextColor(ui.RGB(255, 255, 255)).Children(func() {
							ui.Icon(c, iconDown).Size(18, 18).Rotate(180)
						})
					}
				})
				ui.Column(c).Shrink(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, tr.Name).FontSize(titleSize).FontWeight(600).SingleLine()
					// What it is waiting on shows in place of the artists.
					var sub string
					color := p.muted
					switch {
					case pl.Loading():
						sub = T("Buffering…")
					case pl.Err() != "":
						sub, color = pl.Err(), p.accent
					}
					if sub == "" {
						a.artistLinks(c, tr, p.muted, p.text).FontSize(subSize).SingleLine()
					} else {
						ui.Text(c, sub).FontSize(subSize).TextColor(color).SingleLine()
					}
				})
			})
			if info.Clicked() {
				a.nowPlaying = true
			}
			a.likeButton(c.Key("like"), tr, likeSize, p.muted).Margin(0, 0, 0, 4).Shrink(0)
		})

		// Controls over the progress.
		scrubFill := p.text.Alpha(0.85)
		scrubSmoke := p.accent
		if a.christmasOn() {
			scrubFill = christmasGold
			scrubSmoke = christmasGold
		}
		ui.Column(c).Width(ctrlW).Shrink(1).MinWidth(ctrlMinW).Gap(2).AlignItems(ui.Stretch).Children(func() {
			a.transport(c, p.text, p.muted, p.accent, transportSize)
			ui.Row(c).Gap(10).AlignItems(ui.Center).Margin(2, 0, 0, 0).Children(func() {
				ui.Text(c, clock(pl.Position())).FontSize(timeSize).FontFeatures("tnum").TextColor(p.muted).Width(timeW).TextAlign(ui.End)
				a.scrubber(c.Key("bar-scrub"), &a.barScrub, p.press, scrubFill, scrubH, scrubSmoke).Grow(1)
				ui.Text(c, clock(pl.Duration())).FontSize(timeSize).FontFeatures("tnum").TextColor(p.muted).Width(timeW)
			})
		})

		// Lyrics and volume.
		ui.Row(c).Grow(1).Basis(0).MinWidth(controls).Justify(ui.End).AlignItems(ui.Center).Gap(sideGap).Children(func() {
			lyr := p.muted
			if a.nowPlaying {
				lyr = p.accent
			}
			label := T("Lyrics")
			if tr != nil && tr.ShowID != "" {
				label = T("About This Episode")
			}
			if iconButton(c.Key("lyrics"), iconLyrics, sideIconSize, lyr, label).Clicked() && tr != nil {
				a.nowPlaying, a.npPane = true, a.lyricsPaneChosen()
			}
			if iconButton(c.Key("queue"), iconQueue, sideIconSize, p.muted, T("Queue")).Clicked() && tr != nil {
				a.nowPlaying, a.npPane = true, paneQueue
			}
			a.volumeButton(c, p.text.Alpha(0.75))
		})
	})
}

// compactPlayerBar keeps the essential controls usable in a split-screen pane.
func (a *app) compactPlayerBar(c *ui.Context, tr *music.Track) {
	p, pl := a.pal, a.pl
	discBg, discFg := ui.Hex("#14161d"), ui.Hex("#ffffff")
	if p.dark {
		discBg, discFg = ui.Hex("#f6f7fa"), ui.Hex("#101218")
	}
	ui.Column(c.Key("compact-dock")).Absolute().Left(8).Right(8).Bottom(6).Height(72).Padding(6, 12, 4, 12).
		Radius(16).Background(p.surface).Border(0.5, p.rim).Shadow(0, 8, 22, -6, p.cardShade).Children(func() {
		ui.Row(c).Grow(1).Gap(6).AlignItems(ui.Center).Children(func() {
			info := ui.ButtonBase(c.Key("info")).Grow(1).Shrink(1).MinWidth(0).Gap(8).Label(T("Open Now Playing")).AlignItems(ui.Center)
			info.Children(func() {
				if tr != nil {
					a.trackCover(c, tr, 96, 34, 7, false).Shrink(0)
				}
				name := T("Not Playing")
				if tr != nil {
					name = tr.Name
				}
				ui.Text(c, name).FontSize(13).FontWeight(600).SingleLine().Shrink(1)
			})
			if info.Clicked() && tr != nil {
				a.nowPlaying = true
			}
			if iconButton(c.Key("prev"), iconPrev, 16, p.text, T("Previous")).Clicked() {
				pl.Prev()
			}
			if heroPlayButton(c.Key("play"), pl.Playing(), 32, discBg, discFg).Clicked() {
				pl.TogglePlay()
			}
			if iconButton(c.Key("next"), iconNext, 16, p.text, T("Next")).Clicked() {
				pl.Next()
			}
			if iconButton(c.Key("lyrics"), iconLyrics, 16, p.muted, T("Lyrics")).Clicked() && tr != nil {
				a.nowPlaying, a.npPane = true, a.lyricsPaneChosen()
			}
			a.volumeButton(c, p.text.Alpha(0.75))
		})
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, clock(pl.Position())).FontSize(10).FontFeatures("tnum").TextColor(p.faint).Width(32)
			a.scrubber(c.Key("bar-scrub"), &a.barScrub, p.press, p.text.Alpha(0.75), 14, p.accent).Grow(1)
			ui.Text(c, clock(pl.Duration())).FontSize(10).FontFeatures("tnum").TextColor(p.faint).Width(32)
		})
	})
}
