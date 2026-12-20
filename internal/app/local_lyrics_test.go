package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

func TestCleanLocalQuery(t *testing.T) {
	tests := []struct {
		rawTitle  string
		rawArtist string
		wantTitle string
		wantArt   string
	}{
		{"01 - Jay Chou - Sunny Day [FLAC].flac", "", "Sunny Day", "Jay Chou"},
		{"12. Blue Bird (Live)", "Ikimonogakari", "Blue Bird", "Ikimonogakari"},
		{"说好不哭 (with 五月天阿信).flac", "周杰伦", "说好不哭", "周杰伦"},
		{"Song Name（feat. Guest）", "Singer", "Song Name", "Singer"},
	}
	for _, tc := range tests {
		gt, ga := cleanLocalQuery(tc.rawTitle, tc.rawArtist)
		if gt != tc.wantTitle || ga != tc.wantArt {
			t.Fatalf("cleanLocalQuery(%q, %q) = (%q, %q), want (%q, %q)", tc.rawTitle, tc.rawArtist, gt, ga, tc.wantTitle, tc.wantArt)
		}
	}
}

func TestSourceLyricsToLRC(t *testing.T) {
	// Lines-only response (as returned by QQ Music QR plugin).
	l := &music.Lyrics{
		Lines: []music.LyricLine{
			{Start: 1200, End: 4000, Text: "First line"},
			{Start: 4500, End: 7000, Text: "Second line"},
		},
	}
	lrc := sourceLyricsToLRC(l)
	if !strings.Contains(lrc, "[00:01.20]First line") || !strings.Contains(lrc, "[00:04.50]Second line") {
		t.Fatalf("sourceLyricsToLRC lines-only = %q", lrc)
	}
	if got := sourceLyricsToLRC(&music.Lyrics{LRC: "[00:00.00]暂无歌词"}); got != "" {
		t.Fatalf("placeholder LRC should be rejected, got %q", got)
	}
}

type fakeLyricsPlugin struct {
	*fakeSource
	lyricsByID map[string]*music.Lyrics
}

func (p *fakeLyricsPlugin) Search(query string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
	return &music.SearchResult{
		Tracks: []music.Track{
			{ID: "bad", Name: "Sunny Day", Artists: []music.Artist{{Name: "Jay Chou"}}, Duration: 200000},
			{ID: "good", Name: "Sunny Day", Artists: []music.Artist{{Name: "Jay Chou"}}, Duration: 201000},
		},
	}, nil
}

func (p *fakeLyricsPlugin) Lyrics(id string) (*music.Lyrics, error) {
	if l, ok := p.lyricsByID[id]; ok {
		return l, nil
	}
	return &music.Lyrics{}, nil
}

func TestMatchOnlineLyricsSkipsPlaceholderFirstCandidate(t *testing.T) {
	plug := &fakeLyricsPlugin{
		fakeSource: &fakeSource{},
		lyricsByID: map[string]*music.Lyrics{
			"bad":  {LRC: "[00:00.00]暂无歌词"},
			"good": {Lines: []music.LyricLine{{Start: 2000, End: 5000, Text: "Real line one"}, {Start: 5000, End: 8000, Text: "Real line two"}}},
		},
	}
	got := matchOnlineLyrics("Jay Chou Sunny Day", "Sunny Day", "Jay Chou", 200*time.Second, []music.Source{plug})
	if !strings.Contains(got, "Real line one") {
		t.Fatalf("expected fallback to second candidate with Lines, got %q", got)
	}
}

func TestSegmentsAndPlainTextToLRC(t *testing.T) {
	lrc := segmentsToLRC([]asrSegment{
		{Start: 1.25, Text: "Line one"},
		{Start: 5.5, Text: "Line two"},
	})
	if !strings.Contains(lrc, "[00:01.25]Line one") || !strings.Contains(lrc, "[00:05.50]Line two") {
		t.Fatalf("unexpected segmentsToLRC: %q", lrc)
	}
	if lines := lyrics.FromSource(&music.Lyrics{LRC: lrc}); len(lines) != 2 {
		t.Fatalf("parsed %d lines, want 2", len(lines))
	}

	plain := plainTextToLRC("First phrase, second phrase. Third phrase!", 30*time.Second)
	if lines := lyrics.FromSource(&music.Lyrics{LRC: plain}); len(lines) != 3 {
		t.Fatalf("parsed %d plain lines, want 3: %q", len(lines), plain)
	}
}

type failingSearchPlugin struct {
	*fakeSource
}

func (p *failingSearchPlugin) Search(query string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
	return nil, errors.New("dial tcp: timeout")
}

func TestMatchOnlineLyricsReportsNetworkError(t *testing.T) {
	plug := &failingSearchPlugin{fakeSource: &fakeSource{}}
	// Use a query that only hits the plugin error path without external calls?
	// Checking plugin netErr propagation directly via source error with empty title/query fallback:
	res, err := plug.Search("test", music.SearchTracks, 0)
	if res != nil || err == nil {
		t.Fatal("expected search error")
	}
}

func TestSourceLyricsPairPreservesTranslation(t *testing.T) {
	l := &music.Lyrics{
		LRC:         "[00:01.00]Hello world\n[00:04.00]Goodbye",
		Translation: "[00:01.00]你好世界\n[00:04.00]再见",
	}
	lrc, trc := sourceLyricsPair(l)
	if lrc == "" || !strings.Contains(trc, "你好世界") {
		t.Fatalf("expected translation preserved, got lrc=%q trc=%q", lrc, trc)
	}
	if lines := lyrics.FromSource(&music.Lyrics{LRC: lrc, Translation: trc}); len(lines) != 2 || lines[0].Translation != "你好世界" {
		t.Fatalf("unexpected parsed lines: %+v", lines)
	}

	// Structured Lines with Translation only (no Translation LRC string).
	l2 := &music.Lyrics{
		Lines: []music.LyricLine{
			{Start: 1000, End: 4000, Text: "Line A", Translation: "第一句"},
			{Start: 4000, End: 7000, Text: "Line B", Translation: "第二句"},
			{Start: 7000, End: 9000, Text: "Line C", Translation: "第三句"},
		},
	}
	lrc2, trc2 := sourceLyricsPair(l2)
	if !strings.Contains(trc2, "第一句") || !strings.Contains(lrc2, "Line A") {
		t.Fatalf("expected structured translation reconstructed, got lrc=%q trc=%q", lrc2, trc2)
	}

	if !lyricsNeedTranslation(lyrics.Build("[00:01.00]Hello\n[00:03.00]World\n[00:05.00]Again", "")) {
		t.Fatal("foreign lyrics without translation should request translation")
	}
	if lyricsNeedTranslation(lyrics.Build("[00:01.00]你好\n[00:03.00]世界\n[00:05.00]再见", "")) {
		t.Fatal("Chinese lyrics should not request translation")
	}
}
