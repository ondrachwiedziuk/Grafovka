package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"math"
	"net/http"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// storage is what App needs from Store. Tests use a fake one.
type storage interface {
	Events(context.Context) ([]Event, error)
	AddEvent(context.Context, Event) (int64, error)
	SetLocation(ctx context.Context, event int64, distance, accuracy float64) error
	SetKiller(ctx context.Context, event int64, killer int) error
	ReplaceEvents(ctx context.Context, remove []int64, add []Event) ([]int64, error)
	Messages(context.Context) ([]Message, error)
	AddMessage(context.Context, Message) (int64, error)
	DeleteMessage(ctx context.Context, id int64) error
	Archive(ctx context.Context, name string, snap Snapshot) error
	Clear(context.Context) error
	Archives(context.Context) ([]ArchivedGame, error)
	Archived(ctx context.Context, id int) (Snapshot, error)
	DeleteArchive(ctx context.Context, id int) error
	SaveGame(ctx context.Context, g *Game, save func() error) error
	SaveState(context.Context, State) error
}

// userError is shown to the user, so it is in Czech.
type userError struct {
	status int
	msg    string
}

func (e userError) Error() string { return e.msg }

func userErrorf(format string, args ...any) error {
	return userError{http.StatusBadRequest, fmt.Sprintf(format, args...)}
}

const dbTimeout = 5 * time.Second

// dbContext is for writes. They go on even if the client disconnects, otherwise the
// database could have something that the memory does not.
func dbContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), dbTimeout)
}

// App is the running game. The settings, the event log and messages are kept in memory, the
// database and game.json are written on every change.
type App struct {
	cfg       Config
	gamePath  string
	backupDir string
	store     storage
	now       func() time.Time

	// writing is held by whoever changes the game, also while waiting for the database.
	// mu is held only for a moment, so a slow database does not stop the updates of clients.
	// Changes of the fields below need both, reading them needs either one.
	writing  sync.Mutex
	mu       sync.Mutex
	game     *Game     // never modified, only replaced
	events   []Event   // only appended or replaced
	messages []Message // only appended or replaced

	// These change with what they describe, so that clients know to load it again.
	version     int64         // settings
	logVersion  int64         // event log
	roomVersion map[int]int64 // messages in each room

	message      []byte        // the current state for players
	adminMessage []byte        // the same for the admin
	changed      chan struct{} // closed when there are new ones
	backup       backupStatus  // only mu is needed

	// These are guarded by writing.
	checked time.Time             // sieges were checked until this time
	results map[string]scanResult // answers to scans, in case the phone did not get them
}

func newApp(ctx context.Context, cfg Config, gamePath string, store storage) (*App, error) {
	a := &App{cfg: cfg, gamePath: gamePath, backupDir: filepath.Join(filepath.Dir(gamePath), "backups"), store: store,
		now: time.Now, changed: make(chan struct{}), roomVersion: map[int]int64{}, results: map[string]scanResult{}}
	var err error
	if a.game, err = loadGame(gamePath); err != nil {
		return nil, err
	}
	if err = store.SaveGame(ctx, a.game, func() error { return nil }); err != nil {
		return nil, err
	}
	if a.events, err = store.Events(ctx); err != nil {
		return nil, err
	}
	if a.messages, err = store.Messages(ctx); err != nil {
		return nil, err
	}
	a.checked = a.now()
	a.version = a.checked.UnixMilli() // larger than before the restart
	a.logVersion = a.version
	for _, m := range a.messages {
		a.roomVersion[m.Room] = a.version
	}
	a.publish()
	return a, nil
}

// run recomputes the game every second, sends it to clients and saves it.
func (a *App) run(ctx context.Context) {
	states := make(chan State)
	go a.followStates(ctx, states)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		a.mu.Lock()
		state := a.publish()
		a.mu.Unlock()
		select {
		case states <- state:
		default: // still busy with the previous one
		}
	}
}

