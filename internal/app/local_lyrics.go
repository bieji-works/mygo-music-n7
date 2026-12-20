package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"mygo-music/internal/local"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

type localLyricsProviderSpec struct {
	id           string
	label        string
	defaultBase  string
	defaultModel string
	supportsASR  bool
}

var localLyricsProviders = []localLyricsProviderSpec{
	{id: "", label: N("Online Matching Only (Free)")},
	{id: "siliconflow", label: N("SiliconFlow (SenseVoiceSmall Free Audio ASR)"), defaultBase: "https://api.siliconflow.cn/v1", defaultModel: "FunAudioLLM/SenseVoiceSmall", supportsASR: true},
	{id: "deepseek", label: N("DeepSeek (Smart Tag & Lyrics Assist)"), defaultBase: "https://api.deepseek.com/v1", defaultModel: "deepseek-chat", supportsASR: false},
	{id: "doubao", label: N("Doubao / Volcengine Ark"), defaultBase: "https://ark.cn-beijing.volces.com/api/v3", defaultModel: "", supportsASR: true},
	{id: "custom", label: N("Custom Domestic OpenAI-Compatible API"), defaultBase: "", defaultModel: "", supportsASR: true},
}

func providerSpecFor(id string) localLyricsProviderSpec {
	for _, p := range localLyricsProviders {
		if p.id == id {
			return p
		}
	}
	return localLyricsProviders[0]
}

var (
	reTrackPrefix = regexp.MustCompile(`^\s*\d{1,3}[\.\-\s_]+\s*`)
	reBracketTag  = regexp.MustCompile(`(?i)\s*[\(\[\{（【](?:with\s|feat\.?\s|ft\.?\s|prod\.?\s|live|dj|remix|flac|ape|wav|mp3|320k|sq|hq|lossless|hi-res|hires|explicit|ver\.?|version|edit|mix)[^\)\]\}\}）】]*[\)\]\}\}）】]\s*`)
	reFileSuffix  = regexp.MustCompile(`(?i)\.(mp3|flac|wav|ogg|m4a|aac)$`)
)

func cleanLocalQuery(title, artist string) (cleanTitle, cleanArtist string) {
	t := reFileSuffix.ReplaceAllString(strings.TrimSpace(title), "")
	t = reTrackPrefix.ReplaceAllString(t, "")
	t = reBracketTag.ReplaceAllString(t, " ")
	t = strings.Join(strings.Fields(t), " ")
	a := strings.TrimSpace(artist)
	if a == "" {
		for _, sep := range []string{" - ", " \u2014 ", " \u2013 "} {
			if left, right, ok := strings.Cut(t, sep); ok {
				left, right = strings.TrimSpace(left), strings.TrimSpace(right)
				if left != "" && right != "" {
					a, t = left, right
					break
				}
			}
		}
	}
	return strings.TrimSpace(t), strings.TrimSpace(a)
}

func buildLocalSearchQuery(title, artist string) string {
	t, a := cleanLocalQuery(title, artist)
	if a != "" && !strings.Contains(strings.ToLower(t), strings.ToLower(a)) {
		return a + " " + t
	}
	return t
}

const (
	localMatchNoResultCooldown = 6 * time.Hour
	localMatchErrorCooldown    = 45 * time.Second
	localMatchTriedLimit       = 500
)

var (
	localMatchNow         = time.Now
	localLyricsHTTPClient = &http.Client{Timeout: 8 * time.Second}
)

func (a *app) recognizingLocalLyrics(tr *music.Track) bool {
	return tr != nil && tr.Source == local.ID && a.localLyricsBusy != nil && a.localLyricsBusy[tr.ID]
}

func lyricsNeedTranslation(lines []lyrics.Line) bool {
	if len(lines) < 3 {
		return false
	}
	nonCredit := 0
	hanLines := 0
	for _, l := range lines {
		if l.Translation != "" {
			return false
		}
		if lyrics.IsCredit(l.Text) {
			continue
		}
		nonCredit++
		for _, r := range l.Text {
			if unicode.In(r, unicode.Han) {
				hanLines++
				break
			}
		}
	}
	if nonCredit < 3 {
		return false
	}
	// Japanese lyrics mix kanji with kana, so always treat them as foreign.
	if lyrics.Lang(lines) == "ja" {
		return true
	}
	return hanLines*3 < nonCredit
}

