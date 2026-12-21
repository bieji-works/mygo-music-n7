package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

var localCoverHTTPClient = &http.Client{Timeout: 8 * time.Second}

var reGenericTitle = regexp.MustCompile(`(?i)^(?:track|pista|audio|song|disc|cd)\s*\d+$|^\d{1,3}$`)

func isGenericTrackTitle(s string) bool {
	return reGenericTitle.MatchString(strings.TrimSpace(s))
}

var genericAlbumNames = map[string]bool{
	"unknown": true, "unknown album": true, "single": true, "singles": true,
	"demo": true, "various": true, "various artists": true, "collection": true,
	"best": true, "greatest hits": true, "music": true, "download": true,
	"\u7cbe\u9009": true, "\u7cbe\u9009\u96c6": true, "\u5408\u96c6": true, "\u5355\u66f2": true, "\u8f66\u8f7d": true,
	"\u8f66\u8f7d\u97f3\u4e50": true, "\u6296\u97f3": true, "\u6296\u97f3\u70ed\u6b4c": true, "\u65e0\u635f": true, "\u672a\u77e5\u4e13\u8f91": true,
	"\u672a\u77e5": true, "\u672c\u5730\u97f3\u4e50": true, "\u4e0b\u8f7d": true, "\u7f51\u7edc\u6b4c\u66f2": true, "\u6d41\u884c": true,
}

func isGenericAlbumName(s string) bool {
	clean := strings.ToLower(strings.TrimSpace(s))
	if clean == "" || isGenericTrackTitle(clean) {
		return true
	}
	return genericAlbumNames[clean]
}

var versionTags = []string{"dj", "remix", "live", "\u4f34\u594f", "instrumental", "karaoke", "\u7eaf\u97f3\u4e50", "\u7ffb\u5531"}

func versionMismatchPenalty(want, cand string) int {
	lw, lc := strings.ToLower(want), strings.ToLower(cand)
	for _, tag := range versionTags {
		if strings.Contains(lc, tag) && !strings.Contains(lw, tag) {
			return 3
		}
	}
	return 0
}

func coverDedupeKey(tr music.Track) string {
	if tr.Album.ID != "" {
		return "album:" + tr.Album.ID
	}
	return "track:" + tr.ID
}

func (a *app) maybeAutoMatchLocalCover() {
	tr := a.pl.Current()
	if tr == nil {
		return
	}
	a.maybeAutoMatchLocalCoverTrack(*tr)
}

func (a *app) maybeAutoMatchLocalCoverTrack(tr music.Track) {
	if a.local == nil || !a.settings.localAutoCoversEnabled() || tr.Source != local.ID || tr.Album.ImageURL != "" {
		return
	}
	key := coverDedupeKey(tr)
	if a.localCoversTried != nil {
		if until, ok := a.localCoversTried[key]; ok && localMatchNow().Before(until) {
			return
		}
	}
	if a.localCoversBusy != nil && a.localCoversBusy[key] {
		return
	}
	a.matchLocalCover(tr, false)
}

