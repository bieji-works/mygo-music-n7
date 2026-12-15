package app

import (
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"mygo-music/internal/player"
)

// The backdrop of Now Playing paints the cover's colors behind it, as
// a full-screen player does: a deep gradient of its main color, lighter at
// the top, with the cover itself, blurred, faintly through it. It stays
// still, so it is painted once a song, into a small canvas an eighth of the
// window across, which shows scaled up as smooth as it is: what moves over
// it then draws one image under it.
//
// The experimental fog (settings.Fog) makes it alive, as a mobile player's
// player's is: fog of the cover's color, billowing as it rises slowly
// through a deep shade of it, with crisp floating light motes glinting over it,
// brighter and thicker with the bass. A shader paints the silk fog into a
// high-resolution offscreen canvas on the GPU, locked to 60 fps while music
// plays; the CPU paints it still. Paused, the fog glides to a stop, and the
// canvas stays as it is.
//
// Another song's backdrop fades in over the last one's, which stays as it
// was, in a canvas of its own, until it is gone.

// fogSource paints layered billowing silk fog: domain-warped multi-octave
// polynomial noise (precision-safe on mobile GPUs) rising with Time, blending
// Fog over Deep with rich silk crests, bass illumination, and vignette depth.
const fogSource = `package main

var Time float
var Bass float
var Deep vec4
var Fog vec4

func hash(p vec2) float {
	p3 := fract(vec3(p.x, p.y, p.x) * 0.1031)
	p3 += dot(p3, vec3(p3.y, p3.z, p3.x) + vec3(33.33, 33.33, 33.33))
	return fract((p3.x + p3.y) * p3.z)
}

func noise(p vec2) float {
	i := floor(p)
	f := fract(p)
	u := f * f * (3.0 - 2.0*f)
	a := hash(i)
	b := hash(i + vec2(1, 0))
	c := hash(i + vec2(0, 1))
	d := hash(i + vec2(1, 1))
	return mix(mix(a, b, u.x), mix(c, d, u.x), u.y)
}

func fbm3(p vec2) float {
	v := 0.0
	amp := 0.5
	for i := 0; i < 3; i++ {
		v += amp * noise(p)
		p = p*2.04 + vec2(1.7, 9.2)
		amp *= 0.5
	}
	return v
}

func fbm4(p vec2) float {
	v := 0.0
	amp := 0.5
	for i := 0; i < 4; i++ {
		v += amp * noise(p)
		p = p*2.03 + vec2(2.3, 7.8)
		amp *= 0.5
	}
	return v
}

func Fragment(dst vec4, pos vec2) vec4 {
	size := rectSize()
	uv := pos / size
	p := pos / size.y * 2.5
	t := Time
	rise := vec2(0, t*0.11)
	q := vec2(fbm3(p+rise+vec2(0, t*0.045)), fbm3(p+rise+vec2(5.2, 1.3)-vec2(t*0.055, 0)))
	f := fbm4(p + rise + 0.95*q)
	// Broad silk banks and sculptural mist crests.
	bank := fbm3(p*0.46 + rise*0.6 + vec2(3.7, 1.1))
	mist := smoothstep(0.24-0.06*Bass, 0.78, f)
	crest := pow(smoothstep(0.42-0.05*Bass, 0.88, f), 1.6)
	cloud := (mist*0.65 + crest*0.55) * (0.48 + 0.72*smoothstep(0.28, 0.68, bank))
	// Thickest a little above the middle, softening toward the controls below.
	m := smoothstep(-0.08, 0.42, uv.y) * (1.0 - 0.48*smoothstep(0.66, 1.0, uv.y))
	c := mix(Deep.rgb, Fog.rgb, min(cloud*m*(0.88+0.36*Bass), 1.0))
	// Silk highlight glaze along dense crests on strong bass.
	c += Fog.rgb * crest * m * (0.14 + 0.22*Bass)
	// A broad studio glow behind it all, richer vignette at the corners.
	g := length((uv - vec2(0.5, 0.42)) * vec2(1.0, 1.25))
	c *= 1.10 - 0.44*smoothstep(0.18, 0.86, g)
	return vec4(c, 1)
}
`