func (a *app) maybeAutoRecognizeLocalLyrics() {
	if a.local == nil || !a.settings.localAutoLyricsEnabled() {
		return
	}
	tr := a.pl.Current()
	if tr == nil || tr.Source != local.ID {
		return
	}
	if a.localLyricsTried != nil {
		if until, ok := a.localLyricsTried[tr.ID]; ok && localMatchNow().Before(until) {
			return
		}
	}
	if existing, err := a.local.Lyrics(tr.ID); err == nil && existing != nil {
		parsed := lyrics.FromSource(existing)
		if !lyrics.IsPlaceholder(parsed) && !lyricsNeedTranslation(parsed) {
			return
		}
	}
	a.recognizeLocalLyrics(*tr, false)
}

func (a *app) recognizeLocalLyrics(tr music.Track, manual bool) {
	if a.local == nil || tr.Source != local.ID {
		return
	}
	if manual && a.localLyricsTried != nil {
		delete(a.localLyricsTried, tr.ID)
	}
	if a.localLyricsBusy == nil {
		a.localLyricsBusy = map[string]bool{}
	}
	if a.localLyricsBusy[tr.ID] {
		if manual {
			a.toast = T("Recognizing lyrics for this local song…")
		}
		return
	}
	a.localLyricsBusy[tr.ID] = true
	if !manual {
		if a.localLyricsTried == nil {
			a.localLyricsTried = map[string]time.Time{}
		}
		// Tentatively set short cooldown until the async lookup completes.
		a.localLyricsTried[tr.ID] = localMatchNow().Add(localMatchErrorCooldown)
		trimCache(a.localLyricsTried, localMatchTriedLimit, tr.ID)
	}
	if manual {
		a.toast = T("Recognizing lyrics for this local song…")
	}
	a.redraw()

	var plugins []music.Source
	for _, lib := range a.libs {
		if lib.id != local.ID && lib.src != nil && lib.can("search") && lib.can("lyrics") {
			plugins = append(plugins, lib.src)
		}
	}
	cfg := a.settings
	trackPath := a.local.TrackPath(tr.ID)

	go func() {
		existingLrc := ""
		existingHadLyrics := false
		if !manual {
			if ex, exErr := a.local.Lyrics(tr.ID); exErr == nil && ex != nil {
				exParsed := lyrics.FromSource(ex)
				if !lyrics.IsPlaceholder(exParsed) {
					existingLrc = ex.LRC
					existingHadLyrics = true
				}
			}
		}
		lrc, trc, hadNetErr, err := runLocalLyricsPipelineFull(tr, trackPath, plugins, cfg)
		var parsed []lyrics.Line
		if err == nil && lrc != "" && !lyrics.IsPlaceholderLRC(lrc) {
			// When backfilling translation for a song that already has local lyrics,
			// don't overwrite the user's existing LRC if online gave no translation.
			if existingHadLyrics && trc == "" {
				lrc = ""
			} else {
				parsed = lyrics.FromSource(&music.Lyrics{LRC: lrc, Translation: trc})
				if !lyrics.IsPlaceholder(parsed) {
					if existingHadLyrics && existingLrc != "" && trc != "" {
						// Preserve the existing local LRC and only attach the fetched translation.
						if exParsed := lyrics.FromSource(&music.Lyrics{LRC: existingLrc, Translation: trc}); !lyrics.IsPlaceholder(exParsed) {
							parsed = exParsed
							lrc = existingLrc
						}
					}
					err = a.local.SaveLyricsWithTranslation(tr.ID, lrc, trc)
				} else {
					parsed = nil
					err = fmt.Errorf("no timed lines generated")
				}
			}
		} else if err == nil && lrc != "" {
			err = fmt.Errorf("no timed lines generated")
		}
		a.post(func() {
			delete(a.localLyricsBusy, tr.ID)
			if err != nil {
				if a.localLyricsTried == nil {
					a.localLyricsTried = map[string]time.Time{}
				}
				a.localLyricsTried[tr.ID] = localMatchNow().Add(localMatchErrorCooldown)
				trimCache(a.localLyricsTried, localMatchTriedLimit, tr.ID)
				if manual {
					a.toast = Tf("Lyrics recognition failed: %s", err.Error())
				}
				return
			}
			if len(parsed) == 0 {
				if a.localLyricsTried == nil {
					a.localLyricsTried = map[string]time.Time{}
				}
				cd := localMatchNoResultCooldown
				if hadNetErr {
					cd = localMatchErrorCooldown
				}
				a.localLyricsTried[tr.ID] = localMatchNow().Add(cd)
				trimCache(a.localLyricsTried, localMatchTriedLimit, tr.ID)
				if manual {
					a.toast = T("No lyrics found for this local song")
				}
				return
			}
			if a.localLyricsTried != nil {
				delete(a.localLyricsTried, tr.ID)
			}
			a.pl.ApplyLyrics(tr, parsed)
			a.toast = T("Lyrics saved for this local song")
		})
	}()
}

