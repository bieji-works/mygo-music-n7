package player

import (
	"slices"

	"mygo-music/internal/music"
)

// Changing the queue as it plays: songs put next or at its end, and songs
// taken out. Each makes new slices, as the views may be listing the old ones.

// PlayNext puts tracks right after the one playing, in their order, to play
// once it ends. With nothing queued, it plays them.
func (p *Player) PlayNext(tracks []music.Track) {
	p.insert(tracks, p.at+1)
}

// Enqueue puts tracks at the end of the queue, before what a radio adds
// next. With nothing queued, it plays them.
func (p *Player) Enqueue(tracks []music.Track) {
	p.insert(tracks, len(p.order))
}

// insert puts tracks at place in the play order: they're new to the queue,
// after what it had, so the indices of what's there stay.
func (p *Player) insert(tracks []music.Track, place int) {
	if len(tracks) == 0 {
		return
	}
	if p.at < 0 || len(p.order) == 0 {
		p.PlayQueue(tracks, 0)
		return
	}
	queue := slices.Clip(p.queue)
	added := make([]int, len(tracks))
	for i, t := range tracks {
		added[i] = len(queue)
		queue = append(queue, t)
	}
	place = min(max(place, 0), len(p.order))
	p.queue = queue
	p.order = slices.Insert(slices.Clone(p.order), place, added...)
	if place <= p.at {
		p.at += len(added)
	}
	p.queueChanged()
}

// Remove takes the tracks at places in the play order out of the queue, but
// the one playing, which plays on.
func (p *Player) Remove(places []int) {
	drop := make(map[int]bool, len(places)) // by index in the queue
	for _, k := range places {
		if k >= 0 && k < len(p.order) && k != p.at {
			drop[p.order[k]] = true
		}
	}
	if len(drop) == 0 {
		return
	}
	// Where each kept track goes in the new queue.
	moved := make([]int, len(p.queue))
	queue := make([]music.Track, 0, len(p.queue)-len(drop))
	for i, t := range p.queue {
		if drop[i] {
			moved[i] = -1
			continue
		}
		moved[i] = len(queue)
		queue = append(queue, t)
	}
	order := make([]int, 0, len(queue))
	at := p.at
	for k, i := range p.order {
		if moved[i] < 0 {
			if k < p.at {
				at--
			}
			continue
		}
		order = append(order, moved[i])
	}
	p.queue, p.order, p.at = queue, order, at
	p.queueChanged()
}

// ClearUpcoming takes out of the queue every track after the one playing.
func (p *Player) ClearUpcoming() {
	var places []int
	for k := p.at + 1; k < len(p.order); k++ {
		places = append(places, k)
	}
	p.Remove(places)
}

// queueChanged asks anew for the next track's audio, which may be another
// now, and has a radio fill the queue up again if it was emptied.
func (p *Player) queueChanged() {
	if p.out != nil {
		quality := music.Qualities[len(music.Qualities)/2]
		if p.Quality != nil {
			quality = p.Quality()
		}
		p.getAhead(quality)
	}
	p.refill()
	p.sync()
}
