package main

import (
	"slices"
	"testing"
	"time"
)

var start = time.Date(2026, 4, 25, 14, 0, 0, 0, time.UTC)

func at(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }

// testGame is a path: base of 1 (node 1) - 2 - 3 - 4 - base of 2 (node 5), 60 minutes long.
// Team 3 has its base (node 6) next to node 3.
func testGame() *Game {
	g := &Game{Start: &start, Duration: 60,
		Teams: []Team{{ID: 1, Name: "Red", Color: "#FF0000", BaseID: 1}, {ID: 2, Name: "Blue", Color: "#0000FF", BaseID: 5}, {ID: 3, Name: "Black", Color: "#000000", BaseID: 6}},
		Nodes: []Node{
			{1, "A", 50, 15, []int{2}}, {2, "B", 50, 15, []int{3}}, {3, "C", 50, 15, []int{4}},
			{4, "D", 50, 15, []int{5}}, {5, "E", 50, 15, nil}, {6, "F", 50, 15, []int{3}}},
	}
	if err := g.normalize(); err != nil {
		panic(err)
	}
	return g
}

// scans makes a log of seconds, team, node.
func scans(list ...[3]int) (events []Event) {
	for i, s := range list {
		events = append(events, Event{ID: int64(i + 1), At: at(s[0]), Team: s[1], Node: s[2]})
	}
	return events
}

func TestReplay(t *testing.T) {
	const min = 60
	tests := []struct {
		name            string
		events          []Event
		now             int
		owner, attacker int // of node 3
		points          [3]int
	}{
		{"nothing", nil, 600, 0, 0, [3]int{}},
		{"before the minute is over", scans([3]int{0, 1, 3}), 59, 0, 1, [3]int{}},
		{"conquered", scans([3]int{0, 1, 3}), 60, 1, 0, [3]int{5}},
		{"almost a minute of holding", scans([3]int{0, 1, 3}), 119, 1, 0, [3]int{5}},
		{"a minute of holding", scans([3]int{0, 1, 3}), 120, 1, 0, [3]int{6}},
		{"scanning again does not restart the siege", scans([3]int{0, 1, 3}, [3]int{30, 1, 3}), 60, 1, 0, [3]int{5}},
		{"interrupted, the other team starts", scans([3]int{0, 1, 3}, [3]int{59, 2, 3}), 60, 0, 2, [3]int{}},
		{"the other team conquers", scans([3]int{0, 1, 3}, [3]int{59, 2, 3}), 119, 2, 0, [3]int{0, 5}},
		{"defended", scans([3]int{0, 1, 3}, [3]int{100, 2, 3}, [3]int{130, 1, 3}), 200, 1, 0, [3]int{7}},
		{"holding counts during a siege", scans([3]int{0, 1, 3}, [3]int{100, 2, 3}), 159, 1, 2, [3]int{6}},
		{"scan just when the siege ends is a new siege", scans([3]int{0, 1, 3}, [3]int{60, 2, 3}), 60, 1, 2, [3]int{5}},
		// Lost at 200, reconquered at 320: two minutes without the node.
		{"reconquered after 2 minutes", scans([3]int{0, 1, 3}, [3]int{140, 2, 3}, [3]int{260, 1, 3}), 320, 1, 0, [3]int{5 + 2 + 2, 5 + 2}},
		{"reconquered after 4:59", scans([3]int{0, 1, 3}, [3]int{140, 2, 3}, [3]int{439, 1, 3}), 499, 1, 0, [3]int{5 + 2 + 4, 5 + 4}},
		{"reconquered after 20 minutes", scans([3]int{0, 1, 3}, [3]int{140, 2, 3}, [3]int{1340, 1, 3}), 1400, 1, 0, [3]int{5 + 2 + 5, 5 + 20}},
		// Red lost it at 120, then Black took it from Blue at 180, and Red has it back at 240.
		{"the loss is remembered over another team", scans([3]int{0, 1, 3}, [3]int{60, 2, 3}, [3]int{120, 3, 3}, [3]int{180, 1, 3}), 240, 1, 0, [3]int{5 + 1 + 2, 5 + 1, 5 + 1}},
		// Held from 60 to 3600 is 59 minutes. Bonus is for node 3, not for the base.
		{"end", scans([3]int{0, 1, 3}), 60 * min, 1, 0, [3]int{5 + 59 + 10}},
		{"nothing changes after the end", scans([3]int{0, 1, 3}, [3]int{3650, 2, 3}), 90 * min, 1, 0, [3]int{5 + 59 + 10}},
		{"siege over exactly at the end counts", scans([3]int{3540, 1, 3}), 60 * min, 1, 0, [3]int{5 + 10}},
		{"siege unfinished at the end", scans([3]int{3541, 1, 3}), 61 * min, 0, 0, [3]int{}},
		{"cancelled siege", scans([3]int{0, 1, 3}, [3]int{30, 0, 3}), 60, 0, 0, [3]int{}},
		{"cancelled siege of an owned node", scans([3]int{0, 1, 3}, [3]int{70, 2, 3}, [3]int{80, 0, 3}), 180, 1, 0, [3]int{7}},
		{"scans before the start and of bases are ignored", scans([3]int{-10, 1, 3}, [3]int{0, 2, 1}), 600, 0, 0, [3]int{}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			s := Replay(testGame(), test.events, at(test.now))
			if n := s.Nodes[3]; n.Owner != test.owner || n.Attacker != test.attacker {
				t.Errorf("owner %d, attacker %d; want %d, %d", n.Owner, n.Attacker, test.owner, test.attacker)
			}
			if got := [3]int{s.Points[1], s.Points[2], s.Points[3]}; got != test.points {
				t.Errorf("points %v, want %v", got, test.points)
			}
			if s.Nodes[1].Owner != 1 {
				t.Error("base changed its owner")
			}
		})
	}
}