// followStates does what has to wait for the database: it cancels sieges, and saves points
// and owners when they change.
func (a *App) followStates(ctx context.Context, states <-chan State) {
	var saved State
	for {
		var state State
		select {
		case <-ctx.Done():
			return
		case state = <-states:
		}
		a.writing.Lock()
		if err := a.cancelSieges(ctx); err != nil {
			log.Printf("cancelling sieges: %v", err) // tried again in a second
		}
		a.writing.Unlock()
		if sameInDB(saved, state) {
			continue
		}
		dbCtx, cancel := context.WithTimeout(ctx, dbTimeout)
		if err := a.store.SaveState(dbCtx, state); err != nil {
			log.Printf("saving state: %v", err) // tried again in a second
		} else {
			saved = state
		}
		cancel()
	}
}

func sameInDB(a, b State) bool {
	if len(a.Points) != len(b.Points) || len(a.Nodes) != len(b.Nodes) {
		return false
	}
	for id, p := range b.Points {
		if old, ok := a.Points[id]; !ok || old != p {
			return false
		}
	}
	for id, n := range b.Nodes {
		if old, ok := a.Nodes[id]; !ok || old.Owner != n.Owner {
			return false
		}
	}
	return true
}

type nodeMessage struct {
	ID       int `json:"id"`
	Team     int `json:"team"`
	Attacker int `json:"attacker"`
	Left     int `json:"left"` // seconds until the attacker conquers the node
}

type stateMessage struct {
	Version  int64         `json:"version"`
	Log      int64         `json:"log"`
	Messages map[int]int64 `json:"messages"` // version of each room
	Phase    string        `json:"phase"`    // unset, waiting, running, paused, ended
	Seconds  int           `json:"seconds"`
	Points   map[int]int   `json:"points"` // null if hidden
	Nodes    []nodeMessage `json:"nodes"`
	Locked   bool          `json:"locked"`           // the admin cannot change the map
	Backup   *backupStatus `json:"backup,omitempty"` // only for the admin
}

func seconds(d time.Duration) int { return int(math.Ceil(d.Seconds())) }

// publish computes the current state and hands it to all clients. Call with mu held.
func (a *App) publish() State {
	now := a.now()
	state := Replay(a.game, a.events, now)
	phase, left := a.game.phase(now)
	m := stateMessage{Version: a.version, Log: a.logVersion, Messages: a.roomVersion, Phase: phase, Seconds: seconds(left),
		Points: state.Points, Nodes: []nodeMessage{}, Locked: a.mapLock(now) != nil, Backup: &a.backup}
	for _, n := range a.game.Nodes {
		s := state.Nodes[n.ID]
		nm := nodeMessage{ID: n.ID, Team: s.Owner, Attacker: s.Attacker}
		if s.Attacker != 0 {
			nm.Left = seconds(s.AttackedAt + captureTime - a.game.played(now))
		}
		m.Nodes = append(m.Nodes, nm)
	}
	a.adminMessage, _ = json.Marshal(m)
	m.Backup = nil
	if a.game.HideScores {
		m.Points = nil
	}
	a.message, _ = json.Marshal(m)
	close(a.changed)
	a.changed = make(chan struct{})
	return state
}

// current returns the latest message and a channel which is closed when there is a newer one.
func (a *App) current(admin bool) ([]byte, <-chan struct{}) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if admin {
		return a.adminMessage, a.changed
	}
	return a.message, a.changed
}

func (a *App) snapshot() (Snapshot, int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return Snapshot{a.now(), a.game, slices.Clip(a.events), slices.Clip(a.messages)}, a.version
}

// nodeCode is what is printed on the label: three digits of the id and three hexadecimal
// digits of a hash of the name. Renaming a node therefore needs a new label.
func (a *App) nodeCode(n Node) string {
	h := hmac.New(sha256.New, []byte(a.cfg.Secret))
	h.Write([]byte(n.Name))
	return fmt.Sprintf("%03d%s", n.ID, strings.ToUpper(hex.EncodeToString(h.Sum(nil))[:3]))
}

func (a *App) codeURL(code string) string { return a.cfg.BaseURL + "/c/" + code }