var fogShader = sync.OnceValue(func() *shader.Shader { return shader.MustCompile(fogSource) })

// backdropFrame is how often the fog is painted while it moves (60 fps vsync).
const backdropFrame = time.Second / 60

// backdropFade is how long another song's backdrop takes to fade in.
const backdropFade = 700 * time.Millisecond

// backdropCache is the backdrop as last painted, and where the fog's
// drift and its pulse are.
type backdropCache struct {
	canvas     *ui.Canvas
	before     *ui.Canvas // the song before's, fading out over it
	fadeAt     time.Time  // when it began to
	art        *artwork
	tint       ui.Color
	fog        bool
	at         time.Time // when it was painted
	drift      float64   // the clouds' time, in seconds, which stops on pause
	speed      float64   // how fast drift goes: 1 playing, 0 paused
	level      barState
	smoothBass float32
	last       time.Time
}

// backdrop paints the backdrop behind Now Playing, still or fog.
func (a *app) backdrop(c *ui.Context, art *artwork, tint ui.Color) {
	pl := a.pl
	fog, still := a.settings.Fog, c.Preferences().ReduceMotion
	ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).PassThrough().Draw(func(p *ui.Painter, r ui.Rect) {
		// The CPU, drawing the fog for want of a GPU, paints far fewer
		// pixels, and those once a song: the fog stays still. On GPU, render
		// up to ~760px across so the silk mist looks crisp even on large car screens.
		gpu := p.Accelerated()
		div := float32(8)
		if fog && gpu {
			div = max(float32(2), r.W/760)
		}
		cw, ch := int(r.W/div)+1, int(r.H/div)+1
		bd := &a.backdropCache
		if bd.canvas != nil {
			if w, h := bd.canvas.Size(); w != cw || h != ch {
				bd.canvas, bd.before = nil, nil
			}
		}
		now := p.Now()
		if bd.canvas != nil && (bd.art != art || bd.tint != tint) {
			// Another song: the last one's stays as it was, fading out.
			bd.canvas, bd.before, bd.fadeAt = bd.before, bd.canvas, now
		}
		moving := fog && gpu && !still
		lv, live := pl.Levels()
		moved := bd.step(now, pl.Playing() && moving, lv, live && moving)
		due := now.Sub(bd.at) >= backdropFrame-2*time.Millisecond
		if bd.canvas == nil || bd.art != art || bd.tint != tint || bd.fog != fog || moved && due {
			if bd.canvas == nil {
				bd.canvas = ui.NewCanvas(cw, ch)
			}
			bd.art, bd.tint, bd.fog, bd.at = art, tint, fog, now
			bass := bd.smoothBass
			bd.canvas.Draw(p, func(cp *ui.Painter) {
				box := ui.Rect{W: float32(cw), H: float32(ch)}
				if fog {
					drawFog(cp, box, tint, float32(bd.drift), bass)
				} else {
					drawBackdrop(cp, box, art, tint)
				}
			})
		}
		p.Image(bd.canvas.Bitmap(), r, ui.FillBox)
		if bd.before != nil {
			if k := float32(now.Sub(bd.fadeAt)) / float32(backdropFade); k < 1 {
				// Eased out, as it fades.
				k = 1 - (1-k)*(1-k)*(1-k)
				p.ImageRegion(bd.before.Bitmap(), ui.Rect{}, r, ui.ImageOptions{Tint: white.Alpha(1 - k)})
				p.AnimationFrameRate(30)
			} else {
				bd.before = nil
			}
		}
		if fog {
			drawFogMotes(p, r, tint, float32(bd.drift), bd.smoothBass)
		}
		if moved {
			p.AnimationFrameRate(60)
		}
	})
}