func (a *app) matchLocalCover(tr music.Track, manual bool) {
	if a.local == nil || tr.Source != local.ID {
		return
	}
	key := coverDedupeKey(tr)
	if manual && a.localCoversTried != nil {
		delete(a.localCoversTried, key)
	}
	if a.localCoversBusy == nil {
		a.localCoversBusy = map[string]bool{}
	}
	if a.localCoversBusy[key] {
		if manual {
			a.toast = T("Matching cover for this local song…")
		}
		return
	}

	acquired := false
	if !manual {
		if a.localCoverSem == nil {
			a.localCoverSem = make(chan struct{}, 2)
		}
		select {
		case a.localCoverSem <- struct{}{}:
			acquired = true
		default:
			return
		}
		if a.localCoversTried == nil {
			a.localCoversTried = map[string]time.Time{}
		}
		a.localCoversTried[key] = localMatchNow().Add(localMatchErrorCooldown)
		trimCache(a.localCoversTried, localMatchTriedLimit, key)
	}

	a.localCoversBusy[key] = true
	if manual {
		a.toast = T("Matching cover for this local song…")
	}

	var plugins []music.Source
	for _, lib := range a.libs {
		if lib.id != local.ID && lib.src != nil && lib.can("search") {
			plugins = append(plugins, lib.src)
		}
	}

	go func() {
		if acquired {
			defer func() { <-a.localCoverSem }()
		}
		data, hadNetErr, err := fetchMatchedCoverBytesStatus(tr, plugins)
		var imageURL string
		var updatedIDs []string
		if err == nil && len(data) > 0 {
			imageURL, updatedIDs, err = a.local.SaveCover(tr.ID, data)
		}
		a.post(func() {
			delete(a.localCoversBusy, key)
			if err != nil {
				if a.localCoversTried == nil {
					a.localCoversTried = map[string]time.Time{}
				}
				a.localCoversTried[key] = localMatchNow().Add(localMatchErrorCooldown)
				trimCache(a.localCoversTried, localMatchTriedLimit, key)
				if manual {
					a.toast = Tf("Cover matching failed: %s", err.Error())
				}
				return
			}
			if imageURL == "" {
				if a.localCoversTried == nil {
					a.localCoversTried = map[string]time.Time{}
				}
				cd := localMatchNoResultCooldown
				if hadNetErr {
					cd = localMatchErrorCooldown
				}
				a.localCoversTried[key] = localMatchNow().Add(cd)
				trimCache(a.localCoversTried, localMatchTriedLimit, key)
				if manual {
					a.toast = T("No cover found for this local song")
				}
				return
			}
			if a.localCoversTried != nil {
				delete(a.localCoversTried, key)
			}
			if a.pl != nil {
				a.pl.UpdateTrackImage(local.ID, updatedIDs, imageURL)
			}
			a.updateLocalTrackImageInUI(updatedIDs, imageURL)
			if manual {
				a.toast = T("Cover saved for this local song")
			}
		})
	}()
}

func fetchMatchedCoverBytesStatus(tr music.Track, plugins []music.Source) ([]byte, bool, error) {
	imgURL, hadNetErr := matchOnlineCoverResult(tr, plugins)
	if imgURL == "" {
		return nil, hadNetErr, nil
	}
	b, err := music.Fetch(music.SizedImage(imgURL, 600))
	return b, hadNetErr, err
}

func matchOnlineCoverURL(tr music.Track, plugins []music.Source) string {
	u, _ := matchOnlineCoverResult(tr, plugins)
	return u
}

func matchOnlineCoverResult(tr music.Track, plugins []music.Source) (string, bool) {
	title, artist := cleanLocalQuery(tr.Name, tr.ArtistNames())
	album := strings.TrimSpace(tr.Album.Name)
	hadNetErr := false

	// Priority 1: enabled online music plugins.
	if album != "" && !isGenericAlbumName(album) {
		var albumQueries []string
		if artist != "" {
			albumQueries = appendUniqueQuery(albumQueries, artist+" "+album)
		}
		albumQueries = appendUniqueQuery(albumQueries, album)
		for _, q := range albumQueries {
			for _, src := range plugins {
				if !src.Can("album") && !src.Can("search") {
					continue
				}
				res, err := src.Search(q, music.SearchAlbums, 0)
				if err != nil {
					hadNetErr = true
					continue
				}
				if res != nil && len(res.Albums) > 0 {
					if u := pickBestAlbumImage(res.Albums, album, artist); u != "" {
						return u, false
					}
				}
			}
		}
	}

	if !isGenericTrackTitle(title) && title != "" {
		var trackQueries []string
		trackQueries = appendUniqueQuery(trackQueries, buildLocalSearchQuery(title, artist))
		if artist != "" {
			trackQueries = appendUniqueQuery(trackQueries, title)
		}
		for _, q := range trackQueries {
			for _, src := range plugins {
				res, err := src.Search(q, music.SearchTracks, 0)
				if err != nil {
					hadNetErr = true
					continue
				}
				if res != nil && len(res.Tracks) > 0 {
					if u := pickBestTrackImage(res.Tracks, title, artist, album); u != "" {
						return u, false
					}
				}
			}
		}
	}

	// Priority 2: free public iTunes album/song search (HK then US).
	if u, ierr := fetchITunesCoverURLStatus(title, artist, album); u != "" {
		return u, false
	} else if ierr {
		hadNetErr = true
	}
	return "", hadNetErr
}