func sourceLyricsToLRC(l *music.Lyrics) string {
	lrc, _ := sourceLyricsPair(l)
	return lrc
}

func sourceLyricsPair(l *music.Lyrics) (lrc, trc string) {
	if l == nil {
		return "", ""
	}
	parsed := lyrics.FromSource(l)
	if lyrics.IsPlaceholder(parsed) {
		return "", ""
	}
	if strings.TrimSpace(l.LRC) != "" && !lyrics.IsPlaceholderLRC(l.LRC) {
		lrc = strings.TrimSpace(l.LRC)
	} else {
		var b strings.Builder
		for _, line := range parsed {
			txt := strings.TrimSpace(line.Text)
			if txt == "" {
				continue
			}
			b.WriteString(formatLRCTime(line.At.Seconds()))
			b.WriteString(txt)
			b.WriteByte('\n')
		}
		lrc = strings.TrimSpace(b.String())
	}
	if strings.TrimSpace(l.Translation) != "" {
		trc = strings.TrimSpace(l.Translation)
	} else {
		var tb strings.Builder
		for _, line := range parsed {
			tr := strings.TrimSpace(line.Translation)
			if tr == "" {
				continue
			}
			tb.WriteString(formatLRCTime(line.At.Seconds()))
			tb.WriteString(tr)
			tb.WriteByte('\n')
		}
		trc = strings.TrimSpace(tb.String())
	}
	return lrc, trc
}

func runLocalLyricsPipeline(tr music.Track, trackPath string, plugins []music.Source, cfg settings) (string, error) {
	lrc, _, _, err := runLocalLyricsPipelineFull(tr, trackPath, plugins, cfg)
	return lrc, err
}

func runLocalLyricsPipelineWithStatus(tr music.Track, trackPath string, plugins []music.Source, cfg settings) (string, bool, error) {
	lrc, _, netErr, err := runLocalLyricsPipelineFull(tr, trackPath, plugins, cfg)
	return lrc, netErr, err
}

