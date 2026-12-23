package main

import (
	"cmp"
	"slices"
	"time"
)

// The rules of the game.
const (
	captureTime   = time.Minute // from the scan until the node is conquered
	capturePoints = 5           // for conquering; at most this much for reconquering
	bonusPerNode  = 10          // for every node held at the end, except for bases
)

// Event is one accepted scan: a team started a siege of a node, or stopped someone
// else's. Everything else (owners, points, statistics) is computed from these. Team 0 means
// that the siege was cancelled, because the attacker lost the connection with its base.
// A scan of the team's own base is a revival, which is only for statistics.
type Event struct {
	ID       int64     `json:"id"`
	At       time.Time `json:"timestamp"`
	Team     int       `json:"team_id"`
	Node     int       `json:"node_id"`
	Scan     string    `json:"scan_id,omitempty"` // made by the phone, to recognize a scan sent twice
	Player   string    `json:"player,omitempty"`
	Distance *float64  `json:"distance,omitempty"` // of the phone from the node in meters, nil if not known
	Accuracy *float64  `json:"accuracy,omitempty"` // of the location in meters
	Killer   int       `json:"killer,omitempty"`   // of a revival: the team which killed the player, 0 if not known
}

// All times in the state are game time: how long the game has been played, without pauses.

type NodeState struct {
	Owner      int // team id, 0 if none
	Attacker   int // team id, 0 if nobody is conquering the node
	AttackedAt time.Duration
}

// Change says that a node has a new owner or attacker since the given time.
type Change struct {
	At                    time.Duration
	Node, Owner, Attacker int
}

type Score struct {
	At           time.Duration
	Team, Points int
}

type Revival struct {
	At           time.Duration
	Team, Killer int
}

type State struct {
	Nodes    map[int]NodeState
	Points   map[int]int
	Changes  []Change // these are ordered by time
	Scores   []Score
	Revivals []Revival
	Kinds    map[int64]string // what each event did: siege, interrupted, defended, cancelled, revived, nothing
}

type nodeEvent struct {
	id   int64
	at   time.Duration
	team int
}

// Replay computes the state of the game at the given time from the event log.
// Events have to be ordered by time. Those outside of the game time, and those of
// teams and nodes which do not exist, are ignored.
func Replay(g *Game, events []Event, now time.Time) State {
	s := State{Nodes: map[int]NodeState{}, Points: map[int]int{}, Kinds: map[int64]string{}}
	bases := g.bases()
	for _, t := range g.Teams {
		s.Points[t.ID] = 0
	}
	for _, n := range g.Nodes {
		s.Nodes[n.ID] = NodeState{Owner: bases[n.ID]}
	}
	if g.Start == nil || now.Before(*g.Start) {
		return s
	}
	end := g.length()
	played := min(g.played(now), end)
	ended := played == end

	byNode := map[int][]nodeEvent{}
	for _, e := range events {
		at := g.played(e.At)
		if at < 0 || at > played || (ended && at == end) || (e.Team != 0 && g.team(e.Team) == nil) {
			continue
		}
		if base := bases[e.Node]; base == 0 {
			byNode[e.Node] = append(byNode[e.Node], nodeEvent{e.ID, at, e.Team})
		} else if base == e.Team {
			s.Revivals = append(s.Revivals, Revival{at, e.Team, e.Killer})
			s.Kinds[e.ID] = "revived"
		}
	}
	for _, n := range g.Nodes {
		if base := bases[n.ID]; base != 0 {
			s.Changes = append(s.Changes, Change{0, n.ID, base, 0})
			continue
		}
		s.Nodes[n.ID] = s.replayNode(n.ID, byNode[n.ID], played, ended)
		if owner := s.Nodes[n.ID].Owner; ended && owner != 0 {
			s.Scores = append(s.Scores, Score{end, owner, bonusPerNode})
		}
	}

	slices.SortStableFunc(s.Changes, func(a, b Change) int { return cmp.Compare(a.At, b.At) })
	slices.SortStableFunc(s.Scores, func(a, b Score) int { return cmp.Compare(a.At, b.At) })
	for _, p := range s.Scores {
		s.Points[p.Team] += p.Points
	}
	return s
}