var codePattern = regexp.MustCompile(`^(?:https?://[^/\s]+/c/)?([0-9]{3})[ -]?([0-9A-Fa-f]{3})/?$`)

// findNode accepts a code written by hand, or the whole address from the code on a label.
func (a *App) findNode(text string) *Node {
	m := codePattern.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return nil
	}
	id, _ := strconv.Atoi(m[1])
	n := a.game.node(id)
	if n == nil || a.nodeCode(*n) != m[1]+strings.ToUpper(m[2]) {
		return nil
	}
	return n
}

// record adds an event to the log. Call with writing held.
func (a *App) record(ctx context.Context, e Event) error {
	ctx, cancel := dbContext(ctx)
	defer cancel()
	id, err := a.store.AddEvent(ctx, e)
	if err != nil {
		return err
	}
	e.ID = id
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, e)
	a.logVersion++
	a.publish()
	return nil
}

// cancelSieges stops the sieges of teams which lost the connection with their base.
// Call with writing held.
func (a *App) cancelSieges(ctx context.Context) error {
	now := a.logTime()
	for _, e := range lostSieges(a.game, a.events, a.checked, now) {
		if err := a.record(ctx, e); err != nil {
			return err
		}
		a.checked = e.At.Add(-time.Microsecond) // there may be more at the same time
	}
	a.checked = now
	return nil
}

// logTime is the time for a new event: as precise as in the database, and never before the
// last event, even if the clock went back.
func (a *App) logTime() time.Time {
	now := a.now().Truncate(time.Microsecond)
	if len(a.events) > 0 && now.Before(a.events[len(a.events)-1].At) {
		return a.events[len(a.events)-1].At
	}
	return now
}

type location struct {
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	Accuracy float64 `json:"accuracy"`
}

type scanInput struct {
	Team     int       `json:"team_id"`
	Code     string    `json:"code"`
	ID       string    `json:"scan_id"` // made by the phone, the same when it sends the scan again
	Player   string    `json:"player"`
	Location *location `json:"location"` // of the phone when scanning, if it is known
}

type scanResult struct {
	Kind    string `json:"kind"` // siege, defended, revived, info
	Message string `json:"message"`
	Node    int    `json:"node"`
}

// scan is the only thing players do: a member of the team scanned the code of a node.
func (a *App) scan(ctx context.Context, in scanInput) (scanResult, error) {
	a.writing.Lock()
	defer a.writing.Unlock()
	var none scanResult

	g, now := a.game, a.logTime()
	team := g.team(in.Team)
	if team == nil {
		return none, userErrorf("Tento tým neexistuje, vyber si tým znovu.")
	}
	node := a.findNode(in.Code)
	if node == nil {
		return none, userErrorf("Neplatný kód stanoviště.")
	}
	if len(in.ID) > 64 {
		return none, userErrorf("Neplatný požadavek.")
	}
	if in.ID != "" { // the phone may be asking again, because it did not get the answer
		if r, ok := a.results[in.ID]; ok {
			return r, nil
		}
		if slices.ContainsFunc(a.events, func(e Event) bool { return e.Scan == in.ID }) {
			return scanResult{"info", fmt.Sprintf("Sken stanoviště %s už byl přijat.", node.Name), node.ID}, nil
		}
	}
	switch phase, _ := g.phase(now); phase {
	case "unset", "waiting":
		return none, userErrorf("Hra ještě nezačala.")
	case "paused":
		return none, userErrorf("Hra je pozastavená.")
	case "ended":
		return none, userErrorf("Hra už skončila.")
	}

	event := Event{At: now, Team: in.Team, Node: node.ID, Scan: clean(in.ID), Player: shorten(clean(in.Player), maxAuthor)}
	if in.Location != nil && in.Location.valid() {
		event.Distance, event.Accuracy = new(in.Location.distance(*node)), new(in.Location.Accuracy)
	}
	if owner := g.bases()[node.ID]; owner == in.Team {
		// It is only for statistics, so the player is revived even if it cannot be saved.
		if err := a.record(ctx, event); err != nil {
			log.Printf("saving a revival: %v", err)
		}
		return a.answer(in, scanResult{"revived", "Jsi oživen! Máš zase všechny životy, zpátky do hry.", node.ID}), nil
	} else if owner != 0 {
		return none, userErrorf("%s je základna týmu %s, tu nelze obsadit.", node.Name, g.team(owner).Name)
	}

	if err := a.cancelSieges(ctx); err != nil {
		return none, err
	}
	state := Replay(g, a.events, now)
	s := state.Nodes[node.ID]
	switch {
	case s.Attacker == in.Team:
		left := seconds(s.AttackedAt + captureTime - g.played(now))
		return scanResult{"info", fmt.Sprintf("Stanoviště %s už obléháte, zbývá %d s.", node.Name, left), node.ID}, nil
	case s.Owner == in.Team && s.Attacker == 0:
		return scanResult{"info", fmt.Sprintf("Stanoviště %s už je vaše.", node.Name), node.ID}, nil
	case !canReach(g, state.Nodes, in.Team, node.ID):
		return none, userErrorf("Stanoviště %s není spojené s vaší základnou.", node.Name)
	}
	if err := a.record(ctx, event); err != nil {
		return none, err
	}

	r := scanResult{"siege", fmt.Sprintf("Obléháte stanoviště %s. Za minutu je vaše!", node.Name), node.ID}
	if s.Owner == in.Team {
		r.Kind = "defended"
		r.Message = fmt.Sprintf("Ubránili jste stanoviště %s před týmem %s.", node.Name, g.team(s.Attacker).Name)
	} else if s.Attacker != 0 {
		r.Message = fmt.Sprintf("Přerušili jste tým %s a sami obléháte stanoviště %s.", g.team(s.Attacker).Name, node.Name)
	}
	return a.answer(in, r), nil
}

