package main

import (
	"cmp"
	"math"
	"math/rand/v2"
	"slices"
)

const (
	recentWeight  = 0.1
	closestWeight = 3.0
)

// candidate is a song that could play, standing for every copy of it in its pool.
type candidate struct {
	song   song
	key    string
	rank   int // place in the artist's top songs, from 1. 0 if it isn't one
	recent bool
	weight float64
}

// pool holds one artist's songs in the order they should be picked.
type pool struct {
	artistID string
	weight   float64
	fresh    []candidate
	served   []candidate // already sent in this radio, so a last resort
	taken    int
}

// history is what a listener has heard, as song IDs.
type history struct {
	recent map[string]bool // sent in the last week
	served map[string]bool // sent in the current radio
	start  song            // the song the radio started from, if any
}

// songKey is equal for copies of one recording on different releases.
func songKey(s song) string {
	return s.mainArtist().ID + "|" + titleKey(s.Title)
}

// newPool orders an artist's songs by the song choice setting and drops the ones that must not play.
func newPool(artistID string, weight float64, songs []song, top []topSong, past history, set settings, rng *rand.Rand) *pool {
	ranks := make(map[string]int, len(top))
	for i, s := range top {
		ranks[s.ID] = i + 1
	}
	copies := map[string][]song{}
	var keys []string
	for _, s := range songs {
		key := songKey(s)
		if copies[key] == nil {
			keys = append(keys, key)
		}
		copies[key] = append(copies[key], s)
	}
	often := oftenPlayed(copies)

	p := &pool{artistID: artistID, weight: weight}
	startKey := ""
	if past.start.ID != "" {
		startKey = songKey(past.start)
	}
	for _, key := range keys {
		same := copies[key]
		if key == startKey || slices.ContainsFunc(same, func(s song) bool {
			return s.ID == past.start.ID || s.Rating == 1 || isSkipped(s.Title, set.skipWords)
		}) {
			continue
		}
		c := candidate{song: same[rng.IntN(len(same))], key: key}
		served := false
		for _, s := range same {
			if rank := ranks[s.ID]; rank > 0 && (c.rank == 0 || rank < c.rank) {
				c.rank, c.song = rank, s
			}
			c.recent = c.recent || past.recent[s.ID]
			served = served || past.served[s.ID]
		}
		c.weight = songWeight(same, c, often, set.songChoice)
		if served {
			p.served = append(p.served, c)
		} else {
			p.fresh = append(p.fresh, c)
		}
	}
	p.fresh = pickingOrder(p.fresh, set.songChoice, rng)
	p.served = pickingOrder(p.served, set.songChoice, rng)
	return p
}

// oftenPlayed returns the play count that puts a song in the artist's most played quarter, or 0 if
// nothing was played.
func oftenPlayed(copies map[string][]song) int64 {
	var plays []int64
	for _, same := range copies {
		plays = append(plays, totalPlays(same))
	}
	if len(plays) == 0 {
		return 0
	}
	slices.Sort(plays)
	return plays[len(plays)-(len(plays)+3)/4]
}

func totalPlays(same []song) int64 {
	var total int64
	for _, s := range same {
		total += s.PlayCount
	}
	return total
}

func songWeight(same []song, c candidate, often int64, choice string) float64 {
	weight := 1.0
	if choice != songChoiceRandom {
		rating, starred := 0, false
		for _, s := range same {
			rating = max(rating, s.Rating)
			starred = starred || s.Starred != ""
		}
		switch {
		case c.rank > 0 && c.rank <= 10:
			weight *= 3
		case c.rank > 10:
			weight *= 2
		}
		if starred {
			weight *= 2
		}
		switch rating {
		case 5:
			weight *= 2
		case 4:
			weight *= 1.5
		}
		if plays := totalPlays(same); plays > 0 && plays >= often {
			weight *= 1.5
		}
	}
	if c.recent {
		weight *= recentWeight
	}
	return weight
}

// pickingOrder puts candidates in a random order where heavier ones tend to come first. The popular
// choice puts top songs that weren't sent recently ahead of everything else.
func pickingOrder(candidates []candidate, choice string, rng *rand.Rand) []candidate {
	ordered := weightedOrder(candidates, func(c candidate) float64 { return c.weight }, rng)
	if choice == songChoicePopular {
		place := func(c candidate) int {
			if c.rank == 0 || c.recent {
				return math.MaxInt
			}
			return c.rank
		}
		slices.SortStableFunc(ordered, func(a, b candidate) int { return cmp.Compare(place(a), place(b)) })
	}
	return ordered
}

// weightedOrder shuffles items so that each place goes to an item in proportion to its weight among
// the items left.
func weightedOrder[T any](items []T, weight func(T) float64, rng *rand.Rand) []T {
	type draw struct {
		item T
		at   float64
	}
	draws := make([]draw, len(items))
	for i, item := range items {
		draws[i] = draw{item, rng.ExpFloat64() / weight(item)}
	}
	slices.SortFunc(draws, func(a, b draw) int { return cmp.Compare(a.at, b.at) })
	ordered := make([]T, len(items))
	for i, d := range draws {
		ordered[i] = d.item
	}
	return ordered
}

