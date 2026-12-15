package player

import (
	"slices"
	"testing"

	"mygo-music/internal/music"
)

// cued is a player on the first of tracks with the given IDs, loading nothing.
func cued(ids ...string) *Player {
	p := &Player{at: -1}
	tracks := make([]music.Track, len(ids))
	for i, id := range ids {
		tracks[i] = music.Track{ID: id, Source: "s"}
	}
	p.Cue(tracks)
	return p
}

// played returns the IDs of the queue in play order, the current one in
// brackets.
func played(p *Player) []string {
	var ids []string
	for k, i := range p.order {
		id := p.queue[i].ID
		if k == p.at {
			id = "[" + id + "]"
		}
		ids = append(ids, id)
	}
	return ids
}

func tracks(ids ...string) []music.Track {
	out := make([]music.Track, len(ids))
	for i, id := range ids {
		out[i] = music.Track{ID: id, Source: "s"}
	}
	return out
}

// Songs put next play right after the one playing, in their order, and songs
// queued go at the end, wherever the queue is.
func TestPlayNextAndEnqueue(t *testing.T) {
	p := cued("a", "b", "c")
	p.at = 1
	p.track = &p.queue[1]
	p.PlayNext(tracks("x", "y"))
	p.Enqueue(tracks("z"))
	want := []string{"a", "[b]", "x", "y", "c", "z"}
	if got := played(p); !slices.Equal(got, want) {
		t.Fatalf("queue is %v, want %v", got, want)
	}
	if p.Current().ID != "b" {
		t.Errorf("the song playing changed to %s", p.Current().ID)
	}
}

// Shuffled, a song put next still comes next, and the shuffled order of the
// rest stays.
func TestPlayNextShuffled(t *testing.T) {
	p := cued("a", "b", "c", "d")
	p.order = []int{2, 0, 3, 1}
	p.at = 1
	p.PlayNext(tracks("x"))
	want := []string{"c", "[a]", "x", "d", "b"}
	if got := played(p); !slices.Equal(got, want) {
		t.Fatalf("queue is %v, want %v", got, want)
	}
	if up, _ := p.upNext(); up.ID != "x" {
		t.Errorf("up next is %s", up.ID)
	}
}

// Taking songs out keeps the one playing where it is, before and after it,
// and Clear takes out only what's to come.
func TestRemoveFromQueue(t *testing.T) {
	p := cued("a", "b", "c", "d", "e")
	p.order = []int{4, 0, 3, 1, 2}
	p.at = 2
	p.track = &p.queue[3]
	p.Remove([]int{0, 2, 3, 99})
	want := []string{"a", "[d]", "c"}
	if got := played(p); !slices.Equal(got, want) {
		t.Fatalf("queue is %v, want %v", got, want)
	}
	if len(p.queue) != 3 {
		t.Errorf("the queue kept %d tracks", len(p.queue))
	}
	p.ClearUpcoming()
	want = []string{"a", "[d]"}
	if got := played(p); !slices.Equal(got, want) {
		t.Errorf("cleared queue is %v, want %v", got, want)
	}
}

// Put next with nothing queued, songs play: there's nothing for them to wait
// for.
func TestPlayNextWithNothingQueued(t *testing.T) {
	p := New(func(func()) {})
	p.SetVolume(0)
	p.PlayNext(tracks("x", "y"))
	defer p.stop()
	if p.Current() == nil || p.Current().ID != "x" || !p.Playing() {
		t.Fatalf("playing %v", p.Current())
	}
}
