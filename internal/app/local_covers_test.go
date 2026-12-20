package app

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

func TestIsGenericTrackTitle(t *testing.T) {
	for _, s := range []string{"Pista 12", "Track 01", "Audio 3", "05", "cd 2"} {
		if !isGenericTrackTitle(s) {
			t.Errorf("isGenericTrackTitle(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"Nunchucks", "Northern Lights", "1979"} {
		if isGenericTrackTitle(s) {
			t.Errorf("isGenericTrackTitle(%q) = true, want false", s)
		}
	}
}

func TestTrackPosterPaletteDeterministicAndAlbumScoped(t *testing.T) {
	t1 := &music.Track{ID: "1", Name: "Pista 11", Artists: []music.Artist{{Name: "Nightwish"}}, Album: music.Album{Name: "Imaginaerum"}}
	t2 := &music.Track{ID: "2", Name: "Pista 12", Artists: []music.Artist{{Name: "Nightwish"}}, Album: music.Album{Name: "Imaginaerum"}}
	p1, p2 := trackPosterPalette(t1), trackPosterPalette(t2)
	if p1 != p2 {
		t.Fatalf("same album tracks got different palettes: %+v vs %+v", p1, p2)
	}
	if p1.tint.R == 120 && p1.tint.G == 120 && p1.tint.B == 130 {
		t.Fatal("poster tint should not be neutral grey")
	}
}

func TestUpgradeITunesArtwork(t *testing.T) {
	in := "https://is1-ssl.mzstatic.com/image/thumb/Music211/v4/6d/26/4f/cover.jpg/100x100bb.jpg"
	want := "https://is1-ssl.mzstatic.com/image/thumb/Music211/v4/6d/26/4f/cover.jpg/600x600bb.jpg"
	if got := upgradeITunesArtwork(in); got != want {
		t.Fatalf("upgradeITunesArtwork = %q, want %q", got, want)
	}
}

type fakeCoverPlugin struct {
	*fakeSource
	albums []music.Album
	tracks []music.Track
}

func (p *fakeCoverPlugin) Can(what string) bool {
	return what == "search" || what == "album"
}

func (p *fakeCoverPlugin) Search(query string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
	switch kind {
	case music.SearchAlbums:
		return &music.SearchResult{Albums: p.albums}, nil
	case music.SearchTracks:
		return &music.SearchResult{Tracks: p.tracks}, nil
	}
	return &music.SearchResult{}, nil
}

func TestMatchOnlineCoverURLPreferAlbumForGenericTitle(t *testing.T) {
	plug := &fakeCoverPlugin{
		fakeSource: &fakeSource{},
		albums: []music.Album{
			{ID: "a1", Name: "Imaginaerum", Artists: []music.Artist{{Name: "Nightwish"}}, ImageURL: "https://example.com/imaginaerum.jpg"},
		},
		tracks: []music.Track{
			{ID: "t1", Name: "Pista 12", Artists: []music.Artist{{Name: "Wrong Artist"}}, Album: music.Album{Name: "Random", ImageURL: "https://example.com/wrong.jpg"}},
		},
	}
	tr := music.Track{
		ID:      "loc1",
		Name:    "Pista 12",
		Artists: []music.Artist{{Name: "Nightwish"}},
		Album:   music.Album{Name: "Imaginaerum"},
	}
	got := matchOnlineCoverURL(tr, []music.Source{plug})
	if got != "https://example.com/imaginaerum.jpg" {
		t.Fatalf("matchOnlineCoverURL = %q, want album cover", got)
	}
}

func TestWallMissingCoverFrames(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	a := newTestApp()
	sample := []struct {
		name, artist, album string
		hasArt              bool
	}{
		{"Baby One More Time", "Britney Spears", "Hits", true},
		{"Street Fighter", "Various", "OST", true},
		{"Nemo", "Nightwish", "Once", true},
		{"Pista 12", "Nightwish", "Imaginaerum", false},
		{"Storytime", "Nightwish", "Imaginaerum", false},
		{"Last Ride of the Day", "Nightwish", "Imaginaerum", false},
		{"Midnight Drive", "Kavinsky", "OutRun", false},
		{"Northern Lights", "The Polar Lights", "Polar Night", false},
		{"Blue Bird", "Ikimonogakari", "Single", false},
		{"Harbor Fog", "Quiet City", "Late Ferry", false},
		{"Dreamboat", "Mono Inc.", "Voyager", true},
		{"Velvet Horizon", "M83", "Midnight", false},
		{"Silver Line", "Daft Punk", "Discovery", false},
		{"Nightfall", "Chvrches", "Love Is Dead", false},
		{"Ocean Echo", "Bonobo", "Migration", false},
		{"Glass Cathedral", "Phoebe Bridgers", "Punisher", false},
		{"Paper Boats", "The Polar Lights", "Ferry", true},
		{"Slow Tide", "The Polar Lights", "Ferry", true},
		{"Moonlight Waltz", "Joe Hisaishi", "Ghibli", false},
		{"Silent Harbor", "Olafur Arnalds", "Island", true},
	}
	colors := []ui.Color{ui.RGB(210, 120, 95), ui.RGB(90, 145, 220), ui.RGB(190, 150, 80), ui.RGB(110, 185, 160), ui.RGB(170, 115, 210)}
	var tracks []music.Track
	for i, it := range sample {
		tr := music.Track{
			ID:       fmt.Sprintf("tr-%d", i),
			Source:   "fake",
			Name:     it.name,
			Artists:  []music.Artist{{Name: it.artist}},
			Album:    music.Album{Name: it.album},
			Duration: 240000,
		}
		if it.hasArt {
			url := fmt.Sprintf("art-%d", i)
			tr.Album.ImageURL = url
			a.art.art[sized(url, 240)] = &artwork{bmp: solidBitmap(colors[i%len(colors)]), tint: colors[i%len(colors)]}
			a.art.art[sized(url, 600)] = &artwork{bmp: solidBitmap(colors[i%len(colors)]), tint: colors[i%len(colors)]}
		}
		tracks = append(tracks, tr)
	}
	a.pl.Cue(tracks)
	a.pl.Jump(3) // Pista 12 — coverless current track!
	a.pl.Hold(60 * time.Second)
	a.pl.SetLyrics(nil)
	a.nowPlaying, a.npPane = true, paneWall
	tt := ui.NewTester(a.view, 1200, 720)
	tt.SetDark(true)
	settled(tt)
	tt.Advance(2 * time.Second)
	tt.Frame()
	saveFrame(t, dir, "wall-missing-covers.png", tt.Image())
}

func TestNetEaseHomePostersAndRecordBrowse(t *testing.T) {
	a, ch, asked := browseApp()
	a.home = &music.Browse{
		Title: "发现音乐",
		Sections: []music.Section{
			{
				Title: "我的音乐",
				Links: []music.Link{
					{Title: "最近一周", Subtitle: "听歌排行", Page: "record:week"},
					{Title: "所有时间", Subtitle: "听歌排行", Page: "record:all"},
					{Title: "音乐云盘", Subtitle: "我的云盘歌曲", Page: "cloud:0"},
					{Title: "定制歌单", Subtitle: "精选曲风", Page: "custom:1"},
				},
			},
		},
	}
	tt := ui.NewTester(a.view, 1200, 720)
	tt.SetDark(true)
	tt.Frame()
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		saveFrame(t, dir, "netease-my-music-posters.png", tt.Image())
	}
	if err := tt.Click("最近一周"); err != nil {
		t.Fatal(err)
	}
	if a.route != (route{page: pageBrowse, src: "fake", id: "record:week"}) {
		t.Fatalf("opened %+v", a.route)
	}
	if page := wait(t, asked, "record:week page"); page != "record:week" {
		t.Fatalf("asked for %q, want record:week", page)
	}
	runPost(t, ch)
	tt.Frame()
	if _, ok := tt.Find("Song of record:week"); !ok {
		t.Fatalf("expected record:week track row, got %q", tt.Texts())
	}
}

type errCoverPlugin struct {
	*fakeSource
}

func (p *errCoverPlugin) Can(what string) bool { return what == "search" }
func (p *errCoverPlugin) Search(query string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
	return nil, errors.New("network unreachable")
}

func TestLocalCoverResultReportsNetworkError(t *testing.T) {
	plug := &errCoverPlugin{fakeSource: &fakeSource{}}
	tr := music.Track{ID: "t1", Name: "Song", Artists: []music.Artist{{Name: "Artist"}}}
	// Verify error propagation when online plugin errors and cooldown constants align.
	u, netErr := matchOnlineCoverResult(tr, []music.Source{plug})
	if u != "" && !netErr {
		// If iTunes responded live with a cover, netErr clears on match; otherwise netErr stays true.
		t.Logf("matched live URL %q", u)
	} else if !netErr {
		t.Fatal("expected netErr = true when plugin Search errored and no cover matched")
	}
	if localMatchErrorCooldown >= localMatchNoResultCooldown {
		t.Fatalf("error cooldown %v should be much shorter than no-result cooldown %v", localMatchErrorCooldown, localMatchNoResultCooldown)
	}
}

func TestLocalCoverMatchingStrictness(t *testing.T) {
	// Artist-only album match must not pick an unrelated album cover.
	albums := []music.Album{
		{Name: "Unrelated Album", Artists: []music.Artist{{Name: "Nightwish"}}, ImageURL: "https://example.com/wrong.jpg"},
	}
	if got := pickBestAlbumImage(albums, "Imaginaerum", "Nightwish"); got != "" {
		t.Fatalf("expected empty URL for unrelated album, got %q", got)
	}
	if got := pickBestAlbumImage(albums, "精选集", "Nightwish"); got != "" {
		t.Fatalf("expected empty URL for generic album name, got %q", got)
	}

	// Track matching must prefer the original over a DJ/Remix mismatch.
	tracks := []music.Track{
		{Name: "晴天 (DJ版)", Artists: []music.Artist{{Name: "周杰伦"}}, Album: music.Album{ImageURL: "https://example.com/dj.jpg"}},
		{Name: "晴天", Artists: []music.Artist{{Name: "周杰伦"}}, Album: music.Album{ImageURL: "https://example.com/orig.jpg"}},
	}
	if got := pickBestTrackImage(tracks, "晴天", "周杰伦", ""); got != "https://example.com/orig.jpg" {
		t.Fatalf("got %q, want original cover", got)
	}
}
