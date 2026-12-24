package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeStore struct {
	events   []Event
	lastID   int64
	messages []Message
	archives []Snapshot
	names    []string
	fail     error
	block    chan struct{} // if set, writes wait for it
}

func (s *fakeStore) wait() error {
	if s.block != nil {
		<-s.block
	}
	return s.fail
}

func (s *fakeStore) Events(context.Context) ([]Event, error) { return s.events, nil }
func (s *fakeStore) AddEvent(_ context.Context, e Event) (int64, error) {
	if err := s.wait(); err != nil {
		return 0, err
	}
	s.lastID++
	e.ID = s.lastID
	s.events = append(s.events, e)
	return e.ID, nil
}
func (s *fakeStore) SetLocation(_ context.Context, id int64, distance, accuracy float64) error {
	for i := range s.events {
		if s.events[i].ID == id {
			s.events[i].Distance, s.events[i].Accuracy = &distance, &accuracy
		}
	}
	return s.wait()
}
func (s *fakeStore) SetKiller(_ context.Context, id int64, killer int) error {
	if s.fail != nil {
		return s.fail
	}
	for i := range s.events {
		if s.events[i].ID == id {
			s.events[i].Killer = killer
		}
	}
	return nil
}
func (s *fakeStore) ReplaceEvents(ctx context.Context, remove []int64, add []Event) (ids []int64, err error) {
	if s.fail != nil {
		return nil, s.fail
	}
	s.events = slices.DeleteFunc(slices.Clone(s.events), func(e Event) bool { return slices.Contains(remove, e.ID) })
	for _, e := range add {
		id, _ := s.AddEvent(ctx, e)
		ids = append(ids, id)
	}
	return ids, nil
}
func (s *fakeStore) Messages(context.Context) ([]Message, error) { return s.messages, nil }
func (s *fakeStore) AddMessage(_ context.Context, m Message) (int64, error) {
	s.lastID++
	m.ID = s.lastID
	s.messages = append(s.messages, m)
	return m.ID, s.wait()
}
func (s *fakeStore) DeleteMessage(context.Context, int64) error { return s.wait() }
func (s *fakeStore) Archive(_ context.Context, name string, snap Snapshot) error {
	if s.fail != nil {
		return s.fail
	}
	s.archives, s.names, s.events, s.messages = append(s.archives, snap), append(s.names, name), nil, nil
	return nil
}
func (s *fakeStore) Clear(context.Context) error {
	if s.fail != nil {
		return s.fail
	}
	s.events, s.messages = nil, nil
	return nil
}
func (s *fakeStore) Archives(context.Context) (list []ArchivedGame, err error) {
	for i, name := range s.names {
		list = append(list, ArchivedGame{i + 1, s.archives[i].Saved, name})
	}
	return list, nil
}
func (s *fakeStore) Archived(_ context.Context, id int) (Snapshot, error) {
	if id > len(s.archives) {
		return Snapshot{}, errNotFound
	}
	return s.archives[id-1], nil
}
func (s *fakeStore) DeleteArchive(context.Context, int) error { return s.wait() }
func (s *fakeStore) SaveGame(_ context.Context, _ *Game, save func() error) error {
	if s.fail != nil {
		return s.fail
	}
	return save()
}
func (s *fakeStore) SaveState(context.Context, State) error { return s.wait() }

type env struct {
	t      *testing.T
	app    *App
	store  *fakeStore
	now    time.Time
	server *httptest.Server
	client *http.Client
}

func newEnv(t *testing.T) *env {
	e := &env{t: t, store: &fakeStore{}, now: at(0)}
	path := filepath.Join(t.TempDir(), "game.json")
	if err := testGame().save(path); err != nil {
		t.Fatal(err)
	}
	cfg := Config{BaseURL: "https://game.example", AdminPassword: "correct horse", Secret: "0123456789abcdef"}
	var err error
	if e.app, err = newApp(t.Context(), cfg, path, e.store); err != nil {
		t.Fatal(err)
	}
	e.app.now = func() time.Time { return e.now }
	e.server = httptest.NewServer(e.app.handler(t.Context()))
	t.Cleanup(e.server.Close)
	jar, _ := cookiejar.New(nil)
	e.client = &http.Client{Jar: jar}
	return e
}