// step moves the drift and the pulse on to now, and reports whether
// either still moves.
func (bd *backdropCache) step(now time.Time, playing bool, lv [player.Bands]float32, live bool) bool {
	dt := now.Sub(bd.last).Seconds()
	if bd.last.IsZero() || dt <= 0 || dt > 0.2 {
		dt = 1.0 / 60
	}
	bd.last = now
	to := 0.0
	if playing {
		to = 1
	}
	// The drift eases in as the music plays, and glides smoothly to a stop.
	bd.speed += (to - bd.speed) * min(1, 3.2*dt)
	if math.Abs(to-bd.speed) < 0.005 {
		bd.speed = to
	}
	bd.drift += bd.speed * dt
	bd.level.step(now, lv, live)
	rawBass := bd.level.group(0, 6)
	rate := 5.0
	if rawBass > bd.smoothBass {
		rate = 14.0
	}
	bd.smoothBass += (rawBass - bd.smoothBass) * min(1, float32(rate*dt))
	if bd.smoothBass < 0.002 && rawBass == 0 {
		bd.smoothBass = 0
	}
	return bd.speed > 0 || bd.level.group(0, 6) > 0.004 || bd.smoothBass > 0.004
}

// drawFogMotes renders crisp native-resolution optical dust bokeh motes drifting
// gracefully over the fog backdrop without low-res shader pixelation.
func drawFogMotes(p *ui.Painter, r ui.Rect, tint ui.Color, drift, bass float32) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	moteTint := white.Mix(tint, 0.28)
	const motes = 20
	for i := range motes {
		fi := float64(i)
		rx := lineRandom(fi, 1.37)
		ry0 := lineRandom(fi, 4.91)
		speed := 0.018 + 0.022*lineRandom(fi, 7.13)
		phase := float64(lineRandom(fi, 9.71)) * 2 * math.Pi
		sz := 2.4 + 3.2*lineRandom(fi, 2.83) + 1.8*bass

		xFrac := rx + 0.018*float32(math.Sin(float64(drift)*0.55+phase))
		yFrac := float32(math.Mod(float64(ry0)-float64(drift*speed)+100.0, 1.0))

		// Fade softly near top and bottom edges so wrapping is invisible.
		edgeFade := clamp01(min(yFrac*5, (1-yFrac)*5))
		twinkle := 0.35 + 0.65*float32(0.5+0.5*math.Sin(float64(drift)*(1.4+1.6*float64(lineRandom(fi, 5.2)))+phase))
		alpha := (0.20 + 0.28*bass) * edgeFade * twinkle
		if alpha < 0.01 {
			continue
		}
		mx := r.X + xFrac*r.W
		my := r.Y + yFrac*r.H
		p.FillRadialGradient(circle(mx, my, sz), ui.RadialGradient{Stops: []ui.GradientStop{
			{Color: white.Alpha(min(1, alpha*1.35)), At: 0.0},
			{Color: moteTint.Alpha(alpha * 0.55), At: 0.42},
			{Color: moteTint.Alpha(0), At: 1.0},
		}}, sz)
	}
}

// drawBackdrop paints the still backdrop in r.
func drawBackdrop(p *ui.Painter, r ui.Rect, art *artwork, tint ui.Color) {
	top, foot := backdropColors(tint)
	p.FillGradient(r, ui.LinearGradient{Angle: 180, Oklab: true, Stops: []ui.GradientStop{
		{Color: top, At: 0}, {Color: foot, At: 1},
	}}, 0)
	if art != nil && art.backdrop != nil {
		// The cover, blurred, as a faint wash of its own colors.
		p.ImageRegion(art.backdrop, ui.Rect{W: 48, H: 48}, coverRect(r, 48, 48), ui.ImageOptions{Tint: white.Alpha(0.1)})
	}
	// Darker toward the foot, under the controls.
	p.FillGradient(r, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		{Color: ui.RGBA(0, 0, 0, 0), At: 0.55}, {Color: ui.RGBA(0, 0, 0, 0.18), At: 1},
	}}, 0)
}

// coverRect returns where an image of w×h goes to cover r, centered.
func coverRect(r ui.Rect, w, h float32) ui.Rect {
	s := max(r.W/w, r.H/h)
	return ui.Rect{X: r.X + (r.W-w*s)/2, Y: r.Y + (r.H-h*s)/2, W: w * s, H: h * s}
}