// closeness weighs similar artists by their place in the list: the closest counts three times as
// much as the last.
func closeness(place, count int, set settings) float64 {
	if !set.favourCloser || count < 2 {
		return 1
	}
	return closestWeight - (closestWeight-1)*float64(place)/float64(count-1)
}

type pick struct {
	song     song
	artistID string
}

// mixer fills a radio from pools without using a recording twice.
type mixer struct {
	count int
	used  map[string]bool
	picks []pick
	rng   *rand.Rand
}

func (m *mixer) short() int {
	return m.count - len(m.picks)
}

// dropUsed removes recordings already in the radio from the front of a list.
func (m *mixer) dropUsed(candidates []candidate) []candidate {
	for len(candidates) > 0 && m.used[candidates[0].key] {
		candidates = candidates[1:]
	}
	return candidates
}

func (m *mixer) add(p *pool, c candidate) {
	m.used[c.key] = true
	m.picks = append(m.picks, pick{c.song, p.artistID})
	p.taken++
}

// fillFrom adds up to count fresh songs from one pool.
func (m *mixer) fillFrom(p *pool, count int) {
	for ; count > 0; count-- {
		if p.fresh = m.dropUsed(p.fresh); len(p.fresh) == 0 {
			return
		}
		m.add(p, p.fresh[0])
		p.fresh = p.fresh[1:]
	}
}

// fillAcross adds fresh songs from many pools until the radio is full, with at most limit songs from
// each. When that isn't enough, it raises the limit until the pools run out.
func (m *mixer) fillAcross(pools []*pool, limit int) {
	for m.short() > 0 {
		var open []*pool
		left := false
		for _, p := range pools {
			if p.fresh = m.dropUsed(p.fresh); len(p.fresh) > 0 {
				left = true
				if p.taken < limit {
					open = append(open, p)
				}
			}
		}
		if !left {
			return
		}
		if len(open) == 0 {
			limit++
			continue
		}
		m.fillFrom(m.choose(open), 1)
	}
}

// choose picks a pool at random by weight. A pool with only recently sent songs left is less likely.
func (m *mixer) choose(pools []*pool) *pool {
	weight := func(p *pool) float64 {
		if p.fresh[0].recent {
			return p.weight * recentWeight
		}
		return p.weight
	}
	total := 0.0
	for _, p := range pools {
		total += weight(p)
	}
	at := m.rng.Float64() * total
	for _, p := range pools {
		if at -= weight(p); at < 0 {
			return p
		}
	}
	return pools[len(pools)-1]
}

// fillServed adds songs already sent in this radio, in random order.
func (m *mixer) fillServed(pools []*pool) {
	type choice struct {
		pool *pool
		candidate
	}
	var choices []choice
	for _, p := range pools {
		for _, c := range p.served {
			choices = append(choices, choice{p, c})
		}
	}
	for _, c := range weightedOrder(choices, func(c choice) float64 { return c.weight }, m.rng) {
		if m.short() <= 0 {
			return
		}
		if !m.used[c.key] {
			m.add(c.pool, c.candidate)
		}
	}
}

// buildMix picks count songs: the chosen artist's share, then similar artists. If that falls short it
// calls widen for more artists, then goes back to the chosen artist, then repeats songs from this radio.
func buildMix(count int, set settings, chosen *pool, similar []*pool, widen func() []*pool, rng *rand.Rand) []song {
	m := &mixer{count: count, used: map[string]bool{}, rng: rng}
	share, _ := set.split(count)
	m.fillFrom(chosen, share)
	m.fillAcross(similar, set.maxPerSimilar)
	if m.short() > 0 && set.secondHop {
		wider := widen()
		m.fillAcross(wider, set.maxPerSimilar)
		similar = append(similar, wider...)
	}
	m.fillFrom(chosen, m.short())
	m.fillServed(append([]*pool{chosen}, similar...))
	return spread(m.picks, rng)
}

// spread shuffles the picks so that an artist plays twice in a row only when they have too many songs
// to avoid it.
func spread(picks []pick, rng *rand.Rand) []song {
	rng.Shuffle(len(picks), func(i, j int) { picks[i], picks[j] = picks[j], picks[i] })
	waiting := map[string][]song{}
	var artists []string
	for _, p := range picks {
		if waiting[p.artistID] == nil {
			artists = append(artists, p.artistID)
		}
		waiting[p.artistID] = append(waiting[p.artistID], p.song)
	}
	songs := make([]song, 0, len(picks))
	last := ""
	for left := len(picks); left > 0; left-- {
		next := ""
		at := rng.IntN(max(left-len(waiting[last]), 1))
		for _, id := range artists {
			n := len(waiting[id])
			if id == last || n == 0 {
				continue
			}
			if 2*n > left {
				next = id // it needs every other place from here on
				break
			}
			if next == "" {
				if at -= n; at < 0 {
					next = id
				}
			}
		}
		if next == "" {
			next = last
		}
		songs = append(songs, waiting[next][0])
		waiting[next] = waiting[next][1:]
		last = next
	}
	return songs
}
