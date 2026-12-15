package app

import (
	"testing"
	"time"

	"mygo-music/internal/music"
)

// TestBYDVoiceSearchQuery checks that AutoVoice search payloads combine artist and song or fall back cleanly.
func TestBYDVoiceSearchQuery(t *testing.T) {
	cases := []struct {
		json string
		want string
	}{
		{`{"artist":"周杰伦","song":"晴天"}`, "周杰伦 晴天"},
		{`{"EXTRA_ARTIST_SEARCH":"周杰伦","EXTRA_KEYWORDS_SEARCH":"晴天"}`, "周杰伦 晴天"},
		{`{"EXTRA_KEYWORDS_SEARCH":"晴天"}`, "晴天"},
		{`{"EXTRA_ARTIST_SEARCH":"周杰伦"}`, "周杰伦"},
		{`{"artist":"周杰伦","song":"周杰伦 晴天"}`, "周杰伦 晴天"},
		{`{"keyword":"稻香"}`, "稻香"},
		{`{"singer":"陈奕迅"}`, "陈奕迅"},
		{`{}`, ""},
	}
	for _, tc := range cases {
		if got := bydVoiceSearchQuery(tc.json); got != tc.want {
			t.Errorf("bydVoiceSearchQuery(%s) = %q, want %q", tc.json, got, tc.want)
		}
	}
}

// TestVoiceSearchAndPlay checks that a searchMusic voice command queries the active source and starts the top match.
func TestVoiceSearchAndPlay(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	src := fake(a)
	var gotQuery string
	track := music.Track{ID: "t1", Source: "fake", Name: "晴天"}
	src.search = func(q string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		gotQuery = q
		return &music.SearchResult{Tracks: []music.Track{track}}, nil
	}
	a.handleVoice("searchMusic", `{"artist":"周杰伦","song":"晴天"}`)
	until(t, ch, func() bool { return a.pl.Current() != nil })
	if gotQuery != "周杰伦 晴天" {
		t.Fatalf("search query = %q, want %q", gotQuery, "周杰伦 晴天")
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != track.ID {
		t.Fatalf("current track = %#v, want %q", cur, track.ID)
	}
}

// TestVoicePlayRandomFallback checks that playRandom loads recent tracks when the queue is empty.
func TestVoicePlayRandomFallback(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	src := fake(a)
	src.recent = func() ([]music.Track, error) {
		return []music.Track{{ID: "r1", Source: "fake", Name: "Song A"}}, nil
	}
	a.handleVoice("playRandom", `{"mediaType":1001}`)
	until(t, ch, func() bool { return a.pl.Current() != nil })
	if cur := a.pl.Current(); cur == nil || cur.ID != "r1" {
		t.Fatalf("current track = %#v, want r1", cur)
	}
}

func TestVoiceSearchSkipsUnavailableFirstTrack(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	src := fake(a)
	src.search = func(q string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		return &music.SearchResult{Tracks: []music.Track{
			{ID: "vip-only", Source: "fake", Name: "Locked", Unavailable: true},
			{ID: "playable", Source: "fake", Name: "Sunny Day", Unavailable: false},
		}}, nil
	}
	a.handleVoice("searchMusic", `{"song":"Sunny Day"}`)
	until(t, ch, func() bool { return a.pl.Current() != nil })
	if cur := a.pl.Current(); cur == nil || cur.ID != "playable" {
		t.Fatalf("current track = %#v, want playable track", cur)
	}
	if a.toast == "" || a.toast == Tf("Searching “%s”…", "Sunny Day") {
		t.Fatalf("expected Playing toast, got %q", a.toast)
	}
}

func TestVoiceSearchParallelFallbackAndFeedback(t *testing.T) {
	defer func(g time.Duration) { voiceFallbackGrace = g }(voiceFallbackGrace)
	voiceFallbackGrace = 20 * time.Millisecond

	a := newTestApp()
	ch := posts(a)

	slowEmpty := &fakeSource{info: music.Info{ID: "slow", Name: "Slow", Playback: music.PlaybackStream}}
	slowEmpty.caps = map[string]bool{"search": true}
	releaseSlow := make(chan struct{})
	defer close(releaseSlow)
	slowEmpty.search = func(q string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		<-releaseSlow
		return &music.SearchResult{}, nil
	}

	fastGood := &fakeSource{info: music.Info{ID: "fast", Name: "Fast", Playback: music.PlaybackStream}}
	fastGood.caps = map[string]bool{"search": true}
	fastGood.search = func(q string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		return &music.SearchResult{Tracks: []music.Track{{ID: "fast-1", Source: "fast", Name: "Fast Hit"}}}, nil
	}

	libSlow := newLibrary(slowEmpty)
	libFast := newLibrary(fastGood)
	a.allLibs = []*library{libSlow, libFast}
	a.libs = []*library{libSlow, libFast}
	a.library = libSlow

	a.handleVoice("searchMusic", `{"song":"Fast Hit"}`)
	until(t, ch, func() bool { return a.pl.Current() != nil })
	if cur := a.pl.Current(); cur == nil || cur.ID != "fast-1" {
		t.Fatalf("expected fast fallback track, got %#v", cur)
	}

	// Not found toast check when all sources return empty.
	a2 := newTestApp()
	ch2 := posts(a2)
	fake(a2).search = func(q string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		return &music.SearchResult{}, nil
	}
	a2.handleVoice("searchMusic", `{"song":"NothingHere"}`)
	until(t, ch2, func() bool { return a2.toast == Tf("No songs found for “%s”", "NothingHere") })
}

func TestVoiceSearchGenerationGuard(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	src := fake(a)
	releaseFirst := make(chan struct{})
	firstEntered := make(chan struct{})
	call := 0
	src.search = func(q string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		call++
		if call == 1 {
			close(firstEntered)
			<-releaseFirst
			return &music.SearchResult{Tracks: []music.Track{{ID: "stale", Source: "fake", Name: "Stale Song"}}}, nil
		}
		return &music.SearchResult{Tracks: []music.Track{{ID: "fresh", Source: "fake", Name: "Fresh Song"}}}, nil
	}

	a.handleVoice("searchMusic", `{"song":"First"}`)
	<-firstEntered
	a.handleVoice("searchMusic", `{"song":"Second"}`)
	until(t, ch, func() bool { return a.pl.Current() != nil && a.pl.Current().ID == "fresh" })

	close(releaseFirst)
	// Drain any posted stale callback and confirm it didn't overwrite "fresh".
	time.Sleep(30 * time.Millisecond)
drain:
	for {
		select {
		case fn := <-ch:
			fn()
		default:
			break drain
		}
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != "fresh" {
		t.Fatalf("stale voice search overwrote fresh track: %#v", cur)
	}
}
