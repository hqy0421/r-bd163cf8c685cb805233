// Package journey pairs taps and groups successive paid and transfer legs.
package journey

import (
	"time"

	"fareweave/internal/catalog"
	"fareweave/internal/events"
)

const TransferWindow = 90 * time.Minute

type Leg struct {
	Board  events.Assignment  `json:"board"`
	Alight *events.Assignment `json:"alight,omitempty"`
	Weight int                `json:"weight"`
}

type Journey struct {
	ID         string    `json:"id"`
	Card       string    `json:"card"`
	FirstAt    time.Time `json:"first_at"`
	ServiceDay string    `json:"service_day"`
	Paid       int64     `json:"paid_cents"`
	Legs       []Leg     `json:"legs"`
}

type Issue struct {
	TapID string `json:"tap_id"`
	Code  string `json:"code"`
}

type Result struct {
	Journeys []Journey `json:"journeys"`
	Issues   []Issue   `json:"issues"`
}

type cursor struct {
	index int
}

// Build pairs taps into journeys. The first boarding's 90-minute window always
// bounds a continuation. Within that window a zero-paid boarding joins the
// current journey when the previous leg ended at the same stop, or at a
// different stop when a one-way passage from that stop was already effective
// at the alighting instant and the alight-to-board gap stays inside the
// passage's admitted minutes.
func Build(c catalog.Catalog, rows []events.Assignment) Result {
	result := Result{Journeys: []Journey{}, Issues: []Issue{}}
	cards := make(map[string]cursor)
	for _, row := range rows {
		if row.Issue != "" {
			result.addIssue(row.Tap.ID, row.Issue)
			continue
		}
		current, known := cards[row.Tap.Card]
		if row.Tap.Kind == events.Alight {
			if !known {
				result.addIssue(row.Tap.ID, "missing_board")
				continue
			}
			j := &result.Journeys[current.index]
			leg := &j.Legs[len(j.Legs)-1]
			switch {
			case leg.Alight != nil || leg.Board.Tap.RunID != row.Tap.RunID:
				result.addIssue(row.Tap.ID, "missing_board")
			case !row.Tap.At.After(leg.Board.Tap.At) || row.Position <= leg.Board.Position:
				result.addIssue(row.Tap.ID, "invalid_alight_order")
			default:
				leg.Alight = &row
				leg.Weight = row.Position - leg.Board.Position
			}
			continue
		}

		if row.Tap.Paid > 0 {
			cards[row.Tap.Card] = cursor{index: len(result.Journeys)}
			result.Journeys = append(result.Journeys, Journey{
				ID: row.Tap.ID, Card: row.Tap.Card, FirstAt: row.Tap.At,
				ServiceDay: row.ServiceDay, Paid: row.Tap.Paid,
				Legs: []Leg{{Board: row, Weight: 1}},
			})
			continue
		}
		if known {
			j := &result.Journeys[current.index]
			previous := j.Legs[len(j.Legs)-1]
			if previous.Alight != nil && row.Tap.At.Sub(j.FirstAt) <= TransferWindow {
				sameStop := previous.Alight.Stop == row.Stop
				if sameStop {
					j.Legs = append(j.Legs, Leg{Board: row, Weight: 1})
					continue
				}
				// A different stop needs a one-way passage that was already
				// effective when the traveller alighted, and the gap between
				// the alight and this boarding must fall inside the range the
				// passage admits. The journey's first-tap window is unchanged.
				p, found := c.PassageAt(previous.Alight.Stop, row.Stop, previous.Alight.Tap.At)
				if found && row.Tap.At.Sub(previous.Alight.Tap.At) <= time.Duration(p.MaxMinutes)*time.Minute {
					j.Legs = append(j.Legs, Leg{Board: row, Weight: 1})
					continue
				}
			}
		}
		result.addIssue(row.Tap.ID, "unqualified_transfer")
	}
	for _, j := range result.Journeys {
		for _, leg := range j.Legs {
			if leg.Alight == nil {
				result.addIssue(leg.Board.Tap.ID, "missing_alight")
			}
		}
	}
	return result
}

func (r *Result) addIssue(tap, code string) {
	r.Issues = append(r.Issues, Issue{TapID: tap, Code: code})
}
