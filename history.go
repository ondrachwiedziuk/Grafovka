package main

import (
	"cmp"
	"context"
	"math"
	"net/http"
	"slices"
	"time"
)

// The log for the admin: suspicious scans, deleting of one scan, and archived games.

// maxDistance is how far from the node a scan is not suspicious, in meters. GPS is often less
// precise than that, so it only marks the scan for the admin.
const maxDistance = 10

const locationDelay = 30 * time.Second // the location can come this long after the scan

func (l location) valid() bool {
	return l.Lat >= -90 && l.Lat <= 90 && l.Lon >= -180 && l.Lon <= 180 && l.Accuracy >= 0
}

// distance from the node in meters, by the haversine formula.
func (l location) distance(n Node) float64 {
	const earth, radian = 6371000, math.Pi / 180
	sinLat, sinLon := math.Sin((n.Lat-l.Lat)*radian/2), math.Sin((n.Lon-l.Lon)*radian/2)
	h := sinLat*sinLat + math.Cos(l.Lat*radian)*math.Cos(n.Lat*radian)*sinLon*sinLon
	return 2 * earth * math.Asin(math.Min(1, math.Sqrt(h)))
}

// postLocation adds the location to a scan, if the phone did not know it when scanning.
func (a *App) postLocation(r *http.Request) (any, error) {
	in, err := decode[struct {
		Scan string `json:"scan_id"`
		location
	}](r)
	if err != nil {
		return nil, err
	}
	a.writing.Lock()
	defer a.writing.Unlock()
	i := slices.IndexFunc(a.events, func(e Event) bool { return e.Scan == in.Scan })
	if in.Scan == "" || i < 0 || !in.valid() || a.events[i].Distance != nil || a.now().Sub(a.events[i].At) > locationDelay {
		return nil, userErrorf("K tomuto skenu nelze přidat polohu.")
	}
	node := a.game.node(a.events[i].Node)
	if node == nil {
		return nil, errNotFound
	}
	distance := in.distance(*node)
	ctx, cancel := dbContext(r.Context())
	defer cancel()
	if err := a.store.SetLocation(ctx, a.events[i].ID, distance, in.Accuracy); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = slices.Clone(a.events) // others may be reading the old one
	a.events[i].Distance, a.events[i].Accuracy = &distance, &in.Accuracy
	a.logVersion++
	return struct{}{}, nil
}

const killerDelay = 10 * time.Minute // how long after the revival the player can answer

// postKiller adds to a revival which team killed the player.
func (a *App) postKiller(r *http.Request) (any, error) {
	in, err := decode[struct {
		Scan   string `json:"scan_id"`
		Killer int    `json:"killer"`
	}](r)
	if err != nil {
		return nil, err
	}
	a.writing.Lock()
	defer a.writing.Unlock()
	i := slices.IndexFunc(a.events, func(e Event) bool { return e.Scan == in.Scan })
	if in.Scan == "" || i < 0 || a.game.bases()[a.events[i].Node] != a.events[i].Team || a.now().Sub(a.events[i].At) > killerDelay {
		return nil, userErrorf("K tomuto oživení už nelze doplnit, kdo tě zabil.")
	}
	if err := a.member(r, a.events[i].Team); err != nil {
		return nil, err
	}
	if in.Killer == a.events[i].Team || a.game.team(in.Killer) == nil {
		return nil, userErrorf("Vyber jiný tým než svůj.")
	}
	ctx, cancel := dbContext(r.Context())
	defer cancel()
	if err := a.store.SetKiller(ctx, a.events[i].ID, in.Killer); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = slices.Clone(a.events) // others may be reading the old one
	a.events[i].Killer = in.Killer
	a.logVersion++
	return struct{}{}, nil
}

type logEntry struct {
	Event
	Time       int    `json:"time"` // of the game, in seconds
	Kind       string `json:"kind"` // see State.Kinds
	Suspicious bool   `json:"suspicious"`
}

func logEntries(g *Game, events []Event, now time.Time) []logEntry {
	kinds := Replay(g, events, now).Kinds
	out := []logEntry{}
	for _, e := range events {
		entry := logEntry{Event: e, Kind: cmp.Or(kinds[e.ID], "nothing"), Suspicious: e.Distance != nil && *e.Distance > maxDistance}
		if g.Start != nil {
			entry.Time = int(g.played(e.At) / time.Second)
		}
		out = append(out, entry)
	}
	return out
}

func (a *App) getLog(*http.Request) (any, error) {
	snap, _ := a.snapshot()
	return logEntries(snap.Game, snap.Events, snap.Saved), nil
}

// effect is what deleting of a scan would do.
type effect struct {
	Points  map[int][2]int `json:"points"`  // team: before and after, only of those which change
	Owners  map[int][2]int `json:"owners"`  // node: team before and after
	Sieges  map[int][2]int `json:"sieges"`  // node: attacker before and after
	Removed []logEntry     `json:"removed"` // later scans which would not have been possible
}

func deletionEffect(g *Game, before, after []Event, id int64, now time.Time) effect {
	x, y := Replay(g, before, now), Replay(g, after, now)
	out := effect{map[int][2]int{}, map[int][2]int{}, map[int][2]int{}, []logEntry{}}
	for team, points := range x.Points {
		if points != y.Points[team] {
			out.Points[team] = [2]int{points, y.Points[team]}
		}
	}
	for node, n := range x.Nodes {
		if m := y.Nodes[node]; n.Owner != m.Owner {
			out.Owners[node] = [2]int{n.Owner, m.Owner}
		}
		if m := y.Nodes[node]; n.Attacker != m.Attacker {
			out.Sieges[node] = [2]int{n.Attacker, m.Attacker}
		}
	}
	for _, e := range logEntries(g, before, now) {
		if e.Team != 0 && e.ID != id && !hasEvent(after, e.ID) {
			out.Removed = append(out.Removed, e)
		}
	}
	return out
}