func runLocalLyricsPipelineFull(tr music.Track, trackPath string, plugins []music.Source, cfg settings) (string, string, bool, error) {
	title, artist := cleanLocalQuery(tr.Name, tr.ArtistNames())
	query := buildLocalSearchQuery(title, artist)

	// Tier 1: match synced lyrics from enabled online plugins, built-in Kugou public lyrics, or LRCLIB.
	lrc, trc, netErr := matchOnlineLyricsFull(query, title, artist, tr.Length(), plugins)
	if lrc != "" && !lyrics.IsPlaceholderLRC(lrc) {
		return lrc, trc, false, nil
	}

	// Optional domestic LLM tag cleanup when filename tags were too noisy.
	spec := providerSpecFor(cfg.LocalLyricsProvider)
	baseURL := strings.TrimSpace(cfg.LocalLyricsBaseURL)
	if baseURL == "" {
		baseURL = spec.defaultBase
	}
	model := strings.TrimSpace(cfg.LocalLyricsModel)
	if model == "" {
		model = spec.defaultModel
	}
	apiKey := strings.TrimSpace(cfg.LocalLyricsAPIKey)

	if apiKey != "" && baseURL != "" && (cfg.LocalLyricsProvider == "deepseek" || cfg.LocalLyricsProvider == "doubao" || cfg.LocalLyricsProvider == "custom") {
		if nt, na := normalizeMetaWithLLM(baseURL, apiKey, model, tr.Name, tr.ArtistNames()); nt != "" {
			nq := buildLocalSearchQuery(nt, na)
			if nlrc, ntrc, nerr := matchOnlineLyricsFull(nq, nt, na, tr.Length(), plugins); nlrc != "" && !lyrics.IsPlaceholderLRC(nlrc) {
				return nlrc, ntrc, false, nil
			} else if nerr {
				netErr = true
			}
		}
	}

	// Tier 2: domestic AI audio speech-to-lyrics recognition on the local audio file.
	if apiKey != "" && baseURL != "" && spec.supportsASR && trackPath != "" {
		if model == "" {
			model = "FunAudioLLM/SenseVoiceSmall"
		}
		lrc, err := transcribeAudioToLRC(baseURL, apiKey, model, trackPath, tr.Length(), title, artist)
		if err != nil {
			return "", "", true, err
		}
		if lrc != "" && !lyrics.IsPlaceholderLRC(lrc) {
			return lrc, "", false, nil
		}
	}
	return "", "", netErr, nil
}

func appendUniqueQuery(list []string, q string) []string {
	q = strings.TrimSpace(q)
	if q == "" {
		return list
	}
	for _, existing := range list {
		if strings.EqualFold(existing, q) {
			return list
		}
	}
	return append(list, q)
}

func matchOnlineLyrics(query, title, artist string, dur time.Duration, plugins []music.Source) string {
	lrc, _ := matchOnlineLyricsWithStatus(query, title, artist, dur, plugins)
	return lrc
}

func matchOnlineLyricsWithStatus(query, title, artist string, dur time.Duration, plugins []music.Source) (string, bool) {
	lrc, _, netErr := matchOnlineLyricsFull(query, title, artist, dur, plugins)
	return lrc, netErr
}

func matchOnlineLyricsFull(query, title, artist string, dur time.Duration, plugins []music.Source) (string, string, bool) {
	var queries []string
	queries = appendUniqueQuery(queries, query)
	if artist != "" && title != "" {
		queries = appendUniqueQuery(queries, title)
	}
	if len(queries) == 0 {
		return "", "", false
	}
	netErr := false
	bestLRC, bestTRC := "", ""
	for _, q := range queries {
		for _, src := range plugins {
			res, err := src.Search(q, music.SearchTracks, 0)
			if err != nil {
				netErr = true
				continue
			}
			if res == nil || len(res.Tracks) == 0 {
				continue
			}
			for _, cand := range rankMatchedTracks(res.Tracks, title, artist, dur) {
				l, err := src.Lyrics(cand.ID)
				if err != nil {
					netErr = true
					continue
				}
				if lrc, trc := sourceLyricsPair(l); lrc != "" {
					if trc != "" {
						return lrc, trc, false
					}
					if bestLRC == "" {
						bestLRC, bestTRC = lrc, trc
					}
				}
			}
		}
	}
	if bestLRC != "" {
		return bestLRC, bestTRC, false
	}
	if lrc, kerr := fetchKugouPublicLyricsStatus(title, artist, dur); lrc != "" {
		return lrc, "", false
	} else if kerr {
		netErr = true
	}
	for _, q := range queries {
		if lrc, lerr := fetchLRCLIBStatus(q, title, artist, dur); lrc != "" && !lyrics.IsPlaceholderLRC(lrc) {
			return lrc, "", false
		} else if lerr {
			netErr = true
		}
	}
	return "", "", netErr
}