func TestBeforeStart(t *testing.T) {
	s := Replay(testGame(), nil, at(-1))
	if s.Nodes[1].Owner != 1 || s.Nodes[2].Owner != 0 || len(s.Changes) != 0 {
		t.Errorf("wrong state before the game: %+v", s)
	}
}

func TestCanReach(t *testing.T) {
	g := testGame()
	owners := func(two, three, four int) map[int]NodeState {
		return map[int]NodeState{1: {Owner: 1}, 2: {Owner: two}, 3: {Owner: three}, 4: {Owner: four}, 5: {Owner: 2}, 6: {Owner: 3}}
	}
	tests := []struct {
		name         string
		nodes        map[int]NodeState
		team, target int
		want         bool
	}{
		{"next to the base", owners(0, 0, 0), 1, 2, true},
		{"too far", owners(0, 0, 0), 1, 3, false},
		{"through own node", owners(1, 0, 0), 1, 3, true},
		{"through a node of others", owners(2, 0, 0), 1, 3, false},
		{"own connected", owners(1, 1, 0), 1, 3, true},
		{"own disconnected", owners(2, 1, 0), 1, 3, false},
		{"next to own disconnected", owners(0, 1, 0), 1, 4, false},
		{"cut off, but still next to the base", owners(2, 1, 0), 1, 2, true},
	}
	for _, test := range tests {
		if got := canReach(g, test.nodes, test.team, test.target); got != test.want {
			t.Errorf("%s: got %v", test.name, got)
		}
	}
	g.Teams[0].BaseID = 0
	if canReach(g, owners(0, 0, 0), 1, 2) {
		t.Error("a team without a base can reach a node")
	}
}

func TestPause(t *testing.T) {
	g := testGame()
	to := at(400)
	g.Pauses = []Pause{{at(100), &to}} // five minutes
	for _, test := range []struct{ wall, played int }{{50, 50}, {100, 100}, {250, 100}, {400, 100}, {401, 101}, {-10, -10}} {
		if got := g.played(at(test.wall)); got != time.Duration(test.played)*time.Second {
			t.Errorf("played at %d: %v, want %d s", test.wall, got, test.played)
		}
	}
	for _, test := range []struct{ played, wall int }{{50, 50}, {100, 100}, {101, 401}} {
		if got := g.wall(time.Duration(test.played) * time.Second); !got.Equal(at(test.wall)) {
			t.Errorf("wall for %d: %v", test.played, got.Sub(start))
		}
	}
	// The siege from 70 has 30 s before the pause and 30 s after it.
	events := scans([3]int{70, 1, 3})
	if n := Replay(g, events, at(429)).Nodes[3]; n.Owner != 0 || n.Attacker != 1 {
		t.Errorf("before the siege ends: %+v", n)
	}
	s := Replay(g, events, at(430))
	if s.Nodes[3].Owner != 1 || s.Points[1] != 5 {
		t.Errorf("after the siege: %+v %v", s.Nodes[3], s.Points)
	}
	// The game is five minutes longer, and nobody gets more points for it.
	if phase, left := g.phase(at(3600)); phase != "running" || left != 5*time.Minute {
		t.Errorf("phase %s, %v", phase, left)
	}
	if phase, _ := g.phase(at(3900)); phase != "ended" {
		t.Error("the game did not end:", phase)
	}
	if got, want := Replay(g, events, at(3900)).Points, Replay(testGame(), events, at(3600)).Points; got[1] != want[1] {
		t.Errorf("points with a pause %v, without %v", got, want)
	}
	g.Pauses = append(g.Pauses, Pause{From: at(500)}) // not over yet
	if phase, left := g.phase(at(100000)); phase != "paused" || left != 3400*time.Second {
		t.Errorf("phase %s, %v", phase, left)
	}
	if err := g.normalize(); err != nil {
		t.Error(err)
	}
	g.Pauses[1].From = at(300)
	if g.normalize() == nil {
		t.Error("overlapping pauses are accepted")
	}
}

