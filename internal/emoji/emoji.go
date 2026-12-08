// Package emoji knows the emoji by their :shortcode: names (the ones GitHub
// and Slack use) and finds them by name or by what they show.
package emoji

//go:generate sh -c "python3 gen.py emoji.json > data.go"

import (
	"sort"
	"strings"
)

// Emoji is one emoji: Names are its shortcodes (space separated, the main
// one first), Tags more words it's found by.
type Emoji struct {
	Char     string
	Names    string
	Tags     string
	Category int
}

// Name is the main shortcode, without colons.
func (e Emoji) Name() string {
	name, _, _ := strings.Cut(e.Names, " ")
	return name
}

// Categories are the picker's tabs, in Category order.
var Categories = []string{"Smileys", "People", "Nature", "Food", "Travel", "Activities", "Objects", "Symbols", "Flags"}

var byName = func() map[string]string {
	m := make(map[string]string, len(all)*2)
	for _, e := range all {
		for _, n := range strings.Fields(e.Names) {
			if _, taken := m[n]; !taken {
				m[n] = e.Char
			}
		}
	}
	return m
}()

// Lookup finds the emoji called name (no colons), as in :cry: -> 😢.
func Lookup(name string) (string, bool) {
	c, ok := byName[strings.ToLower(name)]
	return c, ok
}

// InCategory lists category c's emoji in their usual order.
func InCategory(c int) []Emoji {
	var out []Emoji
	for _, e := range all {
		if e.Category == c {
			out = append(out, e)
		}
	}
	return out
}

// Search finds emoji for query: exact names first, then names starting with
// it, names containing it, and last emoji tagged with a word starting with it
// (so "sad" finds 😢 too).
func Search(query string) []Emoji {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	type hit struct {
		e    Emoji
		rank int
		i    int
	}
	var hits []hit
	for i, e := range all {
		rank := -1
		for _, n := range strings.Fields(e.Names) {
			r := -1
			switch {
			case n == q:
				r = 0
			case strings.HasPrefix(n, q):
				r = 1
			case strings.Contains(n, "_"+q):
				r = 2 // a later word of the name: "tear" in smiling_face_with_tear
			case strings.Contains(n, q):
				r = 3
			}
			if r >= 0 && (rank < 0 || r < rank) {
				rank = r
			}
		}
		if rank < 0 {
			for _, t := range strings.Fields(e.Tags) {
				if strings.HasPrefix(t, q) {
					rank = 4
					break
				}
			}
		}
		if rank >= 0 {
			hits = append(hits, hit{e, rank, i})
		}
	}
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].rank != hits[b].rank {
			return hits[a].rank < hits[b].rank
		}
		return hits[a].i < hits[b].i
	})
	out := make([]Emoji, len(hits))
	for i, h := range hits {
		out[i] = h.e
	}
	return out
}