func hasEvent(events []Event, id int64) bool {
	return slices.ContainsFunc(events, func(e Event) bool { return e.ID == id })
}

// deletable finds a scan. Cancelled sieges cannot be deleted, as they follow from scans.
func deletable(events []Event, id int64) error {
	i := slices.IndexFunc(events, func(e Event) bool { return e.ID == id })
	if i < 0 {
		return errNotFound
	}
	if events[i].Team == 0 {
		return userErrorf("Zrušené obléhání smazat nelze, plyne z ostatních skenů.")
	}
	return nil
}

func (a *App) getEffect(r *http.Request) (any, error) {
	snap, _ := a.snapshot()
	id := int64(pathID(r))
	if err := deletable(snap.Events, id); err != nil {
		return nil, err
	}
	after := withoutEvent(snap.Game, snap.Events, id, snap.Saved)
	return deletionEffect(snap.Game, snap.Events, after, id, snap.Saved), nil
}

func (a *App) deleteEvent(r *http.Request) error {
	a.saveBackup() // it cannot be undone otherwise
	a.writing.Lock()
	defer a.writing.Unlock()
	id := int64(pathID(r))
	if err := deletable(a.events, id); err != nil {
		return err
	}
	now := a.logTime()
	after := withoutEvent(a.game, a.events, id, now)
	var remove []int64
	for _, e := range a.events {
		if !hasEvent(after, e.ID) {
			remove = append(remove, e.ID)
		}
	}
	var add []Event
	var added []int // indexes of the new ones
	for i, e := range after {
		if e.ID == 0 {
			add, added = append(add, e), append(added, i)
		}
	}
	ctx, cancel := dbContext(r.Context())
	defer cancel()
	ids, err := a.store.ReplaceEvents(ctx, remove, add)
	if err != nil {
		return err
	}
	for i, index := range added {
		after[index].ID = ids[i]
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events, a.checked = after, now
	a.logVersion++
	a.publish()
	return nil
}

// Snapshot is the whole game at one moment. It is the format of backups and of archived games.
type Snapshot struct {
	Saved    time.Time `json:"saved"`
	Game     *Game     `json:"game"`
	Events   []Event   `json:"events"`
	Messages []Message `json:"messages"`
}

// postArchive saves the game to the archive and starts from the beginning.
func (a *App) postArchive(r *http.Request) error {
	in, err := decode[struct {
		Name string `json:"name"`
	}](r)
	if err != nil {
		return err
	}
	name := shorten(clean(in.Name), 60)
	if name == "" {
		return userErrorf("Pojmenuj hru, ať ji v archivu poznáš.")
	}
	a.saveBackup()
	return a.startOver(r.Context(), func(ctx context.Context, snap Snapshot) error { return a.store.Archive(ctx, name, snap) })
}

// deleteGame starts from the beginning without the archive, which is useful after testing.
func (a *App) deleteGame(r *http.Request) error {
	if !a.saveBackup() {
		return userError{http.StatusInternalServerError, "Hra se nesmazala, protože se nepodařilo ji předtím zálohovat."}
	}
	return a.startOver(r.Context(), func(ctx context.Context, _ Snapshot) error { return a.store.Clear(ctx) })
}

// startOver clears the log, messages and pauses. The given function does it in the database.
func (a *App) startOver(ctx context.Context, clear func(context.Context, Snapshot) error) error {
	if err := a.clear(ctx, clear); err != nil {
		return err
	}
	return a.edit(ctx, func(g *Game) error {
		g.Pauses = nil
		return nil
	})
}

func (a *App) clear(ctx context.Context, clear func(context.Context, Snapshot) error) error {
	a.writing.Lock()
	defer a.writing.Unlock()
	if len(a.events) == 0 && len(a.messages) == 0 {
		return nil
	}
	snap, _ := a.snapshot()
	ctx, cancel := dbContext(ctx)
	defer cancel()
	if err := clear(ctx, snap); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events, a.messages, a.results = nil, nil, map[string]scanResult{}
	a.logVersion++
	versions := map[int]int64{}
	for room, v := range a.roomVersion {
		versions[room] = v + 1
	}
	a.roomVersion = versions
	a.publish()
	return nil
}

func (a *App) getArchives(r *http.Request) (any, error) {
	snap, _ := a.snapshot()
	if err := a.checkVisible(snap.Game, r); err != nil {
		return nil, err
	}
	list, err := a.store.Archives(r.Context())
	if list == nil {
		list = []ArchivedGame{}
	}
	return list, err
}

func (a *App) deleteArchive(r *http.Request) error {
	return a.store.DeleteArchive(r.Context(), pathID(r))
}

// requested returns the game which the request is about: an archived one if it says so.
func (a *App) requested(r *http.Request) (Snapshot, int64, error) {
	snap, version := a.snapshot()
	if err := a.checkVisible(snap.Game, r); err != nil {
		return snap, 0, err
	}
	if id := queryID(r, "archive"); id != 0 {
		snap, err := a.store.Archived(r.Context(), id)
		return snap, int64(id), err
	}
	return snap, version, nil
}

// checkVisible refuses players if the admin has hidden the scores.
func (a *App) checkVisible(g *Game, r *http.Request) error {
	if g.HideScores && !a.isAdmin(r) {
		return userError{http.StatusForbidden, "Organizátoři průběžné výsledky skryli."}
	}
	return nil
}