func (a *App) answer(in scanInput, r scanResult) scanResult {
	if in.ID != "" {
		a.results[in.ID] = r
	}
	return r
}

// edit changes the settings: in the database, in game.json and for all clients.
func (a *App) edit(ctx context.Context, change func(*Game) error) error {
	a.writing.Lock()
	defer a.writing.Unlock()
	g := a.game.clone()
	if err := change(g); err != nil {
		return err
	}
	if err := g.normalize(); err != nil {
		return err
	}
	if !sameMap(a.game, g) {
		if err := a.mapLock(a.now()); err != nil {
			return err
		}
	}
	ctx, cancel := dbContext(ctx)
	defer cancel()
	if err := a.store.SaveGame(ctx, g, func() error { return g.save(a.gamePath) }); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.game = g
	a.version++
	a.publish()
	return nil
}

// mapLock returns why the map cannot be changed now, or nil. A change during the game would
// be unfair, and with something in the log it would not fit to what has happened.
func (a *App) mapLock(now time.Time) error {
	if phase, _ := a.game.phase(now); phase == "running" || phase == "paused" {
		return userError{http.StatusConflict, "Hra běží, mapu teď nelze měnit."}
	}
	if len(a.events) > 0 {
		return userError{http.StatusConflict, "Mapu nelze měnit, dokud existuje záznam hry. Nejdřív hru archivuj nebo smaž v části Příprava → Obecné."}
	}
	return nil
}

// sameMap compares nodes with their edges, bases of teams, and the play area.
func sameMap(a, b *Game) bool {
	return reflect.DeepEqual(a.Nodes, b.Nodes) && maps.Equal(a.bases(), b.bases()) && slices.Equal(a.PlayArea, b.PlayArea)
}

// pause stops the game time, or lets it go on.
func (a *App) pause(ctx context.Context, on bool) error {
	return a.edit(ctx, func(g *Game) error {
		now := a.logTime()
		phase, _ := g.phase(now)
		switch {
		case on && phase == "running":
			g.Pauses = append(g.Pauses, Pause{From: now})
		case !on && g.paused():
			g.Pauses[len(g.Pauses)-1].To = &now
		default:
			return userError{http.StatusConflict, "Pozastavit lze jen běžící hru a pokračovat jen v pozastavené."}
		}
		return nil
	})
}
