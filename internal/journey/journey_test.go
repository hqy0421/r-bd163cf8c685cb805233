package journey

import (
	"testing"
	"time"

	"fareweave/internal/catalog"
	"fareweave/internal/events"
)

func hhmm(day, hour, minute int) time.Time {
	return time.Date(2026, 2, day, hour, minute, 0, 0, time.FixedZone("UTC+08", 8*60*60))
}

func paidBoard(id string, when time.Time, stop string, pos int) events.Assignment {
	return events.Assignment{
		Tap:      events.Tap{ID: id, Card: "c1", RunID: "R1", At: when, Kind: events.Board, Paid: 500},
		Stop:     stop,
		Position: pos,
		Carrier:  "alder",
	}
}

func freeBoard(id string, when time.Time, stop string, pos int) events.Assignment {
	return events.Assignment{
		Tap:      events.Tap{ID: id, Card: "c1", RunID: "R2", At: when, Kind: events.Board},
		Stop:     stop,
		Position: pos,
		Carrier:  "birch",
	}
}

func stopAlight(id string, when time.Time, stop string, pos int) events.Assignment {
	return events.Assignment{
		Tap:      events.Tap{ID: id, Card: "c1", RunID: "R1", At: when, Kind: events.Alight},
		Stop:     stop,
		Position: pos,
	}
}

func catalogWith(passages ...catalog.Passage) catalog.Catalog {
	c := catalog.New()
	for _, p := range passages {
		if err := c.PutPassage(p); err != nil {
			panic(err)
		}
	}
	return c
}

func joined(t *testing.T, c catalog.Catalog, rows []events.Assignment) bool {
	t.Helper()
	built := Build(c, rows)
	if len(built.Journeys) != 1 {
		return false
	}
	return len(built.Journeys[0].Legs) == 2
}

// A one-way passage already effective at the alight lets a zero-paid board at
// a different stop join while the alight-to-board gap stays admitted.
func TestPassageJoinsAcrossStops(t *testing.T) {
	c := catalogWith(catalog.Passage{FromStop: "platform", ToStop: "annex", From: hhmm(1, 0, 0), MaxMinutes: 30})
	rows := []events.Assignment{
		paidBoard("first", hhmm(1, 3, 0), "start", 0),
		stopAlight("exit", hhmm(1, 3, 30), "platform", 2),
		freeBoard("second", hhmm(1, 3, 45), "annex", 0),
	}
	if !joined(t, c, rows) {
		t.Fatalf("expected passage continuation, got %+v", Build(c, rows))
	}
}

// Without a published passage the different-stop board does not join.
func TestDifferentStopWithoutPassageIsRejected(t *testing.T) {
	rows := []events.Assignment{
		paidBoard("first", hhmm(1, 3, 0), "start", 0),
		stopAlight("exit", hhmm(1, 3, 30), "platform", 2),
		freeBoard("second", hhmm(1, 3, 45), "annex", 0),
	}
	built := Build(catalog.New(), rows)
	if len(built.Journeys) != 1 || len(built.Journeys[0].Legs) != 1 {
		t.Fatalf("unexpected journeys: %+v", built)
	}
	if len(built.Issues) != 1 || built.Issues[0].Code != "unqualified_transfer" {
		t.Fatalf("expected unqualified_transfer, got %+v", built.Issues)
	}
}

// The passage is directional: a reverse pairing does not qualify.
func TestPassageIsDirectional(t *testing.T) {
	c := catalogWith(catalog.Passage{FromStop: "platform", ToStop: "annex", From: hhmm(1, 0, 0), MaxMinutes: 30})
	rows := []events.Assignment{
		paidBoard("first", hhmm(1, 3, 0), "start", 0),
		stopAlight("exit", hhmm(1, 3, 30), "annex", 2),
		freeBoard("second", hhmm(1, 3, 45), "platform", 0),
	}
	if joined(t, c, rows) {
		t.Fatal("reverse direction should not join")
	}
}

// A passage that becomes effective only after the alight does not count.
func TestPassageNotYetEffectiveAtAlight(t *testing.T) {
	c := catalogWith(catalog.Passage{FromStop: "platform", ToStop: "annex", From: hhmm(1, 3, 40), MaxMinutes: 30})
	rows := []events.Assignment{
		paidBoard("first", hhmm(1, 3, 0), "start", 0),
		stopAlight("exit", hhmm(1, 3, 30), "platform", 2),
		freeBoard("second", hhmm(1, 3, 45), "annex", 0),
	}
	if joined(t, c, rows) {
		t.Fatal("passage published after the alight must not qualify")
	}
}

// The alight-to-board gap must fall inside the admitted minutes.
func TestPassageGapBeyondAdmittedMinutes(t *testing.T) {
	c := catalogWith(catalog.Passage{FromStop: "platform", ToStop: "annex", From: hhmm(1, 0, 0), MaxMinutes: 10})
	rows := []events.Assignment{
		paidBoard("first", hhmm(1, 3, 0), "start", 0),
		stopAlight("exit", hhmm(1, 3, 30), "platform", 2),
		freeBoard("second", hhmm(1, 3, 45), "annex", 0),
	}
	if joined(t, c, rows) {
		t.Fatal("gap beyond admitted minutes should not join")
	}
}

// A passage qualifies the station change only; the first boarding's 90-minute
// window still bounds the whole journey.
func TestPassageDoesNotExtendJourneyWindow(t *testing.T) {
	c := catalogWith(catalog.Passage{FromStop: "platform", ToStop: "annex", From: hhmm(1, 0, 0), MaxMinutes: 120})
	rows := []events.Assignment{
		paidBoard("first", hhmm(1, 3, 0), "start", 0),
		stopAlight("exit", hhmm(1, 4, 20), "platform", 2),
		freeBoard("second", hhmm(1, 4, 40), "annex", 0),
	}
	if joined(t, c, rows) {
		t.Fatal("journey window from first boarding should reject this continuation")
	}
}

// Same-stop continuations remain valid without any passage.
func TestSameStopNeedsNoPassage(t *testing.T) {
	rows := []events.Assignment{
		paidBoard("first", hhmm(1, 3, 0), "start", 0),
		stopAlight("exit", hhmm(1, 3, 30), "annex", 2),
		freeBoard("second", hhmm(1, 3, 45), "annex", 0),
	}
	if !joined(t, catalog.New(), rows) {
		t.Fatal("same-stop continuation should join")
	}
}
