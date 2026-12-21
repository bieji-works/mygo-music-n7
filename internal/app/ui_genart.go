package app

import (
	"hash/fnv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

type posterPalette struct {
	from   ui.Color
	to     ui.Color
	accent ui.Color
	tint   ui.Color
}

var posterPalettes = []posterPalette{
	// Cobalt Indigo
	{ui.Hex("#253b6e"), ui.Hex("#11172a"), ui.Hex("#5c8dff"), ui.RGB(90, 140, 235)},
	// Burnished Amber
	{ui.Hex("#6b441e"), ui.Hex("#211409"), ui.Hex("#f2a649"), ui.RGB(224, 154, 72)},
	// Velvet Crimson
	{ui.Hex("#682032"), ui.Hex("#200a11"), ui.Hex("#e85d75"), ui.RGB(214, 86, 112)},
	// Emerald Pine
	{ui.Hex("#1a4d42"), ui.Hex("#0b1d19"), ui.Hex("#4cc9a4"), ui.RGB(72, 186, 152)},
	// Twilight Violet
	{ui.Hex("#472a6b"), ui.Hex("#170d26"), ui.Hex("#a678f5"), ui.RGB(154, 108, 232)},
	// Teal Abyss
	{ui.Hex("#1d495e"), ui.Hex("#0b1a23"), ui.Hex("#48b8d6"), ui.RGB(74, 174, 204)},
	// Rose Quartz Dusk
	{ui.Hex("#5e2c4e"), ui.Hex("#1d0d19"), ui.Hex("#db7eb8"), ui.RGB(205, 112, 170)},
	// Midnight Copper
	{ui.Hex("#5c3123"), ui.Hex("#1c0d09"), ui.Hex("#e07c58"), ui.RGB(212, 112, 82)},
	// Sapphire Slate
	{ui.Hex("#2b425b"), ui.Hex("#0e151f"), ui.Hex("#6aa8db"), ui.RGB(98, 158, 210)},
	// Plum Wine
	{ui.Hex("#532445"), ui.Hex("#190a16"), ui.Hex("#cc6aa8"), ui.RGB(190, 96, 156)},
	// Ocean Jade
	{ui.Hex("#1f4e52"), ui.Hex("#09191c"), ui.Hex("#52c7b8"), ui.RGB(78, 188, 174)},
	// Warm Terracotta
	{ui.Hex("#663924"), ui.Hex("#1e100a"), ui.Hex("#e88c61"), ui.RGB(218, 128, 92)},
}

var christmasPosterOn bool

// trackPosterPalette selects a deterministic rich palette for tr so songs from
// the same album share a visual identity while distinct tracks stay varied.
func trackPosterPalette(tr *music.Track) posterPalette {
	if tr == nil {
		return posterPalettes[0]
	}
	key := strings.ToLower(strings.TrimSpace(tr.ArtistNames()))
	if alb := strings.TrimSpace(tr.Album.Name); alb != "" && !isGenericAlbumName(alb) {
		key += "\x00" + strings.ToLower(alb)
	} else {
		key += "\x00" + strings.ToLower(strings.TrimSpace(tr.Name))
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	idx := int(h.Sum32()) % len(posterPalettes)
	return posterPalettes[idx]
}

func activePosterPalette(tr *music.Track) posterPalette {
	if !christmasPosterOn {
		return trackPosterPalette(tr)
	}
	if tr == nil {
		return christmasPosterPalettes[0]
	}
	key := strings.ToLower(strings.TrimSpace(tr.ArtistNames()))
	if alb := strings.TrimSpace(tr.Album.Name); alb != "" && !isGenericAlbumName(alb) {
		key += "\x00" + strings.ToLower(alb)
	} else {
		key += "\x00" + strings.ToLower(strings.TrimSpace(tr.Name))
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return christmasPosterPalettes[int(h.Sum32())%len(christmasPosterPalettes)]
}

func truncateRunes(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n >= maxRunes-1 {
			b.WriteRune('…')
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// drawTrackPoster paints a curated gradient poster with subtle concentric vinyl
// arcs, top-right radial glow, and optional crisp title/artist typography for
// tracks missing album artwork.
func drawTrackPoster(p *ui.Painter, r ui.Rect, radius float32, tr *music.Track, showText bool) {
	pal := activePosterPalette(tr)
	p.Clip(r, radius, func() {
		p.FillGradient(r, ui.LinearGradient{
			Angle: 142,
			Oklab: true,
			From:  pal.from,
			To:    pal.to,
		}, 0)

		// Soft accent bloom in top-right quadrant.
		glowR := r.W * 0.85
		gx, gy := r.X+r.W*0.82, r.Y+r.H*0.20
		p.FillRadialGradient(circle(gx, gy, glowR), ui.RadialGradient{Stops: []ui.GradientStop{
			{Color: pal.accent.Alpha(0.32), At: 0.0},
			{Color: pal.accent.Alpha(0.08), At: 0.55},
			{Color: pal.accent.Alpha(0), At: 1.0},
		}}, glowR)

		// Architectural concentric vinyl disc motif centered slightly above middle.
		dcx, dcy := r.X+r.W*0.64, r.Y+r.H*0.36
		for _, factor := range []float32{0.52, 0.36, 0.21} {
			rr := r.W * factor
			p.Stroke(circle(dcx, dcy, rr), white.Alpha(0.09), rr, max(0.75, r.W*0.005))
		}
		hubR := max(2, r.W*0.045)
		p.Fill(circle(dcx, dcy, hubR), white.Alpha(0.14), hubR)

		// Bottom vignette so white title typography stays crisp on any hue.
		if showText {
			p.FillGradient(r, ui.LinearGradient{
				Angle: 180,
				Stops: []ui.GradientStop{
					{Color: black.Alpha(0), At: 0.28},
					{Color: black.Alpha(0.62), At: 1.0},
				},
			}, 0)
		}

		// Studio glass diagonal reflection.
		p.FillGradient(r, ui.LinearGradient{
			Angle: 130,
			Stops: []ui.GradientStop{
				{Color: white.Alpha(0.14), At: 0.0},
				{Color: white.Alpha(0.02), At: 0.36},
				{Color: white.Alpha(0), At: 0.65},
			},
		}, 0)

		if showText && tr != nil && r.W >= 72 {
			pad := max(8, r.W*0.095)
			textW := r.W - 2*pad

			maxTitleRunes := 24
			if r.W >= 180 {
				maxTitleRunes = 36
			}
			title := truncateRunes(tr.Name, maxTitleRunes)
			if title == "" {
				title = truncateRunes(tr.Album.Name, maxTitleRunes)
			}

			sub := strings.TrimSpace(tr.ArtistNames())
			if alb := strings.TrimSpace(tr.Album.Name); alb != "" && r.W >= 180 {
				if sub != "" {
					sub += " · " + alb
				} else {
					sub = alb
				}
			}
			maxSubRunes := 18
			if r.W >= 180 {
				maxSubRunes = 30
			}
			sub = truncateRunes(sub, maxSubRunes)

			titleSz := min(float32(28), max(float32(12.5), r.W*0.142))
			subSz := min(float32(15.5), max(float32(9.5), r.W*0.094))

			var subH float32
			subSpan := ui.Span{Text: sub, Size: subSz, Weight: 600, Color: white.Alpha(0.82)}
			if sub != "" {
				_, subH = p.MeasureText(textW, subSpan)
			}

			var titleH float32
			titleSpan := ui.Span{Text: title, Size: titleSz, Weight: 800, Color: white}
			if title != "" {
				_, titleH = p.MeasureText(textW, titleSpan)
				maxH := r.H * 0.44
				if titleH > maxH {
					title = truncateRunes(title, maxTitleRunes/2+2)
					titleSpan.Text = title
					_, titleH = p.MeasureText(textW, titleSpan)
				}
			}

			gap := max(2, r.W*0.022)
			if sub == "" {
				gap = 0
			}
			bottomY := r.Y + r.H - pad
			if sub != "" {
				p.RichText(r.X+pad, bottomY-subH, textW, subSpan)
			}
			if title != "" {
				p.RichText(r.X+pad, bottomY-subH-gap-titleH, textW, titleSpan)
			}

			// Minimal corner disc indicator in top-left.
			dotR := max(2.2, r.W*0.022)
			p.Fill(circle(r.X+pad+dotR, r.Y+pad+dotR, dotR), pal.accent.Alpha(0.85), dotR)
		}
	})
	p.Stroke(r, white.Alpha(0.14), radius, 0.75)
}

// trackCover renders the track's cover image if available, falling back to a
// deterministic luxury poster card when no artwork exists or loading fails.
func (a *app) trackCover(c *ui.Context, tr *music.Track, px int, size, radius float32, showText bool) ui.Element {
	if tr == nil || tr.Album.ImageURL == "" {
		box := ui.Box(c).Size(size, size).Radius(radius)
		box.Draw(func(p *ui.Painter, r ui.Rect) {
			drawTrackPoster(p, r, radius, tr, showText)
		})
		if tr != nil && tr.Source == local.ID {
			a.maybeAutoMatchLocalCoverTrack(*tr)
		}
		return box
	}
	box := ui.Box(c).Size(size, size).Radius(radius).Border(0.5, a.pal.rim).Center()
	art := a.art.get(sized(tr.Album.ImageURL, px), false)
	bmp := bitmap(art)
	in := artIn(box, bmp)
	if in < 1 {
		box.Draw(func(p *ui.Painter, r ui.Rect) {
			drawTrackPoster(p, r, radius, tr, showText)
		})
	}
	box.Children(func() { artImage(c, bmp, radius, in) })
	return box
}

func cardPosterStyle(kind, title, sub string) (posterPalette, string) {
	switch {
	case kind == "record:week":
		return posterPalette{
			from:   ui.Hex("#7c1d3c"),
			to:     ui.Hex("#130710"),
			accent: ui.Hex("#ff6f59"),
			tint:   ui.RGB(235, 95, 110),
		}, "7D TOP"
	case kind == "record:all":
		return posterPalette{
			from:   ui.Hex("#27356e"),
			to:     ui.Hex("#0a0e1d"),
			accent: ui.Hex("#f3be57"),
			tint:   ui.RGB(220, 175, 85),
		}, "ALL TIME"
	case strings.HasPrefix(kind, "cloud:"):
		return posterPalette{
			from:   ui.Hex("#164b68"),
			to:     ui.Hex("#071520"),
			accent: ui.Hex("#4fd1e8"),
			tint:   ui.RGB(78, 196, 224),
		}, "CLOUD"
	}
	h := fnv.New32a()
	key := strings.ToLower(strings.TrimSpace(kind)) + "\x00" + strings.ToLower(strings.TrimSpace(title)) + "\x00" + strings.ToLower(strings.TrimSpace(sub))
	_, _ = h.Write([]byte(key))
	idx := int(h.Sum32()) % len(posterPalettes)
	return posterPalettes[idx], ""
}

// drawCardPoster paints a bespoke editorial gradient poster for coverless
// navigation links, playlists, albums, and stations.
func drawCardPoster(p *ui.Painter, r ui.Rect, radius float32, kind, title, sub string) {
	pal, badge := cardPosterStyle(kind, title, sub)
	p.Clip(r, radius, func() {
		p.FillGradient(r, ui.LinearGradient{
			Angle: 142,
			Oklab: true,
			From:  pal.from,
			To:    pal.to,
		}, 0)

		glowR := r.W * 0.90
		gx, gy := r.X+r.W*0.80, r.Y+r.H*0.22
		p.FillRadialGradient(circle(gx, gy, glowR), ui.RadialGradient{Stops: []ui.GradientStop{
			{Color: pal.accent.Alpha(0.36), At: 0.0},
			{Color: pal.accent.Alpha(0.09), At: 0.55},
			{Color: pal.accent.Alpha(0), At: 1.0},
		}}, glowR)

		switch {
		case kind == "record:week":
			// Subtle orbital ring behind 5 ascending equalizer chart bars.
			ox, oy := r.X+r.W*0.68, r.Y+r.H*0.36
			for _, factor := range []float32{0.42, 0.27} {
				rr := r.W * factor
				p.Stroke(circle(ox, oy, rr), white.Alpha(0.08), rr, max(0.8, r.W*0.005))
			}
			heights := []float32{0.14, 0.26, 0.19, 0.34, 0.42}
			barW := r.W * 0.068
			gap := r.W * 0.036
			totalW := float32(len(heights))*barW + float32(len(heights)-1)*gap
			startX := r.X + r.W*0.90 - totalW
			baseY := r.Y + r.H*0.60
			for i, hf := range heights {
				bh := r.H * hf
				col := white.Alpha(0.20)
				if i == len(heights)-1 {
					col = pal.accent.Alpha(0.88)
				} else if i == len(heights)-2 {
					col = pal.accent.Alpha(0.55)
				}
				barR := ui.Rect{X: startX + float32(i)*(barW+gap), Y: baseY - bh, W: barW, H: bh}
				p.Fill(barR, col, barW*0.5)
			}

		case kind == "record:all":
			// Concentric champagne vinyl grooves + ascending trophy podium.
			dcx, dcy := r.X+r.W*0.66, r.Y+r.H*0.36
			for i, factor := range []float32{0.46, 0.33, 0.20} {
				rr := r.W * factor
				col := white.Alpha(0.10)
				if i == 1 {
					col = pal.accent.Alpha(0.26)
				}
				p.Stroke(circle(dcx, dcy, rr), col, rr, max(0.85, r.W*0.006))
			}
			hubR := max(3, r.W*0.052)
			p.Fill(circle(dcx, dcy, hubR), pal.accent.Alpha(0.75), hubR)
			podium := []float32{0.15, 0.25, 0.19}
			pw := r.W * 0.095
			pgap := r.W * 0.025
			px0 := r.X + r.W*0.90 - (3*pw + 2*pgap)
			pbase := r.Y + r.H*0.61
			for i, hf := range podium {
				ph := r.H * hf
				col := white.Alpha(0.16)
				if i == 1 {
					col = pal.accent.Alpha(0.68)
				}
				p.Fill(ui.Rect{X: px0 + float32(i)*(pw+pgap), Y: pbase - ph, W: pw, H: ph}, col, pw*0.32)
			}

		case strings.HasPrefix(kind, "cloud:"):
			// Luminous aurora cloud domes over subtle sonic waves.
			cx, cy := r.X+r.W*0.65, r.Y+r.H*0.42
			for _, factor := range []float32{0.44, 0.30} {
				rr := r.W * factor
				p.Stroke(circle(cx, cy, rr), pal.accent.Alpha(0.16), rr, max(0.8, r.W*0.005))
			}
			cMain := r.W * 0.16
			cLeft := r.W * 0.115
			cRight := r.W * 0.105
			p.Fill(circle(cx-r.W*0.11, cy+r.H*0.03, cLeft), white.Alpha(0.22), cLeft)
			p.Fill(circle(cx+r.W*0.12, cy+r.H*0.04, cRight), white.Alpha(0.22), cRight)
			p.Fill(circle(cx-r.W*0.01, cy-r.H*0.04, cMain), pal.accent.Alpha(0.42), cMain)
			pillW, pillH := r.W*0.44, r.H*0.16
			p.Fill(ui.Rect{X: cx - pillW*0.5, Y: cy - pillH*0.10, W: pillW, H: pillH}, white.Alpha(0.24), pillH*0.5)

		default:
			dcx, dcy := r.X+r.W*0.64, r.Y+r.H*0.36
			for _, factor := range []float32{0.52, 0.36, 0.21} {
				rr := r.W * factor
				p.Stroke(circle(dcx, dcy, rr), white.Alpha(0.09), rr, max(0.75, r.W*0.005))
			}
			hubR := max(2, r.W*0.045)
			p.Fill(circle(dcx, dcy, hubR), white.Alpha(0.14), hubR)
		}

		// Bottom vignette keeps display typography legible on every palette.
		p.FillGradient(r, ui.LinearGradient{
			Angle: 180,
			Stops: []ui.GradientStop{
				{Color: black.Alpha(0), At: 0.36},
				{Color: black.Alpha(0.56), At: 1.0},
			},
		}, 0)

		// Studio glass sheen along the upper-left corner.
		p.FillGradient(r, ui.LinearGradient{
			Angle: 130,
			Stops: []ui.GradientStop{
				{Color: white.Alpha(0.15), At: 0.0},
				{Color: white.Alpha(0.02), At: 0.36},
				{Color: white.Alpha(0), At: 0.65},
			},
		}, 0)

		if r.W >= 72 {
			pad := max(10, r.W*0.095)
			textW := r.W - 2*pad

			if badge != "" {
				badgeSz := min(float32(11.5), max(float32(8.5), r.W*0.056))
				badgeSpan := ui.Span{Text: badge, Size: badgeSz, Weight: 700, Color: white.Alpha(0.95)}
				bw, bh := p.MeasureText(textW, badgeSpan)
				px, py := max(6, r.W*0.045), max(3, r.H*0.024)
				pillR := ui.Rect{X: r.X + pad, Y: r.Y + pad, W: bw + 2*px, H: bh + 2*py}
				p.Fill(pillR, white.Alpha(0.13), pillR.H*0.5)
				p.Stroke(pillR, pal.accent.Alpha(0.65), pillR.H*0.5, 0.85)
				p.RichText(pillR.X+px, pillR.Y+py, bw+2, badgeSpan)
			} else {
				dotR := max(2.2, r.W*0.022)
				p.Fill(circle(r.X+pad+dotR, r.Y+pad+dotR, dotR), pal.accent.Alpha(0.85), dotR)
			}

			maxTitleRunes := 18
			if r.W >= 180 {
				maxTitleRunes = 24
			}
			displayTitle := truncateRunes(title, maxTitleRunes)
			displaySub := truncateRunes(sub, 20)

			titleSz := min(float32(23), max(float32(13), r.W*0.118))
			subSz := min(float32(13.5), max(float32(9.5), r.W*0.078))

			var subH float32
			subSpan := ui.Span{Text: displaySub, Size: subSz, Weight: 500, Color: white.Alpha(0.78)}
			if displaySub != "" {
				_, subH = p.MeasureText(textW, subSpan)
			}
			var titleH float32
			titleSpan := ui.Span{Text: displayTitle, Size: titleSz, Weight: 700, Color: white.Alpha(0.96)}
			if displayTitle != "" {
				_, titleH = p.MeasureText(textW, titleSpan)
				if titleH > r.H*0.38 {
					titleSpan.Text = truncateRunes(displayTitle, maxTitleRunes/2+2)
					_, titleH = p.MeasureText(textW, titleSpan)
				}
			}

			gap := max(2, r.W*0.02)
			if displaySub == "" {
				gap = 0
			}
			bottomY := r.Y + r.H - pad
			if displaySub != "" {
				p.RichText(r.X+pad, bottomY-subH, textW, subSpan)
			}
			if displayTitle != "" {
				p.RichText(r.X+pad, bottomY-subH-gap-titleH, textW, titleSpan)
			}
		}
	})
	p.Stroke(r, white.Alpha(0.14), radius, 0.75)
}