func pickBestAlbumImage(albums []music.Album, wantAlbum, wantArtist string) string {
	if isGenericAlbumName(wantAlbum) {
		return ""
	}
	la, lr := strings.ToLower(wantAlbum), strings.ToLower(wantArtist)
	bestScore := 0
	bestURL := ""
	for i := range albums {
		al := &albums[i]
		if strings.TrimSpace(al.ImageURL) == "" {
			continue
		}
		ca := strings.ToLower(al.Name)
		cr := strings.ToLower(artistNames(al.Artists))
		score := 0
		albumMatched := false
		if ca == la {
			score += 4
			albumMatched = true
		} else if la != "" && (strings.Contains(ca, la) || strings.Contains(la, ca)) {
			score += 2
			albumMatched = true
		}
		if !albumMatched {
			continue
		}
		if lr != "" && (cr == lr || strings.Contains(cr, lr) || strings.Contains(lr, cr)) {
			score += 3
		}
		if score > bestScore && (score >= 4 || (lr == "" && ca == la)) {
			bestScore = score
			bestURL = al.ImageURL
		}
	}
	return bestURL
}

func pickBestTrackImage(tracks []music.Track, wantTitle, wantArtist, wantAlbum string) string {
	lt, lr, la := strings.ToLower(wantTitle), strings.ToLower(wantArtist), strings.ToLower(wantAlbum)
	genericAlb := isGenericAlbumName(wantAlbum)
	bestScore := 0
	bestURL := ""
	for i := range tracks {
		cand := &tracks[i]
		if strings.TrimSpace(cand.Album.ImageURL) == "" {
			continue
		}
		ct := strings.ToLower(cand.Name)
		cr := strings.ToLower(cand.ArtistNames())
		ca := strings.ToLower(cand.Album.Name)
		score := 0
		titleMatched := false
		if ct == lt {
			score += 4
			titleMatched = true
		} else if lt != "" && (strings.Contains(ct, lt) || strings.Contains(lt, ct)) {
			score += 2
			titleMatched = true
		}
		if lr != "" && (cr == lr || strings.Contains(cr, lr) || strings.Contains(lr, cr)) {
			score += 3
		}
		if !genericAlb && la != "" && (ca == la || strings.Contains(ca, la) || strings.Contains(la, ca)) {
			score += 2
		}
		score -= versionMismatchPenalty(wantTitle, cand.Name)
		if !titleMatched && !(lr != "" && !genericAlb && score >= 5) {
			continue
		}
		if score > bestScore && (score >= 4 || (lr == "" && ct == lt)) {
			bestScore = score
			bestURL = cand.Album.ImageURL
		}
	}
	return bestURL
}

func upgradeITunesArtwork(raw string) string {
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "100x100bb") {
		return strings.ReplaceAll(raw, "100x100bb", "600x600bb")
	}
	return raw
}