// backdropColors returns the top and the foot of the backdrop's gradient
// for a cover of tint: its hue, deep and rich, at the same depth whatever
// the cover, so that white reads over it.
// A gray cover stays gray.
func backdropColors(tint ui.Color) (top, foot ui.Color) {
	h, s, _ := hsv(float64(tint.R)/255, float64(tint.G)/255, float64(tint.B)/255)
	if s > 0.12 {
		s = min(max(s*1.3, 0.45), 0.66)
	}
	return hsvColor(h, s, 0.35), hsvColor(h, min(s*1.05, 0.7), 0.24)
}

// drawFog paints the fog of tint in r at drift seconds, lit by bass.
func drawFog(p *ui.Painter, r ui.Rect, tint ui.Color, drift, bass float32) {
	deep, fog := fogColors(tint)
	fogShader().Draw(p, r, shader.Options{Uniforms: map[string]any{
		"Time": drift, "Bass": min(bass, 1), "Deep": deep, "Fog": fog,
	}})
}

// fogColors returns the deep shade behind the fog and the fog's own for a
// cover of tint: its hue, rich, at the same depths whatever the cover, so
// that white reads over them. A gray cover stays gray.
func fogColors(tint ui.Color) (deep, fog ui.Color) {
	h, s, _ := hsv(float64(tint.R)/255, float64(tint.G)/255, float64(tint.B)/255)
	if s > 0.12 {
		s = min(max(s*1.3, 0.6), 0.85)
	}
	return hsvColor(h, s, 0.3), hsvColor(h, s*0.6, 0.72)
}

// hsvColor is the color of hue h (degrees), saturation s and value v.
func hsvColor(h, s, v float64) ui.Color {
	c := v * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	var r, g, b float64
	switch {
	case h < 60:
		r, g = c, x
	case h < 120:
		r, g = x, c
	case h < 180:
		g, b = c, x
	case h < 240:
		g, b = x, c
	case h < 300:
		r, b = x, c
	default:
		r, b = c, x
	}
	m := v - c
	return ui.RGB(uint8((r+m)*255+0.5), uint8((g+m)*255+0.5), uint8((b+m)*255+0.5))
}

// backdropOver paints the backdrop again over band, a strip of win, the
// box the backdrop fills, as opaque at each height in band as alpha says
// for it, from 0 at its top to 1 at its foot: what moves under the strip
// fades into the backdrop with no edge, the very pixels around it where
// it is opaque.
func (a *app) backdropOver(p *ui.Painter, win, band ui.Rect, alpha func(t float32) float32) {
	bd := &a.backdropCache
	if bd.canvas == nil || win.W <= 0 || win.H <= 0 || band.H <= 0 {
		return
	}
	cw, ch := bd.canvas.Size()
	sx, sy := float32(cw)/win.W, float32(ch)/win.H
	// Its song's fading in over the song before's, as the backdrop.
	before := float32(0)
	if bd.before != nil {
		if k := float32(p.Now().Sub(bd.fadeAt)) / float32(backdropFade); k < 1 {
			before = (1 - k) * (1 - k) * (1 - k)
		}
	}
	const strip = 4
	for y := float32(0); y < band.H; y += strip {
		o := alpha((y + strip/2) / band.H)
		if o <= 0.004 {
			continue
		}
		dst := ui.Rect{X: band.X, Y: band.Y + y, W: band.W, H: min(strip, band.H-y)}
		src := ui.Rect{X: (dst.X - win.X) * sx, Y: (dst.Y - win.Y) * sy, W: dst.W * sx, H: dst.H * sy}
		p.ImageRegion(bd.canvas.Bitmap(), src, dst, ui.ImageOptions{Tint: white.Alpha(o)})
		if before > 0 {
			p.ImageRegion(bd.before.Bitmap(), src, dst, ui.ImageOptions{Tint: white.Alpha(o * before)})
		}
	}
}