func rankMatchedTracks(tracks []music.Track, title, artist string, dur time.Duration) []*music.Track {
	lt, la := strings.ToLower(title), strings.ToLower(artist)
	type scored struct {
		tr    *music.Track
		score int
	}
	var cands []scored
	for i := range tracks {
		cand := &tracks[i]
		ct := strings.ToLower(cand.Name)
		ca := strings.ToLower(cand.ArtistNames())
		score := 0
		if lt != "" && ct == lt {
			score += 4
		} else if lt != "" && (strings.Contains(ct, lt) || strings.Contains(lt, ct)) {
			score += 2
		}
		if la != "" && (ca == la || strings.Contains(ca, la) || strings.Contains(la, ca)) {
			score += 3
		}
		if dur > 0 && cand.Duration > 0 {
			diff := dur - cand.Length()
			if diff < 0 {
				diff = -diff
			}
			if diff <= 8*time.Second {
				score += 2
			} else if diff > 25*time.Second {
				score -= 3
			}
		}
		if score >= 2 {
			cands = append(cands, scored{tr: cand, score: score})
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].score > cands[j].score })
	var out []*music.Track
	for i := 0; i < len(cands) && i < 3; i++ {
		out = append(out, cands[i].tr)
	}
	if len(out) == 0 && len(tracks) > 0 {
		out = append(out, &tracks[0])
	}
	return out
}

func fetchKugouPublicLyrics(title, artist string, dur time.Duration) string {
	lrc, _ := fetchKugouPublicLyricsStatus(title, artist, dur)
	return lrc
}

func fetchKugouPublicLyricsStatus(title, artist string, dur time.Duration) (string, bool) {
	var keywords []string
	if artist != "" && title != "" {
		keywords = appendUniqueQuery(keywords, artist+"-"+title)
	}
	keywords = appendUniqueQuery(keywords, title)
	if len(keywords) == 0 {
		return "", false
	}
	lt, la := strings.ToLower(title), strings.ToLower(artist)
	netErr := false

	for _, kw := range keywords {
		params := url.Values{
			"ver":      {"1"},
			"man":      {"yes"},
			"client":   {"mobi"},
			"keyword":  {kw},
			"duration": {""},
		}
		if dur > 0 {
			params.Set("duration", strconv.FormatInt(dur.Milliseconds(), 10))
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://krcs.kugou.com/search?"+params.Encode(), nil)
		if err != nil {
			cancel()
			continue
		}
		req.Header.Set("User-Agent", "MyGoMusic-Car/1.0")
		resp, err := localLyricsHTTPClient.Do(req)
		if err != nil {
			cancel()
			netErr = true
			continue
		}
		var searchRes struct {
			Candidates []struct {
				ID        string `json:"id"`
				AccessKey string `json:"accesskey"`
				Song      string `json:"song"`
				Singer    string `json:"singer"`
				Duration  int64  `json:"duration"`
				Score     int    `json:"score"`
			} `json:"candidates"`
		}
		decErr := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&searchRes)
		resp.Body.Close()
		cancel()
		if decErr != nil {
			netErr = true
			continue
		}
		if len(searchRes.Candidates) == 0 {
			continue
		}

		type kugouCand struct {
			id        string
			accessKey string
			rank      int
		}
		var ranked []kugouCand
		for _, c := range searchRes.Candidates {
			if c.ID == "" || c.AccessKey == "" {
				continue
			}
			r := c.Score
			cs, ca := strings.ToLower(c.Song), strings.ToLower(c.Singer)
			if lt != "" && (cs == lt || strings.Contains(cs, lt) || strings.Contains(lt, cs)) {
				r += 25
			}
			if la != "" && (ca == la || strings.Contains(ca, la) || strings.Contains(la, ca)) {
				r += 15
			}
			if dur > 0 && c.Duration > 0 {
				diff := dur.Milliseconds() - c.Duration
				if diff < 0 {
					diff = -diff
				}
				if diff <= 8000 {
					r += 30
				} else if diff > 25000 {
					r -= 40
				}
			}
			ranked = append(ranked, kugouCand{id: c.ID, accessKey: c.AccessKey, rank: r})
		}
		sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].rank > ranked[j].rank })

		for i := 0; i < len(ranked) && i < 3; i++ {
			c := ranked[i]
			dq := url.Values{
				"ver":       {"1"},
				"client":    {"mobi"},
				"id":        {c.id},
				"accesskey": {c.accessKey},
				"fmt":       {"lrc"},
				"charset":   {"utf8"},
				"cmd":       {"123"},
			}
			dctx, dcancel := context.WithTimeout(context.Background(), 8*time.Second)
			dreq, err := http.NewRequestWithContext(dctx, http.MethodGet, "https://lyrics.kugou.com/download?"+dq.Encode(), nil)
			if err != nil {
				dcancel()
				continue
			}
			dreq.Header.Set("User-Agent", "MyGoMusic-Car/1.0")
			dresp, err := localLyricsHTTPClient.Do(dreq)
			if err != nil {
				dcancel()
				netErr = true
				continue
			}
			var dl struct {
				Content string `json:"content"`
			}
			dErr := json.NewDecoder(io.LimitReader(dresp.Body, 1<<20)).Decode(&dl)
			dresp.Body.Close()
			dcancel()
			if dErr != nil {
				netErr = true
				continue
			}
			if strings.TrimSpace(dl.Content) == "" {
				continue
			}
			decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(dl.Content))
			if err != nil {
				continue
			}
			lrc := strings.TrimSpace(strings.TrimPrefix(string(decoded), "\xef\xbb\xbf"))
			if lrc != "" && !lyrics.IsPlaceholderLRC(lrc) {
				return lrc, false
			}
		}
	}
	return "", netErr
}