func fetchITunesCoverURLStatus(title, artist, album string) (string, bool) {
	hadNetErr := false
	query := func(term, entity, country string) string {
		params := url.Values{
			"term":    {term},
			"media":   {"music"},
			"entity":  {entity},
			"country": {country},
			"limit":   {"5"},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://itunes.apple.com/search?"+params.Encode(), nil)
		if err != nil {
			return ""
		}
		req.Header.Set("User-Agent", "MyGoMusic-Car/1.0")
		resp, err := localCoverHTTPClient.Do(req)
		if err != nil {
			hadNetErr = true
			return ""
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			hadNetErr = true
			return ""
		}
		var out struct {
			Results []struct {
				ArtistName     string `json:"artistName"`
				CollectionName string `json:"collectionName"`
				TrackName      string `json:"trackName"`
				ArtworkURL100  string `json:"artworkUrl100"`
			} `json:"results"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out) != nil {
			return ""
		}
		la, lr, lt := strings.ToLower(album), strings.ToLower(artist), strings.ToLower(title)
		genericAlb := isGenericAlbumName(album)
		bestScore := 0
		bestURL := ""
		for _, r := range out.Results {
			if r.ArtworkURL100 == "" {
				continue
			}
			ca, cr, ct := strings.ToLower(r.CollectionName), strings.ToLower(r.ArtistName), strings.ToLower(r.TrackName)
			score := 0
			matchedName := false
			if !genericAlb && la != "" && (ca == la || strings.Contains(ca, la) || strings.Contains(la, ca)) {
				score += 3
				matchedName = true
			}
			if lt != "" && !isGenericTrackTitle(title) && (ct == lt || strings.Contains(ct, lt) || strings.Contains(lt, ct)) {
				score += 3
				matchedName = true
			}
			if !matchedName {
				continue
			}
			if lr != "" && (cr == lr || strings.Contains(cr, lr) || strings.Contains(lr, cr)) {
				score += 3
			}
			score -= versionMismatchPenalty(title, r.TrackName)
			if score > bestScore && score >= 4 {
				bestScore = score
				bestURL = upgradeITunesArtwork(r.ArtworkURL100)
			}
		}
		return bestURL
	}

	if album != "" && !isGenericAlbumName(album) {
		term := album
		if artist != "" {
			term = artist + " " + album
		}
		for _, country := range []string{"HK", "US"} {
			if u := query(term, "album", country); u != "" {
				return u, false
			}
		}
	}
	if !isGenericTrackTitle(title) && title != "" {
		term := buildLocalSearchQuery(title, artist)
		for _, country := range []string{"HK", "US"} {
			if u := query(term, "song", country); u != "" {
				return u, false
			}
		}
	}
	return "", hadNetErr
}

func updateTrackSliceImage(tracks []music.Track, ids map[string]bool, imageURL string) {
	for i := range tracks {
		if tracks[i].Source == local.ID && ids[tracks[i].ID] {
			tracks[i].Album.ImageURL = imageURL
		}
	}
}

func (a *app) updateLocalTrackImageInUI(updatedIDs []string, imageURL string) {
	if imageURL == "" || len(updatedIDs) == 0 {
		return
	}
	ids := make(map[string]bool, len(updatedIDs))
	for _, id := range updatedIDs {
		ids[id] = true
	}
	if lib := a.libOf(local.ID); lib != nil {
		if lib.home != nil {
			for i := range lib.home.Sections {
				updateTrackSliceImage(lib.home.Sections[i].Tracks, ids, imageURL)
			}
		}
		updateTrackSliceImage(lib.recent, ids, imageURL)
		updateTrackSliceImage(lib.likedList, ids, imageURL)
		for _, d := range lib.browses {
			if d != nil && d.page != nil {
				for i := range d.page.Sections {
					updateTrackSliceImage(d.page.Sections[i].Tracks, ids, imageURL)
				}
			}
		}
		for _, pl := range lib.playlists {
			if pl != nil {
				updateTrackSliceImage(pl.Tracks, ids, imageURL)
				if pl.ImageURL == "" && len(pl.Tracks) > 0 && pl.Tracks[0].Album.ImageURL != "" {
					pl.ImageURL = pl.Tracks[0].Album.ImageURL
				}
			}
		}
		for _, d := range lib.albums {
			if d != nil && d.album != nil {
				updateTrackSliceImage(d.album.Tracks, ids, imageURL)
				if d.album.Album.ImageURL == "" && len(d.album.Tracks) > 0 && d.album.Tracks[0].Album.ImageURL != "" {
					d.album.Album.ImageURL = d.album.Tracks[0].Album.ImageURL
				}
			}
		}
		for _, d := range lib.artists {
			if d != nil && d.page != nil {
				updateTrackSliceImage(d.page.Tracks, ids, imageURL)
				if d.page.Artist.ImageURL == "" {
					d.page.Artist.ImageURL = imageURL
				}
			}
		}
		for _, d := range lib.searches {
			if d != nil {
				updateTrackSliceImage(d.res.Tracks, ids, imageURL)
			}
		}
	}
	a.redraw()
}
