// Package catalog resolves vehicle runs and reader station codes.
package catalog

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"
)

var operatingZone = time.FixedZone("UTC+08", 8*60*60)

type Alias struct {
	Code string    `json:"code"`
	Stop string    `json:"stop"`
	From time.Time `json:"from"`
}

type Run struct {
	ID      string    `json:"id"`
	Route   string    `json:"route"`
	Carrier string    `json:"carrier"`
	Vehicle string    `json:"vehicle"`
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	Stops   []string  `json:"stops"`
}

// Passage is an approved one-way walking link between two stops at a hub.
// It is usable only once its effective time has arrived at the alighting
// instant, and only while the boarding follows the alighting by at most
// MaxMinutes.
type Passage struct {
	FromStop   string    `json:"from_stop"`
	ToStop     string    `json:"to_stop"`
	From       time.Time `json:"from"`
	MaxMinutes int       `json:"max_minutes"`
}

type Catalog struct {
	Aliases  map[string][]Alias   `json:"aliases"`
	Runs     map[string]Run       `json:"runs"`
	Passages map[string][]Passage `json:"passages"`
}

func New() Catalog {
	return Catalog{
		Aliases:  make(map[string][]Alias),
		Runs:     make(map[string]Run),
		Passages: make(map[string][]Passage),
	}
}

func passageKey(from, to string) string { return from + "\x00" + to }

func ServiceDay(at time.Time) string {
	return at.In(operatingZone).Add(-4 * time.Hour).Format(time.DateOnly)
}

func (r Run) Position(stop string) int {
	return slices.Index(r.Stops, stop)
}

func (c *Catalog) PutAlias(a Alias) error {
	if a.Code == "" || a.Stop == "" || a.From.IsZero() {
		return errors.New("code, stop and effective time are required")
	}
	a.From = a.From.UTC()
	history := c.Aliases[a.Code]
	i := sort.Search(len(history), func(i int) bool { return !history[i].From.Before(a.From) })
	if i < len(history) && history[i].From.Equal(a.From) {
		history[i] = a
	} else {
		history = slices.Insert(history, i, a)
	}
	c.Aliases[a.Code] = history
	return nil
}

func (c Catalog) Resolve(code string, at time.Time) (string, bool) {
	history := c.Aliases[code]
	i := sort.Search(len(history), func(i int) bool { return history[i].From.After(at) })
	if i == 0 {
		return "", false
	}
	return history[i-1].Stop, true
}

// PutPassage publishes a one-way walking passage. Equal direction and start
// replace the previous record, mirroring alias publication.
func (c *Catalog) PutPassage(p Passage) error {
	if p.FromStop == "" || p.ToStop == "" || p.From.IsZero() ||
		p.FromStop == p.ToStop || p.MaxMinutes <= 0 || p.MaxMinutes > 24*60 {
		return errors.New("passage requires two distinct stops, an effective time and 1–1440 admitted minutes")
	}
	if c.Passages == nil {
		c.Passages = make(map[string][]Passage)
	}
	p.From = p.From.UTC()
	key := passageKey(p.FromStop, p.ToStop)
	history := c.Passages[key]
	i := sort.Search(len(history), func(i int) bool { return !history[i].From.Before(p.From) })
	if i < len(history) && history[i].From.Equal(p.From) {
		history[i] = p
	} else {
		history = slices.Insert(history, i, p)
	}
	c.Passages[key] = history
	return nil
}

// PassageAt reports the one-way passage from -> to that is already effective
// at the given instant. Callers then apply the passage's admitted minutes.
func (c Catalog) PassageAt(from, to string, at time.Time) (Passage, bool) {
	history := c.Passages[passageKey(from, to)]
	i := sort.Search(len(history), func(i int) bool { return history[i].From.After(at) })
	if i == 0 {
		return Passage{}, false
	}
	return history[i-1], true
}

func (c *Catalog) PutRun(r Run) error {
	if r.ID == "" || r.Route == "" || r.Carrier == "" || r.Vehicle == "" ||
		r.Start.IsZero() || !r.End.After(r.Start) || len(r.Stops) < 2 || len(r.Stops) > 500 {
		return errors.New("run requires identity, route, carrier, vehicle, increasing times and 2–500 stops")
	}
	seen := make(map[string]bool, len(r.Stops))
	for _, stop := range r.Stops {
		if stop == "" || seen[stop] {
			return fmt.Errorf("invalid or repeated stop %q", stop)
		}
		seen[stop] = true
	}
	r.Start, r.End = r.Start.UTC(), r.End.UTC()
	r.Stops = slices.Clone(r.Stops)
	c.Runs[r.ID] = r
	return nil
}