func fetchLRCLIB(query, title, artist string, dur time.Duration) string {
	lrc, _ := fetchLRCLIBStatus(query, title, artist, dur)
	return lrc
}

func fetchLRCLIBStatus(query, title, artist string, dur time.Duration) (string, bool) {
	u := "https://lrclib.net/api/search?q=" + url.QueryEscape(query)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", false
	}
	req.Header.Set("User-Agent", "MyGoMusic-Car/1.0")
	resp, err := localLyricsHTTPClient.Do(req)
	if err != nil {
		return "", true
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", true
	}
	var items []struct {
		TrackName    string  `json:"trackName"`
		ArtistName   string  `json:"artistName"`
		Duration     float64 `json:"duration"`
		SyncedLyrics string  `json:"syncedLyrics"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&items); err != nil {
		return "", true
	}
	lt, la := strings.ToLower(title), strings.ToLower(artist)
	var picked string
	bestScore := -1
	for _, it := range items {
		if strings.TrimSpace(it.SyncedLyrics) == "" {
			continue
		}
		score := 1
		ct, ca := strings.ToLower(it.TrackName), strings.ToLower(it.ArtistName)
		if ct == lt || strings.Contains(ct, lt) {
			score += 3
		}
		if la != "" && (ca == la || strings.Contains(ca, la)) {
			score += 2
		}
		if dur > 0 && it.Duration > 0 {
			diff := dur.Seconds() - it.Duration
			if diff < 0 {
				diff = -diff
			}
			if diff <= 8 {
				score += 2
			} else if diff > 25 {
				score -= 3
			}
		}
		if score > bestScore && len(lyrics.FromSource(&music.Lyrics{LRC: it.SyncedLyrics})) > 0 {
			bestScore = score
			picked = it.SyncedLyrics
		}
	}
	return picked, false
}

func normalizeMetaWithLLM(baseURL, apiKey, model, rawTitle, rawArtist string) (string, string) {
	if model == "" {
		model = "deepseek-chat"
	}
	endpoint := strings.TrimRight(baseURL, "/") + "/chat/completions"
	prompt := fmt.Sprintf(
		"Extract clean song title and artist from this local music file metadata. Reply ONLY with compact JSON {\"title\":\"...\",\"artist\":\"...\"}. Raw title: %q, raw artist: %q",
		rawTitle, rawArtist,
	)
	payload, _ := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": "You normalize messy audio filenames into JSON {\"title\",\"artist\"}."},
			{"role": "user", "content": prompt},
		},
		"temperature": 0.1,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", ""
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := (&http.Client{Timeout: 12 * time.Second}).Do(req)
	if err != nil {
		return "", ""
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", ""
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&out); err != nil || len(out.Choices) == 0 {
		return "", ""
	}
	text := out.Choices[0].Message.Content
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return "", ""
	}
	var meta struct {
		Title  string `json:"title"`
		Artist string `json:"artist"`
	}
	if json.Unmarshal([]byte(text[start:end+1]), &meta) != nil {
		return "", ""
	}
	return strings.TrimSpace(meta.Title), strings.TrimSpace(meta.Artist)
}

type asrSegment struct {
	Start float64 `json:"start"`
	Text  string  `json:"text"`
}

func transcribeAudioToLRC(baseURL, apiKey, model, trackPath string, dur time.Duration, title, artist string) (string, error) {
	info, err := os.Stat(trackPath)
	if err != nil {
		return "", err
	}
	const maxASRBytes = 24 << 20
	if info.Size() > maxASRBytes {
		return "", fmt.Errorf("audio file larger than 24 MB")
	}
	f, err := os.Open(trackPath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filepath.Base(trackPath))
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(fw, io.LimitReader(f, maxASRBytes)); err != nil {
		return "", err
	}
	_ = mw.WriteField("model", model)
	_ = mw.WriteField("response_format", "verbose_json")
	if title != "" {
		_ = mw.WriteField("prompt", strings.TrimSpace(title+" "+artist))
	}
	if err := mw.Close(); err != nil {
		return "", err
	}

	endpoint := strings.TrimRight(baseURL, "/") + "/audio/transcriptions"
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+apiKey)

	resp, err := (&http.Client{Timeout: 90 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("API HTTP %d", resp.StatusCode)
	}
	var res struct {
		Text     string       `json:"text"`
		Segments []asrSegment `json:"segments"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", err
	}
	if lrc := segmentsToLRC(res.Segments); lrc != "" {
		return lrc, nil
	}
	return plainTextToLRC(res.Text, dur), nil
}