// replayNode goes through the history of one node, which does not depend on the others nor
// on edges: whether a team can reach the node is checked during the game, see App.scan and
// lostSieges.
func (s *State) replayNode(id int, events []nodeEvent, now time.Duration, ended bool) NodeState {
	var n NodeState
	var ownedSince time.Duration
	lostAt := map[int]time.Duration{} // when each team lost this node the last time

	changed := func(at time.Duration) {
		s.Changes = append(s.Changes, Change{at, id, n.Owner, n.Attacker})
	}
	// scoreHolding gives the owner a point for every whole minute.
	scoreHolding := func(until time.Duration) {
		if n.Owner == 0 {
			return
		}
		for t := ownedSince + time.Minute; t <= until; t += time.Minute {
			s.Scores = append(s.Scores, Score{t, n.Owner, 1})
		}
	}
	// finishSiege lets the attacker have the node if the siege was over by the given time.
	finishSiege := func(by time.Duration) {
		at := n.AttackedAt + captureTime
		if n.Attacker == 0 || at > by {
			return
		}
		scoreHolding(at)
		if n.Owner != 0 {
			lostAt[n.Owner] = at
		}
		points := capturePoints
		if lost, ok := lostAt[n.Attacker]; ok {
			points = min(points, int((at-lost)/time.Minute))
		}
		s.Scores = append(s.Scores, Score{at, n.Attacker, points})
		n, ownedSince = NodeState{Owner: n.Attacker}, at
		changed(at)
	}

	for _, e := range events {
		finishSiege(e.at)
		kind := "siege"
		switch {
		case e.team == n.Attacker, n.Attacker == 0 && e.team == n.Owner, n.Attacker == 0 && e.team == 0:
			s.Kinds[e.id] = "nothing"
			continue
		case e.team == 0:
			kind = "cancelled"
			n.Attacker, n.AttackedAt = 0, 0
		case e.team == n.Owner:
			kind = "defended"
			n.Attacker, n.AttackedAt = 0, 0
		default:
			if n.Attacker != 0 {
				kind = "interrupted"
			}
			n.Attacker, n.AttackedAt = e.team, e.at
		}
		s.Kinds[e.id] = kind
		changed(e.at)
	}
	finishSiege(now)
	scoreHolding(now)
	if ended && n.Attacker != 0 { // the siege did not make it
		n.Attacker, n.AttackedAt = 0, 0
		changed(now)
	}
	return n
}

// canReach says whether the team may conquer or defend the node: it has to be connected
// with the base of the team through nodes of the team.
func canReach(g *Game, nodes map[int]NodeState, team, target int) bool {
	t := g.team(team)
	if t == nil || t.BaseID == 0 {
		return false
	}
	seen := map[int]bool{t.BaseID: true}
	for queue := []int{t.BaseID}; len(queue) > 0; queue = queue[1:] {
		for _, next := range g.node(queue[0]).Neighbors {
			if next == target {
				return true
			}
			if !seen[next] && nodes[next].Owner == team {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	return target == t.BaseID
}

// lostSieges returns events which cancel sieges of teams without a connection to their base.
// The connection is lost when someone conquers a node, so it looks at every such moment after
// checked, and at the present, for what happened while the server was not running.
func lostSieges(g *Game, events []Event, checked, now time.Time) (lost []Event) {
	events = slices.Clip(events) // appending makes a copy
	for {
		at, state := now, Replay(g, events, now)
		for _, c := range state.Changes {
			if when := g.wall(c.At); c.Attacker == 0 && when.After(checked) && when.Before(now) {
				at, state = when, Replay(g, events, when)
				break
			}
		}
		for _, n := range g.Nodes {
			attacker := state.Nodes[n.ID].Attacker
			if attacker != 0 && !canReach(g, state.Nodes, attacker, n.ID) {
				e := Event{At: at, Node: n.ID}
				lost, events = append(lost, e), append(events, e)
			}
		}
		if at.Equal(now) {
			return lost
		}
		checked = at
	}
}

// withoutEvent returns the log as if the given scan had never happened. Later scans of nodes
// which the team would not have reached are left out too, and sieges are cancelled anew.
// New events have no ID.
func withoutEvent(g *Game, events []Event, id int64, now time.Time) []Event {
	i := slices.IndexFunc(events, func(e Event) bool { return e.ID == id })
	if i < 0 {
		return events
	}
	bases := g.bases()
	if bases[events[i].Node] != 0 { // a revival changes nothing
		return slices.Delete(slices.Clone(events), i, i+1)
	}
	kept, checked := slices.Clone(events[:i]), events[i].At
	for _, e := range events[i+1:] {
		if e.Team == 0 {
			continue
		}
		if bases[e.Node] == 0 {
			kept = append(kept, lostSieges(g, kept, checked, e.At)...)
			checked = e.At
			if !canReach(g, Replay(g, kept, e.At).Nodes, e.Team, e.Node) {
				continue
			}
		}
		kept = append(kept, e)
	}
	return append(kept, lostSieges(g, kept, checked, now)...)
}