func (e *env) do(method, path, body string) (int, string) {
	e.t.Helper()
	r, _ := http.NewRequest(method, e.server.URL+path, strings.NewReader(body))
	res, err := e.client.Do(r)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func (e *env) code(node int) string { return e.app.nodeCode(*e.app.game.node(node)) }

func (e *env) scan(second, team int, code string) (scanResult, string) {
	e.t.Helper()
	e.now = at(second)
	r, err := e.app.scan(e.t.Context(), scanInput{Team: team, Code: code})
	if err != nil {
		return r, err.Error()
	}
	return r, r.Message
}

func TestScan(t *testing.T) {
	e := newEnv(t)
	steps := []struct {
		second, team, node int
		kind, message      string
		log                int // size of the log afterwards
	}{
		{-5, 1, 2, "", "ještě nezačala", 0},
		{0, 1, 1, "revived", "oživen", 1},
		{0, 2, 1, "", "základna týmu Red", 1},
		{0, 1, 3, "", "není spojené", 1},
		{0, 1, 2, "siege", "Obléháte", 2},
		{10, 1, 2, "info", "zbývá 50 s", 2},
		{60, 1, 2, "info", "už je vaše", 2},
		{60, 1, 3, "siege", "Obléháte", 3},
		{70, 3, 3, "siege", "Přerušili jste tým Red", 4},
		{130, 1, 3, "siege", "Obléháte", 5},
		{140, 3, 3, "defended", "Ubránili jste stanoviště C před týmem Red", 6},
		{141, 9, 3, "", "tým neexistuje", 6},
		{3600, 1, 3, "", "skončila", 6},
	}
	for _, s := range steps {
		r, message := e.scan(s.second, s.team, e.code(s.node))
		if r.Kind != s.kind || !strings.Contains(message, s.message) {
			t.Errorf("at %d team %d node %d: %q %q, want %q %q", s.second, s.team, s.node, r.Kind, message, s.kind, s.message)
		}
		if len(e.app.events) != s.log || len(e.store.events) != s.log {
			t.Errorf("at %d: log has %d (stored %d) events, want %d", s.second, len(e.app.events), len(e.store.events), s.log)
		}
	}
}

func TestDisconnectedCannotDefend(t *testing.T) {
	e := newEnv(t)
	e.scan(0, 1, e.code(2))
	e.scan(60, 1, e.code(3))
	e.scan(60, 2, e.code(4))
	e.scan(120, 3, e.code(3)) // Black besieges C, which Red has through B
	e.app.events = append(e.app.events, Event{ID: 99, At: at(120), Team: 2, Node: 2})
	if _, message := e.scan(180, 1, e.code(2)); !strings.Contains(message, "Obléháte") {
		t.Error("cannot conquer next to the base:", message)
	}
	e.app.events = append(e.app.events[:3:3], Event{ID: 98, At: at(130), Team: 2, Node: 2}, Event{ID: 99, At: at(200), Team: 2, Node: 3})
	if _, message := e.scan(210, 1, e.code(3)); !strings.Contains(message, "není spojené") {
		t.Error("defended a disconnected node:", message)
	}
}

func (e *env) cancel(now time.Time) {
	e.now = now
	if err := e.app.cancelSieges(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) nodeAt(second, node int) NodeState {
	return Replay(e.app.game, e.app.events, at(second)).Nodes[node]
}

func TestSiegeIsCancelledWithoutConnection(t *testing.T) {
	e := newEnv(t)
	// Let Black conquer B, which it can reach from its base for this test, at 130.
	e.app.game.node(2).Neighbors = append(e.app.game.node(2).Neighbors, 6)
	e.app.game.node(6).Neighbors = append(e.app.game.node(6).Neighbors, 2)
	e.scan(0, 1, e.code(2))
	e.scan(70, 3, e.code(2))
	e.scan(100, 1, e.code(3))
	e.now = at(131)
	if err := e.app.cancelSieges(t.Context()); err != nil {
		t.Fatal(err)
	}
	last := e.store.events[len(e.store.events)-1]
	if last.Team != 0 || last.Node != 3 || !last.At.Equal(at(130)) {
		t.Errorf("last event is %+v, want cancelled siege at 130", last)
	}
	if n := e.nodeAt(200, 3); n.Owner != 0 || n.Attacker != 0 || e.nodeAt(200, 2).Owner != 3 {
		t.Errorf("siege was not cancelled: %+v", n)
	}
	size := len(e.app.events)
	e.cancel(at(200))
	if len(e.app.events) != size {
		t.Error("cancelled twice")
	}
}

func TestLateCheckCancelsInThePast(t *testing.T) {
	e := newEnv(t)
	e.app.game.node(2).Neighbors = append(e.app.game.node(2).Neighbors, 6)
	e.app.game.node(6).Neighbors = append(e.app.game.node(6).Neighbors, 2)
	e.scan(0, 1, e.code(2))
	e.scan(70, 3, e.code(2))
	e.scan(100, 1, e.code(3))
	// The next check is after the siege would have been over, e.g. the database was down.
	if _, message := e.scan(300, 2, e.code(4)); !strings.Contains(message, "Obléháte") {
		t.Fatal(message)
	}
	if n := e.nodeAt(300, 3); n.Owner != 0 {
		t.Errorf("siege was not cancelled: %+v", n)
	}
}

func TestMapLock(t *testing.T) {
	e := newEnv(t)
	e.do("POST", "/api/admin/login", `{"password":"correct horse"}`)
	mapChanges := [][3]string{
		{"POST", "/api/admin/nodes", `{"name":"New","lat":50,"lon":15}`},
		{"PUT", "/api/admin/nodes/3", `{"name":"Renamed","lat":50,"lon":15}`},
		{"PUT", "/api/admin/nodes/3", `{"name":"C","lat":51,"lon":15}`},
		{"DELETE", "/api/admin/nodes/3", ""},
		{"POST", "/api/admin/edges", `{"a":1,"b":3}`},
		{"POST", "/api/admin/edges", `{"a":1,"b":2}`},
		{"PUT", "/api/admin/area", `{"corners":[[49,14],[49,16],[51,15]]}`},
		{"PUT", "/api/admin/teams/1", `{"name":"Red","color":"#FF0000","base_id":2}`},
		{"POST", "/api/admin/teams", `{"name":"New","color":"#FF0000","base_id":2}`},
		{"DELETE", "/api/admin/teams/1", ""},
	}
	locked := func(when, message string) {
		t.Helper()
		before := e.app.game
		for _, c := range mapChanges {
			if status, body := e.do(c[0], c[1], c[2]); status != 409 || !strings.Contains(body, message) {
				t.Errorf("%s: %v: %d %s", when, c, status, body)
			}
		}
		if e.app.game != before {
			t.Error(when, "the game was changed")
		}
		for _, c := range [][3]string{
			{"PUT", "/api/admin/teams/1", `{"name":"Crimson","color":"#EE0000","base_id":1}`},
			{"PUT", "/api/admin/scores", `{"hidden":false}`},
			{"PUT", "/api/admin/schedule", `{"start":"2026-04-25T14:00:00Z","duration_minutes":60}`},
		} {
			if status, body := e.do(c[0], c[1], c[2]); status != 200 {
				t.Errorf("%s: %v: %d %s", when, c, status, body)
			}
		}
		if message, _ := e.app.current(false); !strings.Contains(string(message), `"locked":true`) {
			t.Error(when, "clients do not know about the lock")
		}
	}
	e.now = at(10)
	locked("running, nothing in the log", "Hra běží")
	e.scan(20, 1, e.code(2))
	locked("running", "Hra běží")
	e.now = at(3600)
	locked("after the end", "záznam hry")
	e.now = at(-10)
	locked("before the start with an old log", "záznam hry")

	if status, _ := e.do("POST", "/api/admin/archive", `{"name":"Test"}`); status != 200 {
		t.Fatal("log was not cleared")
	}
	if message, _ := e.app.current(false); !strings.Contains(string(message), `"locked":false`) {
		t.Error("still locked")
	}
	if status, body := e.do(mapChanges[4][0], mapChanges[4][1], mapChanges[4][2]); status != 200 {
		t.Error("cannot change the map after clearing the log:", body)
	}
}

func TestHiddenScores(t *testing.T) {
	e := newEnv(t)
	e.scan(0, 1, e.code(2))
	e.now = at(60)
	e.app.mu.Lock()
	e.app.publish() // as the next tick does
	e.app.mu.Unlock()
	stream := func() string {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		r, _ := http.NewRequestWithContext(ctx, "GET", e.server.URL+"/api/stream", nil)
		res, err := e.client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		line, _ := bufio.NewReader(res.Body).ReadString('\n')
		return line
	}
	player := e.client
	jar, _ := cookiejar.New(nil)
	admin := &http.Client{Jar: jar}
	set := func(hidden string) {
		t.Helper()
		e.client = admin
		e.do("POST", "/api/admin/login", `{"password":"correct horse"}`)
		if status, body := e.do("PUT", "/api/admin/scores", `{"hidden":`+hidden+`}`); status != 200 {
			t.Fatal(status, body)
		}
	}
	check := func(who string, client *http.Client, visible bool) {
		t.Helper()
		e.client = client
		want, points := 200, `"points":{"1":5`
		if !visible {
			want, points = 403, `"points":null`
		}
		for _, path := range []string{"/api/stats", "/api/export"} {
			if status, _ := e.do("GET", path, ""); status != want {
				t.Errorf("%s gets %d from %s, want %d", who, status, path, want)
			}
		}
		if m := stream(); !strings.Contains(m, points) || !strings.Contains(m, `"id":2,"team":1`) {
			t.Errorf("%s gets %s", who, m)
		}
	}
	check("player", player, true)
	set("true")
	check("player", player, false)
	check("admin", admin, true)
	if g, err := loadGame(e.app.gamePath); err != nil || !g.HideScores {
		t.Error("not in game.json", err)
	}
	set("false")
	check("player", player, true)
}

func TestCodes(t *testing.T) {
	e := newEnv(t)
	code := e.code(2)
	if len(code) != 6 || !strings.HasPrefix(code, "002") {
		t.Fatalf("code %q", code)
	}
	for _, good := range []string{code, strings.ToLower(code), " " + code + "\n", code[:3] + " " + code[3:],
		"https://game.example/c/" + code, "http://localhost:8000/c/" + code} {
		if n := e.app.findNode(good); n == nil || n.ID != 2 {
			t.Errorf("%q is not accepted", good)
		}
	}
	wrong := "0"
	if code[5] == '0' {
		wrong = "1"
	}
	for _, bad := range []string{"", "2", "002", code[:5] + wrong, "003" + code[3:], code + "0", "999" + code[3:], "https://game.example/x/" + code} {
		if e.app.findNode(bad) != nil {
			t.Errorf("%q is accepted", bad)
		}
	}
	if _, body := e.do("GET", "/api/game", ""); strings.Contains(body, code) || strings.Contains(body, code[3:]) {
		t.Error("players can see the codes")
	}
}

func TestDatabaseFailure(t *testing.T) {
	e := newEnv(t)
	e.store.fail = errors.New("connection refused")
	status, body := e.do("POST", "/api/scan", `{"team_id":1,"code":"`+e.code(2)+`"}`)
	if status != 500 || strings.Contains(body, "refused") || len(e.app.events) != 0 {
		t.Errorf("status %d, %s, %d events", status, body, len(e.app.events))
	}
}

func TestSlowDatabaseDoesNotStopUpdates(t *testing.T) {
	e := newEnv(t)
	e.store.block = make(chan struct{})
	go e.app.run(t.Context())
	done := make(chan error)
	go func() {
		_, err := e.app.scan(t.Context(), scanInput{Team: 1, Code: e.code(2)})
		done <- err
	}()
	for range 3 {
		_, changed := e.app.current(false)
		select {
		case <-changed:
		case <-time.After(3 * time.Second):
			t.Fatal("updates stopped")
		}
	}
	close(e.store.block)
	if err := <-done; err != nil || len(e.app.events) != 1 {
		t.Error("scan was not finished:", err)
	}
}

func TestManyPlayersAtOnce(t *testing.T) {
	e := newEnv(t)
	go e.app.run(t.Context())
	var wg sync.WaitGroup
	for i := range 100 {
		wg.Go(func() {
			e.app.scan(t.Context(), scanInput{Team: i%3 + 1, Code: e.code(i%6 + 1)})
			e.app.current(false)
			e.app.getStats(httptest.NewRequest("GET", "/", nil))
		})
	}
	wg.Wait()
	for i, event := range e.app.events {
		if event.ID != int64(i+1) || (i > 0 && event.At.Before(e.app.events[i-1].At)) {
			t.Fatalf("log is not ordered: %+v", e.app.events)
		}
	}
	if len(e.app.events) != len(e.store.events) || len(e.app.events) == 0 {
		t.Errorf("%d events in memory, %d stored", len(e.app.events), len(e.store.events))
	}
}

func TestAdmin(t *testing.T) {
	e := newEnv(t)
	for _, r := range [][2]string{{"GET", "/api/admin/game"}, {"PUT", "/api/admin/schedule"}, {"PUT", "/api/admin/scores"}, {"POST", "/api/admin/teams"},
		{"PUT", "/api/admin/teams/1"}, {"DELETE", "/api/admin/teams/1"}, {"POST", "/api/admin/nodes"}, {"PUT", "/api/admin/nodes/1"},
		{"DELETE", "/api/admin/nodes/1"}, {"POST", "/api/admin/edges"}, {"PUT", "/api/admin/area"}, {"POST", "/api/admin/archive"}, {"DELETE", "/api/admin/archive/1"}, {"PUT", "/api/admin/pause"},
		{"GET", "/api/admin/log"}, {"DELETE", "/api/admin/log"}, {"GET", "/api/admin/log/1/effect"}, {"DELETE", "/api/admin/log/1"},
		{"GET", "/api/admin/messages"}, {"POST", "/api/admin/messages"}, {"DELETE", "/api/admin/messages/1"}} {
		if status, _ := e.do(r[0], r[1], "{}"); status != 401 {
			t.Errorf("%v without login: %d", r, status)
		}
	}
	if status, _ := e.do("POST", "/api/admin/login", `{"password":"wrong"}`); status != 403 {
		t.Error("wrong password:", status)
	}
	ok := func(method, path, body string) (g adminMessage) {
		t.Helper()
		status, out := e.do(method, path, body)
		if status != 200 {
			t.Fatalf("%s %s: %d %s", method, path, status, out)
		}
		if err := json.Unmarshal([]byte(out), &g); err != nil {
			t.Fatal(err)
		}
		return g
	}
	refused := func(method, path, body, message string) {
		t.Helper()
		if status, out := e.do(method, path, body); status < 400 || status >= 500 || !strings.Contains(out, message) {
			t.Errorf("%s %s: %d %s", method, path, status, out)
		}
	}
	ok("POST", "/api/admin/login", `{"password":"correct horse"}`)
	e.now = at(-60) // the map is locked during the game

	g := ok("POST", "/api/admin/nodes", `{"name":" Nové  místo ","lat":49.5,"lon":15.5}`)
	if n := g.node(7); n == nil || n.Name != "Nové místo" || g.Codes[7].URL != "https://game.example/c/"+g.Codes[7].Code {
		t.Errorf("new node: %+v %+v", n, g.Codes[7])
	}
	if g = ok("POST", "/api/admin/edges", `{"a":7,"b":1}`); g.node(7).Neighbors[0] != 1 || len(g.node(1).Neighbors) != 2 {
		t.Error("edge was not added")
	}
	if g = ok("POST", "/api/admin/edges", `{"a":1,"b":7}`); len(g.node(7).Neighbors) != 0 || len(g.node(1).Neighbors) != 1 {
		t.Error("edge was not removed")
	}
	old := g.Codes[7].Code
	if g = ok("PUT", "/api/admin/nodes/7", `{"name":"Jinak","lat":49.5,"lon":15.5}`); g.Codes[7].Code == old {
		t.Error("the code does not depend on the name")
	}
	g = ok("POST", "/api/admin/teams", `{"name":"White","color":"#ffffff","base_id":7}`)
	if len(g.Teams) != 4 || g.Teams[3].ID != 4 {
		t.Errorf("teams: %+v", g.Teams)
	}
	refused("PUT", "/api/admin/teams/4", `{"name":"White","color":"#ffffff","base_id":1}`, "patří jinému")
	refused("PUT", "/api/admin/teams/4", `{"name":"red","color":"#ffffff","base_id":7}`, "už existuje")
	refused("PUT", "/api/admin/teams/4", `{"name":"White","color":"red;","base_id":7}`, "RRGGBB")
	refused("PUT", "/api/admin/schedule", `{"start":null,"duration_minutes":0}`, "Délka")
	refused("DELETE", "/api/admin/nodes/77", "", "neexistuje")

	if g = ok("DELETE", "/api/admin/nodes/7", ""); g.node(7) != nil || g.Teams[3].BaseID != 0 {
		t.Error("node was not deleted")
	}
	ok("DELETE", "/api/admin/teams/4", "")

	e.scan(0, 1, e.code(2))
	if g = ok("POST", "/api/admin/archive", `{"name":"Test"}`); g.Events != 0 || len(e.store.events) != 0 {
		t.Error("log was not cleared")
	}
	e.now = at(-60)
	ok("DELETE", "/api/admin/nodes/2", "")

	loaded, err := loadGame(e.app.gamePath)
	if err != nil || len(loaded.Nodes) != 5 || len(loaded.Teams) != 3 {
		t.Errorf("game.json: %v %+v", err, loaded)
	}

	// A page of someone else cannot use the session.
	r, _ := http.NewRequest("DELETE", e.server.URL+"/api/admin/teams/1", nil)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	if res, err := e.client.Do(r); err != nil || res.StatusCode != 403 {
		t.Errorf("cross-site request: %v %v", res.StatusCode, err)
	}
	e.now = at(0).Add(sessionTime + time.Second)
	if status, _ := e.do("GET", "/api/admin/game", ""); status != 401 {
		t.Error("session did not expire")
	}
}

func TestStatsAndExport(t *testing.T) {
	e := newEnv(t)
	e.scan(5, 1, e.code(2))
	e.now = at(130)
	_, body := e.do("GET", "/api/stats", "")
	for _, want := range []string{`"until":130`, `[5,2,0,1],[65,2,1,0]`, `"scores":[[65,1,5],[125,1,1]]`} {
		if !strings.Contains(body, want) {
			t.Errorf("stats do not contain %s: %s", want, body)
		}
	}
	_, body = e.do("GET", "/api/export", "")
	var events []map[string]any
	if err := json.Unmarshal([]byte(body), &events); err != nil || len(events) != 1 {
		t.Fatal(err, body)
	}
	if ev := events[0]; ev["timestamp"] != "2026-04-25T14:00:05Z" || ev["team_id"] != 1.0 || ev["node_id"] != 2.0 || ev["node"] != "B" {
		t.Errorf("export: %v", ev)
	}
}

func TestNormalizeAddsBothDirections(t *testing.T) {
	g := testGame()
	if n := g.node(3).Neighbors; len(n) != 3 || n[0] != 2 || n[1] != 4 || n[2] != 6 {
		t.Errorf("neighbors of 3: %v", n)
	}
}

// login makes a client of the admin.
func (e *env) login() *http.Client {
	e.t.Helper()
	jar, _ := cookiejar.New(nil)
	admin, old := &http.Client{Jar: jar}, e.client
	e.client = admin
	if status, body := e.do("POST", "/api/admin/login", `{"password":"correct horse"}`); status != 200 {
		e.t.Fatal(status, body)
	}
	e.client = old
	return admin
}

func (e *env) as(client *http.Client, method, path, body string) (int, string) {
	e.t.Helper()
	old := e.client
	defer func() { e.client = old }()
	e.client = client
	return e.do(method, path, body)
}

func TestScanSentTwice(t *testing.T) {
	e := newEnv(t)
	in := scanInput{Team: 1, Code: e.code(2), ID: "abc", Player: " Petr\x00 "}
	first, err := e.app.scan(t.Context(), in)
	if err != nil || first.Kind != "siege" {
		t.Fatal(first, err)
	}
	e.now = at(200) // the phone did not get the answer and tries again, when the node is already conquered
	if again, err := e.app.scan(t.Context(), in); err != nil || again != first || len(e.app.events) != 1 {
		t.Errorf("second answer %+v %v, %d events", again, err, len(e.app.events))
	}
	if e.app.events[0].Player != "Petr" {
		t.Errorf("player %q", e.app.events[0].Player)
	}
	clear(e.app.results) // restart
	if again, err := e.app.scan(t.Context(), in); err != nil || !strings.Contains(again.Message, "přijat") || len(e.app.events) != 1 {
		t.Errorf("after restart: %+v %v", again, err)
	}
}

func TestLocation(t *testing.T) {
	e := newEnv(t)
	n := e.app.game.node(2) // at 50, 15; a hundredth of a second north is 0.31 m
	near, far := &location{n.Lat + 0.00008, n.Lon, 5}, &location{n.Lat, n.Lon + 0.001, 20}
	if d := near.distance(*n); d < 8.8 || d > 9 {
		t.Errorf("near is %v m", d)
	}
	if d := far.distance(*n); d < 71 || d > 72 {
		t.Errorf("far is %v m", d)
	}
	e.app.scan(t.Context(), scanInput{Team: 1, Code: e.code(2), ID: "a", Location: near})
	e.app.scan(t.Context(), scanInput{Team: 1, Code: e.code(1), ID: "b", Location: far})
	e.app.scan(t.Context(), scanInput{Team: 2, Code: e.code(4), ID: "c"})
	send := func(want int, body string) {
		t.Helper()
		if status, out := e.do("POST", "/api/scan/location", body); status != want {
			t.Errorf("%s: %d %s", body, status, out)
		}
	}
	admin := e.login()
	suspicious := func() (out []bool) {
		_, body := e.as(admin, "GET", "/api/admin/log", "")
		var log []logEntry
		if err := json.Unmarshal([]byte(body), &log); err != nil {
			t.Fatal(err, body)
		}
		for _, l := range log {
			out = append(out, l.Suspicious)
		}
		return out
	}
	if got := suspicious(); !slices.Equal(got, []bool{false, false, false}) && !slices.Equal(got, []bool{false, true, false}) {
		t.Error(got)
	}
	send(400, `{"scan_id":"","lat":50,"lon":15,"accuracy":5}`)
	send(400, `{"scan_id":"a","lat":50,"lon":15,"accuracy":5}`) // already has one
	send(400, `{"scan_id":"c","lat":95,"lon":15,"accuracy":5}`)
	send(200, `{"scan_id":"c","lat":50.01,"lon":15,"accuracy":5}`)
	if got := suspicious(); !slices.Equal(got, []bool{false, true, true}) || e.store.events[2].Distance == nil {
		t.Error(got)
	}
	e.scan(20, 3, e.code(3))
	e.app.events[3].Scan = "d"
	e.now = at(60)
	send(400, `{"scan_id":"d","lat":50,"lon":15,"accuracy":5}`) // too late
	// Players see neither who nor where from.
	if _, body := e.do("GET", "/api/export", ""); strings.Contains(body, "distance") {
		t.Error("players see distances")
	}
	if _, body := e.as(admin, "GET", "/api/export", ""); !strings.Contains(body, "distance") {
		t.Error("the admin does not see distances")
	}
}

func TestPauseByAdmin(t *testing.T) {
	e := newEnv(t)
	e.client = e.login()
	pause := func(on string, want int) {
		t.Helper()
		if status, body := e.do("PUT", "/api/admin/pause", `{"paused":`+on+`}`); status != want {
			t.Fatal(status, body)
		}
	}
	pause("false", 409)
	e.scan(0, 1, e.code(2))
	e.now = at(30)
	pause("true", 200)
	pause("true", 409)
	if _, message := e.scan(100, 1, e.code(2)); !strings.Contains(message, "pozastavená") {
		t.Error(message)
	}
	message, _ := e.app.current(true)
	if !strings.Contains(string(message), `"phase":"paused","seconds":3570`) || !strings.Contains(string(message), `"attacker":1,"left":30`) || !strings.Contains(string(message), `"locked":true`) {
		t.Error(string(message))
	}
	e.now = at(500)
	pause("false", 200)
	if r, message := e.scan(510, 1, e.code(2)); r.Kind != "info" || !strings.Contains(message, "zbývá 20 s") {
		t.Error(message)
	}
	if loaded, err := loadGame(e.app.gamePath); err != nil || len(loaded.Pauses) != 1 {
		t.Error("pause is not in game.json", err)
	}
	if n := e.nodeAt(530, 2); n.Owner != 1 {
		t.Errorf("not conquered: %+v", n)
	}
	e.do("POST", "/api/admin/archive", `{"name":"Test"}`)
	if len(e.app.game.Pauses) != 0 || len(e.store.archives) != 1 || len(e.store.archives[0].Game.Pauses) != 1 {
		t.Error("pauses after archiving")
	}
}

func TestDeleteEvent(t *testing.T) {
	e := newEnv(t)
	e.scan(0, 1, e.code(2))
	e.scan(60, 1, e.code(3))
	e.scan(130, 2, e.code(4))
	e.now = at(200)
	admin := e.login()
	if status, body := e.as(admin, "GET", "/api/admin/log/1/effect", ""); status != 200 ||
		!strings.Contains(body, `"points":{"1":[13,0]}`) || !strings.Contains(body, `"owners":{"2":[1,0],"3":[1,0]}`) || !strings.Contains(body, `"removed":[{"id":2`) {
		t.Error(status, body)
	}
	if len(e.app.events) != 3 {
		t.Fatal("the preview changed the log")
	}
	if status, body := e.as(admin, "DELETE", "/api/admin/log/1", ""); status != 200 {
		t.Fatal(status, body)
	}
	if !slices.Equal(ids(e.app.events), []int64{3}) || !slices.Equal(ids(e.store.events), []int64{3}) {
		t.Errorf("log: %v, stored: %v", ids(e.app.events), ids(e.store.events))
	}
	if status, _ := e.as(admin, "DELETE", "/api/admin/log/1", ""); status != 404 {
		t.Error("deleted twice:", status)
	}
	if files, _ := filepath.Glob(filepath.Join(e.app.backupDir, "*.json")); len(files) != 1 {
		t.Error("no backup before deleting:", files)
	}
	if status, _ := e.do("DELETE", "/api/admin/log/3", ""); status != 401 {
		t.Error("a player can delete:", status)
	}
}

func TestMessages(t *testing.T) {
	e := newEnv(t)
	admin := e.login()
	post := func(want int, body string) {
		t.Helper()
		if status, out := e.do("POST", "/api/messages", body); status != want {
			t.Errorf("%s: %d %s", body, status, out)
		}
	}
	post(200, `{"team_id":1,"author":"Petr","text":" Kde je <b>org</b>? "}`)
	post(200, `{"team_id":1,"team_only":true,"author":"Petr","text":"tajný plán"}`)
	post(400, `{"team_id":0,"author":"Admin","text":"x"}`) // pretends to be an organizer
	post(400, `{"team_id":-1,"author":"Admin","text":"x"}`)
	post(401, `{"team_id":9,"author":"Petr","text":"x"}`)
	post(400, `{"team_id":1,"author":" ","text":"x"}`)
	post(400, `{"team_id":1,"author":"Petr","text":"  "}`)
	post(400, `{"team_id":1,"author":"Petr","text":"`+strings.Repeat("x", 501)+`"}`)
	if status, body := e.as(admin, "POST", "/api/admin/messages", `{"room":0,"text":"V jídelně"}`); status != 200 {
		t.Error(status, body)
	}
	read := func(client *http.Client, path string) (texts []string) {
		_, body := e.as(client, "GET", path, "")
		var list []Message
		if err := json.Unmarshal([]byte(body), &list); err != nil {
			t.Fatal(err, body)
		}
		for _, m := range list {
			texts = append(texts, m.Text)
		}
		return texts
	}
	open := []string{"Kde je <b>org</b>?", "V jídelně"}
	for path, want := range map[string][]string{"/api/messages": open, "/api/messages?team=2": open, "/api/messages?team=1": append(open[:2:2], "tajný plán")} {
		if got := read(e.client, path); !slices.Equal(got, want) {
			t.Errorf("%s: %q", path, got)
		}
	}
	if got := read(admin, "/api/admin/messages"); len(got) != 3 {
		t.Errorf("admin: %q", got)
	}
	before := e.app.roomVersion[0]
	if status, _ := e.as(admin, "DELETE", "/api/admin/messages/1", ""); status != 200 || len(read(e.client, "/api/messages")) != 1 || e.app.roomVersion[0] == before {
		t.Error("message was not deleted")
	}
	for range 9 {
		post(200, `{"team_id":2,"author":"Eva","text":"spam"}`)
	}
	post(200, `{"team_id":2,"author":"Eva","text":"spam"}`)
	post(429, `{"team_id":2,"author":"Eva","text":"spam"}`)
	e.now = e.now.Add(floodTime + time.Second)
	post(200, `{"team_id":2,"author":"Eva","text":"spam"}`)
}

func TestArchive(t *testing.T) {
	e := newEnv(t)
	admin := e.login()
	e.scan(0, 1, e.code(2))
	e.scan(10, 1, e.code(1)) // revival
	e.do("POST", "/api/messages", `{"team_id":1,"team_only":true,"author":"Petr","text":"tajný plán"}`)
	e.now = at(130)
	_, live := e.do("GET", "/api/stats", "")
	if !strings.Contains(live, `"revivals":[[10,1,0]]`) {
		t.Error(live)
	}
	if status, _ := e.as(admin, "POST", "/api/admin/archive", `{"name":" "}`); status != 400 || len(e.app.events) == 0 {
		t.Error("archived without a name")
	}
	e.as(admin, "POST", "/api/admin/archive", `{"name":"První hra"}`)
	if len(e.app.events) != 0 || len(e.app.messages) != 0 {
		t.Error("the game was not cleared")
	}
	e.now = at(3000)
	if _, body := e.do("GET", "/api/archive", ""); !strings.Contains(body, "První hra") || strings.Contains(body, "tajný") {
		t.Error(body)
	}
	_, old := e.do("GET", "/api/stats?archive=1", "")
	cut := func(s string) string { return s[strings.Index(s, `"phase"`):] }
	if cut(old) != cut(live) {
		t.Errorf("statistics changed in the archive:\n%s\n%s", live, old)
	}
	if status, _ := e.do("GET", "/api/stats?archive=2", ""); status != 404 {
		t.Error("missing archive:", status)
	}
	if _, body := e.do("GET", "/api/export?archive=1", ""); !strings.Contains(body, `"node": "B"`) || strings.Contains(body, "tajný") {
		t.Error(body)
	}
	e.as(admin, "PUT", "/api/admin/scores", `{"hidden":true}`)
	for _, path := range []string{"/api/archive", "/api/stats?archive=1", "/api/export?archive=1"} {
		if status, _ := e.do("GET", path, ""); status != 403 {
			t.Errorf("%s is visible: %d", path, status)
		}
	}
}

func TestBackups(t *testing.T) {
	e := newEnv(t)
	e.scan(0, 1, e.code(2))
	if !e.app.saveBackup() {
		t.Fatal("backup failed")
	}
	files, _ := filepath.Glob(filepath.Join(e.app.backupDir, "*"))
	if len(files) != 1 {
		t.Fatal(files)
	}
	data, _ := os.ReadFile(files[0])
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil || len(snap.Events) != 1 || !snap.Events[0].At.Equal(at(0)) || len(snap.Game.Nodes) != 6 {
		t.Errorf("backup: %v %+v", err, snap)
	}
	// Old backups are deleted, other files are not.
	other := filepath.Join(e.app.backupDir, "backup-important.json")
	os.WriteFile(other, nil, 0o600)
	for i := range backupCount {
		os.WriteFile(filepath.Join(e.app.backupDir, at(i-1000).Format(backupName)), nil, 0o600)
	}
	e.now = at(5)
	e.app.saveBackup()
	files, _ = filepath.Glob(filepath.Join(e.app.backupDir, "*"))
	if len(files) != backupCount+1 || !slices.Contains(files, other) || filepath.Base(files[len(files)-2]) != at(5).Format(backupName) {
		t.Errorf("%d files, last %v", len(files), files[len(files)-2:])
	}
	e.app.backupDir = other // not a directory
	if e.app.saveBackup() || !e.app.backup.Error || e.app.backup.At == nil {
		t.Error("failure is not reported")
	}
}

func TestProblems(t *testing.T) {
	g := testGame()
	for i := range g.Nodes { // apart from each other
		g.Nodes[i].Lat += float64(i) / 1000
	}
	for i := range g.Teams {
		g.Teams[i].Password = "heslo"
	}
	if got := problems(g, 0, at(-60), "https://x"); len(got) != 0 {
		t.Errorf("good game has problems: %q", got)
	}
	contains := func(want string, events int, now time.Time, change func(*Game)) {
		t.Helper()
		c := g.clone()
		change(c)
		if got := strings.Join(problems(c, events, now, "https://x"), "\n"); !strings.Contains(got, want) {
			t.Errorf("%q is not in %q", want, got)
		}
	}
	contains("bez hesla, vstoupit do nich a číst jejich zprávy může kdokoli: Black", 0, at(0), func(g *Game) { g.Teams[2].Password = "" })
	contains("začátek", 0, at(0), func(g *Game) { g.Start = nil })
	contains("uplynul", 0, at(9999), func(g *Game) {})
	contains("z minula", 3, at(-60), func(g *Game) {})
	contains("nemá základnu", 0, at(0), func(g *Game) { g.Teams[0].BaseID = 0 })
	contains("nevede hrana", 0, at(0), func(g *Game) { g.Nodes[0].Neighbors = nil })
	contains("stanoviště D se nedostane", 0, at(0), func(g *Game) { g.Nodes[2].Neighbors, g.Nodes[4].Neighbors = []int{2, 6}, nil })
	contains("víc stanovišť", 0, at(0), func(g *Game) { g.Nodes[2].Name = "b" })
	contains("méně než 10 m", 0, at(0), func(g *Game) { g.Nodes[2].Lat = g.Nodes[1].Lat })
	square := [][2]float64{{49, 14}, {49, 16}, {50.0015, 16}, {50.0015, 14}}
	contains("C je mimo herní oblast", 0, at(0), func(g *Game) { g.PlayArea = square })
	inside := g.clone()
	inside.PlayArea = [][2]float64{{49, 14}, {49, 16}, {51, 16}, {51, 14}}
	if got := problems(inside, 0, at(-60), "https://x"); len(got) != 0 {
		t.Errorf("nodes in the area have problems: %q", got)
	}
	contains("podobné barvy", 0, at(0), func(g *Game) { g.Teams[1].Color = "#FF1010" })
	contains("podobná bílé", 0, at(0), func(g *Game) { g.Teams[1].Color = "#FAFAFA" })
}

// Observers have no team. They read what is for everybody, but cannot change anything.
func TestObserver(t *testing.T) {
	e := newEnv(t)
	e.do("POST", "/api/messages", `{"team_id":1,"author":"Petr","text":"ahoj"}`)
	e.do("POST", "/api/messages", `{"team_id":1,"team_only":true,"author":"Petr","text":"plan"}`)
	for _, path := range []string{"/api/game", "/api/stats", "/map", "/chat"} {
		if status, body := e.do("GET", path, ""); status != 200 {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}
	if status, body := e.do("GET", "/api/messages?team=0", ""); status != 200 || !strings.Contains(body, "ahoj") || strings.Contains(body, "plan") {
		t.Error("messages:", status, body)
	}
	for _, body := range []string{`{"team_id":0,"code":"` + e.code(2) + `"}`, `{"code":"` + e.code(2) + `"}`} {
		if status, out := e.do("POST", "/api/scan", body); status != 401 {
			t.Errorf("scan %s: %d %s", body, status, out)
		}
	}
	for _, body := range []string{`{"team_id":0,"author":"Eva","text":"x"}`, `{"author":"Eva","text":"x"}`} {
		if status, out := e.do("POST", "/api/messages", body); status != 400 {
			t.Errorf("message %s: %d %s", body, status, out)
		}
	}
	if len(e.app.events) != 0 || len(e.app.messages) != 2 {
		t.Error("an observer changed the game:", e.app.events, e.app.messages)
	}
}

func TestTeamPasswords(t *testing.T) {
	e := newEnv(t)
	admin := e.login()
	set := func(want int, password string) {
		t.Helper()
		if status, body := e.as(admin, "PUT", "/api/admin/teams/1", `{"name":"Red","color":"#FF0000","base_id":1,"password":"`+password+`"}`); status != want {
			t.Fatal(status, body)
		}
	}
	set(400, "abc")
	set(200, " tajne heslo ")
	scan := `{"team_id":1,"code":"` + e.code(2) + `"}`
	requests := []struct{ method, path, body string }{
		{"POST", "/api/scan", scan},
		{"GET", "/api/messages?team=1", ""},
		{"POST", "/api/messages", `{"team_id":1,"author":"Petr","text":"x"}`},
		{"POST", "/api/messages", `{"team_id":1,"team_only":true,"author":"Petr","text":"tajny plan"}`},
	}
	check := func(when string, want int) {
		t.Helper()
		for _, r := range requests {
			if status, body := e.do(r.method, r.path, r.body); status != want {
				t.Errorf("%s: %s %s: %d %s", when, r.method, r.path, status, body)
			}
		}
	}
	join := func(want, team int, password string) {
		t.Helper()
		if status, body := e.do("POST", "/api/login", fmt.Sprintf(`{"team_id":%d,"password":"%s"}`, team, password)); status != want {
			t.Errorf("joining %d with %q: %d %s", team, password, status, body)
		}
	}
	check("without a password", 401)
	join(403, 1, "spatne")
	join(403, 1, "")
	join(401, 9, "")
	check("with a wrong password", 401)
	join(200, 2, "") // it has no password, and its cookie is of no use for team 1
	check("in another team", 401)
	if len(e.app.events) != 0 || len(e.app.messages) != 0 {
		t.Fatal("refused requests did something")
	}
	join(200, 1, "Tajne heslo ") // as phones write it
	check("in the team", 200)
	if status, _ := e.do("GET", "/api/messages?team=2", ""); status != 200 {
		t.Error("a team without a password is closed:", status)
	}

	// No public response may contain the password, not even of an archived game.
	e.as(admin, "POST", "/api/admin/archive", `{"name":"Test"}`)
	for _, path := range []string{"/api/game", "/api/stats", "/api/stats?archive=1", "/api/export", "/api/export?archive=1", "/api/archive", "/api/messages"} {
		if status, body := e.do("GET", path, ""); status != 200 || strings.Contains(body, "tajne") || strings.Contains(body, `"password"`) {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}
	if _, body := e.do("GET", "/api/game", ""); !strings.Contains(body, `"base_id":1,"locked":true`) || strings.Count(body, `"teams"`) != 1 {
		t.Error(body)
	}
	if _, body := e.as(admin, "GET", "/api/admin/game", ""); !strings.Contains(body, `"password":"tajne heslo"`) {
		t.Error("the admin does not see the password:", body)
	}
	if info, err := os.Stat(e.app.gamePath); err != nil || info.Mode().Perm() != 0o600 {
		t.Error("game.json can be read by others", err)
	}

	set(200, "nove heslo")
	check("after a change of the password", 401)
	set(200, "")
	check("after removing the password", 200)
}

func TestDeleteGame(t *testing.T) {
	e := newEnv(t)
	e.client = e.login()
	remove := func(want int) {
		t.Helper()
		if status, body := e.do("DELETE", "/api/admin/log", ""); status != want {
			t.Error(status, body)
		}
	}
	e.scan(0, 1, e.code(2))
	e.do("POST", "/api/messages", `{"team_id":1,"author":"Petr","text":"ahoj"}`)
	e.do("PUT", "/api/admin/pause", `{"paused":true}`)

	e.store.fail = errors.New("no database")
	remove(500)
	e.store.fail = nil
	dir := e.app.backupDir
	e.app.backupDir = e.app.gamePath // not a directory
	remove(500)
	if len(e.app.events) != 1 || len(e.app.messages) != 1 || !e.app.game.paused() {
		t.Error("deleted although it failed")
	}
	e.app.backupDir = dir
	log, room := e.app.logVersion, e.app.roomVersion[0]
	remove(200)
	if len(e.app.events)+len(e.app.messages)+len(e.app.game.Pauses)+len(e.store.events)+len(e.store.messages) != 0 {
		t.Error("something is left")
	}
	if len(e.store.archives) != 0 || len(e.app.game.Teams) != 3 || len(e.app.game.Nodes) != 6 || e.app.game.Start == nil {
		t.Error("archived, or deleted the settings")
	}
	if e.app.logVersion == log || e.app.roomVersion[0] == room {
		t.Error("clients do not know about it")
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "*.json")); len(files) == 0 {
		t.Error("no backup")
	}
}

func TestKiller(t *testing.T) {
	e := newEnv(t)
	e.app.scan(t.Context(), scanInput{Team: 1, Code: e.code(2), ID: "siege"})
	e.app.scan(t.Context(), scanInput{Team: 1, Code: e.code(1), ID: "revival"})
	before := Replay(e.app.game, e.app.events, at(600))
	send := func(want int, scan string, killer int) {
		t.Helper()
		if status, body := e.do("POST", "/api/scan/killer", fmt.Sprintf(`{"scan_id":"%s","killer":%d}`, scan, killer)); status != want {
			t.Errorf("%q %d: %d %s", scan, killer, status, body)
		}
	}
	send(400, "", 2)
	send(400, "nothing", 2)
	send(400, "siege", 2)
	send(400, "revival", 1) // own team
	send(400, "revival", 9)
	send(400, "revival", 0)
	e.store.fail = errors.New("no database")
	send(500, "revival", 2)
	e.store.fail = nil
	if e.app.events[1].Killer != 0 {
		t.Fatal("wrong answer was accepted")
	}
	send(200, "revival", 3)
	send(200, "revival", 2) // the answer can be corrected
	if e.app.events[1].Killer != 2 || e.store.events[1].Killer != 2 {
		t.Error("the killer was not saved")
	}
	e.now = at(600)
	if _, body := e.do("GET", "/api/stats", ""); !strings.Contains(body, `"revivals":[[0,1,2]]`) {
		t.Error(body)
	}
	if _, body := e.do("GET", "/api/export", ""); !strings.Contains(body, `"killer": "Blue"`) {
		t.Error(body)
	}
	if after := Replay(e.app.game, e.app.events, at(600)); !maps.Equal(before.Points, after.Points) || !maps.Equal(before.Nodes, after.Nodes) {
		t.Error("the killer changed the game")
	}
	e.as(e.login(), "PUT", "/api/admin/teams/1", `{"name":"Red","color":"#FF0000","base_id":1,"password":"heslo"}`)
	send(401, "revival", 3)
	e.now = at(601)
	send(400, "revival", 3) // too late
}

func TestConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	load := func(more string) (Config, error) {
		os.WriteFile(path, []byte(`{"listen":":1","base_url":"https://x/","database_url":"x","admin_password":"long enough","secret":"0123456789abcdef"`+more+`}`), 0o600)
		return loadConfig(path)
	}
	for more, want := range map[string]string{"": "qr", `,"code_type":"qr"`: "qr", `,"code_type":"aztec"`: "aztec"} {
		if c, err := load(more); err != nil || c.CodeType != want || c.BaseURL != "https://x" {
			t.Errorf("%s: %+v %v", more, c, err)
		}
	}
	for _, more := range []string{`,"code_type":"Aztec"`, `,"codetype":"qr"`} {
		if _, err := load(more); err == nil {
			t.Error("accepted:", more)
		}
	}
}

func TestPlayArea(t *testing.T) {
	e := newEnv(t)
	e.now = at(-60) // the map is locked during the game
	admin := e.login()
	const area = `[[49,14],[49,16],[51,15]]`
	set := func(want int, corners string) {
		t.Helper()
		if status, body := e.as(admin, "PUT", "/api/admin/area", `{"corners":`+corners+`}`); status != want {
			t.Fatal(corners, status, body)
		}
	}
	shown := func() bool {
		_, body := e.do("GET", "/api/game", "")
		return strings.Contains(body, `"play_area":`+area)
	}
	set(200, area)
	if saved, err := loadGame(e.app.gamePath); !shown() || err != nil || len(saved.PlayArea) != 3 {
		t.Error("the area is not saved and shown to players", err)
	}
	for _, bad := range []string{`[[49,14],[49,16]]`, `[[49,14],[49,16],[91,15]]`, `[[49,14],[49,16],[51,181]]`, `"x"`, `[` + strings.Repeat(`[1,1],`, maxCorners) + `[1,1]]`} {
		set(400, bad)
	}
	if !shown() {
		t.Error("a wrong area replaced the good one")
	}
	set(200, `[]`)
	if _, body := e.do("GET", "/api/game", ""); strings.Contains(body, "play_area") {
		t.Error("the area is not removed")
	}
}

func TestInArea(t *testing.T) {
	g := &Game{PlayArea: [][2]float64{{0, 0}, {0, 10}, {10, 10}, {10, 6}, {4, 6}, {4, 4}, {10, 4}, {10, 0}}} // like U
	for place, want := range map[[2]float64]bool{{2, 5}: true, {8, 2}: true, {8, 8}: true, {8, 5}: false, {11, 2}: false, {-1, 5}: false, {5, -1}: false, {5, 11}: false} {
		if g.inArea(place[0], place[1]) != want {
			t.Error(place, !want)
		}
	}
}