func TestRevivalsDoNotAffectTheGame(t *testing.T) {
	events := scans([3]int{0, 1, 3}, [3]int{10, 1, 1}, [3]int{20, 2, 5}, [3]int{30, 1, 1})
	s := Replay(testGame(), events, at(600))
	if len(s.Revivals) != 3 || s.Revivals[1] != (Revival{20 * time.Second, 2, 0}) || s.Kinds[2] != "revived" {
		t.Errorf("revivals: %+v", s.Revivals)
	}
	if want := Replay(testGame(), events[:1], at(600)); s.Points[1] != want.Points[1] || s.Nodes[3] != want.Nodes[3] {
		t.Error("revivals changed the game")
	}
}

func ids(events []Event) (out []int64) {
	for _, e := range events {
		out = append(out, e.ID)
	}
	return out
}

func TestWithoutEvent(t *testing.T) {
	g := testGame()
	g.node(2).Neighbors, g.node(6).Neighbors = []int{1, 3, 6}, []int{2, 3} // Black can reach B

	// Red goes A - B - C - D. Without B it could not have C nor D.
	log := scans([3]int{0, 1, 2}, [3]int{100, 1, 3}, [3]int{110, 2, 5}, [3]int{200, 1, 4}, [3]int{300, 2, 4})
	if got := ids(withoutEvent(g, log, 1, at(400))); !slices.Equal(got, []int64{3, 5}) {
		t.Errorf("later scans were not left out: %v", got)
	}
	if got := ids(withoutEvent(g, log, 4, at(400))); !slices.Equal(got, []int64{1, 2, 3, 5}) {
		t.Errorf("too much was left out: %v", got)
	}
	if got := ids(withoutEvent(g, log, 3, at(400))); !slices.Equal(got, []int64{1, 2, 4, 5}) {
		t.Errorf("deleting a revival: %v", got)
	}

	// Black conquers B at 130, which cancels the siege of C by Red. Without that the siege goes on.
	log = scans([3]int{0, 1, 2}, [3]int{70, 3, 2}, [3]int{100, 1, 3})
	log = append(log, lostSieges(g, log, at(100), at(200))...)
	if len(log) != 4 || log[3].Team != 0 || !log[3].At.Equal(at(130)) {
		t.Fatalf("siege was not cancelled: %+v", log)
	}
	log[3].ID = 4
	after := withoutEvent(g, log, 2, at(200))
	if !slices.Equal(ids(after), []int64{1, 3}) || Replay(g, after, at(200)).Nodes[3].Owner != 1 {
		t.Errorf("cancelled siege did not come back: %+v", after)
	}

	e := deletionEffect(g, log, after, 2, at(200))
	if e.Owners[2] != [2]int{3, 1} || e.Owners[3] != [2]int{0, 1} || e.Points[3] != [2]int{6, 0} || len(e.Removed) != 0 || e.Points[2] != [2]int{} {
		t.Errorf("effect: %+v", e)
	}
	log = scans([3]int{0, 1, 2}, [3]int{100, 1, 3})
	if e := deletionEffect(g, log, withoutEvent(g, log, 1, at(200)), 1, at(200)); len(e.Removed) != 1 || e.Removed[0].ID != 2 {
		t.Errorf("effect: %+v", e)
	}
}