func formatLRCTime(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	totalCS := int(sec*100 + 0.5)
	minPart := totalCS / 6000
	secPart := (totalCS % 6000) / 100
	csPart := totalCS % 100
	return fmt.Sprintf("[%02d:%02d.%02d]", minPart, secPart, csPart)
}

func segmentsToLRC(segs []asrSegment) string {
	var b strings.Builder
	for _, s := range segs {
		txt := strings.TrimSpace(s.Text)
		if txt == "" {
			continue
		}
		b.WriteString(formatLRCTime(s.Start))
		b.WriteString(txt)
		b.WriteByte('\n')
	}
	return strings.TrimSpace(b.String())
}

func splitTranscriptPhrases(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	var out []string
	var cur strings.Builder
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			out = append(out, s)
		}
		cur.Reset()
	}
	for _, r := range text {
		switch r {
		case '\r':
			continue
		case '\n', '.', ',', '!', '?', ';', ':', rune(0x3002), rune(0xff0c), rune(0xff01), rune(0xff1f), rune(0xff1b), rune(0x3001):
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

func plainTextToLRC(text string, dur time.Duration) string {
	phrases := splitTranscriptPhrases(text)
	if len(phrases) == 0 {
		return ""
	}
	totalSec := dur.Seconds()
	if totalSec < 10 {
		totalSec = float64(len(phrases)) * 4
	}
	startOffset := min(4.0, totalSec*0.05)
	span := max(float64(len(phrases)), totalSec-startOffset-min(4.0, totalSec*0.05))
	step := span / float64(len(phrases))
	var b strings.Builder
	for i, p := range phrases {
		t := startOffset + float64(i)*step
		b.WriteString(formatLRCTime(t))
		b.WriteString(p)
		b.WriteByte('\n')
	}
	return strings.TrimSpace(b.String())
}
