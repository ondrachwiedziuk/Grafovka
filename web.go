package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

//go:embed web
var webFiles embed.FS

// handlerFunc returns what to send as JSON, or an error.
type handlerFunc func(r *http.Request) (any, error)

func (a *App) handler(ctx context.Context) http.Handler {
	mux := http.NewServeMux()
	assets := loadAssets()
	for pattern, file := range map[string]string{
		"GET /{$}": "index.html", "GET /map": "map.html", "GET /c/{code}": "map.html",
		"GET /stats": "stats.html", "GET /chat": "chat.html", "GET /screen": "screen.html", "GET /rules": "rules.html", "GET /admin": "admin.html",
	} {
		mux.Handle(pattern, assets[file])
	}
	for name, asset := range assets {
		mux.Handle("GET /static/"+name, asset)
	}

	mux.HandleFunc("GET /api/stream", func(w http.ResponseWriter, r *http.Request) { a.stream(ctx, w, r) })
	mux.HandleFunc("GET /api/export", a.export)
	mux.HandleFunc("GET /api/rules", func(w http.ResponseWriter, r *http.Request) {
		text, err := os.ReadFile(rulesFile)
		if err != nil {
			reply(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(text)
	})
	public := func(pattern string, h handlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			v, err := h(r)
			reply(w, v, err)
		})
	}
	public("GET /api/game", a.getGame)
	public("GET /api/stats", a.getStats)
	mux.HandleFunc("POST /api/login", a.joinTeam)
	public("GET /api/archive", a.getArchives)
	public("GET /api/messages", a.getMessages)
	public("POST /api/messages", a.postMessage)
	public("POST /api/scan", a.postScan)
	public("POST /api/scan/location", a.postLocation)
	public("POST /api/scan/killer", a.postKiller)

	mux.HandleFunc("POST /api/admin/login", a.login)
	adminOnly := func(pattern string, h handlerFunc) {
		public(pattern, func(r *http.Request) (any, error) {
			if !a.isAdmin(r) {
				return nil, userError{http.StatusUnauthorized, "Přihlas se jako admin."}
			}
			return h(r)
		})
	}
	// Requests which change the game return the settings after the change.
	admin := func(pattern string, h func(r *http.Request) error) {
		adminOnly(pattern, func(r *http.Request) (any, error) {
			if err := h(r); err != nil {
				return nil, err
			}
			return a.adminGame(), nil
		})
	}
	adminOnly("GET /api/admin/messages", a.adminMessages)
	adminOnly("POST /api/admin/messages", a.adminPostMessage)
	adminOnly("DELETE /api/admin/messages/{id}", func(r *http.Request) (any, error) {
		return struct{}{}, a.deleteMessage(r.Context(), int64(pathID(r)))
	})
	adminOnly("GET /api/admin/log", a.getLog)
	adminOnly("GET /api/admin/log/{id}/effect", a.getEffect)
	admin("DELETE /api/admin/log/{id}", a.deleteEvent)
	admin("POST /api/admin/archive", a.postArchive)
	admin("DELETE /api/admin/log", a.deleteGame)
	admin("DELETE /api/admin/archive/{id}", a.deleteArchive)
	admin("PUT /api/admin/pause", a.putPause)
	admin("GET /api/admin/game", func(*http.Request) error { return nil })
	admin("PUT /api/admin/schedule", a.putSchedule)
	admin("PUT /api/admin/scores", a.putScores)
	admin("POST /api/admin/teams", a.postTeam)
	admin("PUT /api/admin/teams/{id}", a.putTeam)
	admin("DELETE /api/admin/teams/{id}", a.deleteTeam)
	admin("POST /api/admin/nodes", a.postNode)
	admin("PUT /api/admin/nodes/{id}", a.putNode)
	admin("DELETE /api/admin/nodes/{id}", a.deleteNode)
	admin("POST /api/admin/edges", a.toggleEdge)
	admin("PUT /api/admin/area", a.putArea)

	return http.NewCrossOriginProtection().Handler(headers(mux))
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; "+
			"img-src 'self' data: blob: https://tile.openstreetmap.org; media-src 'self' blob:; frame-ancestors 'none'")
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		next.ServeHTTP(w, r)
	})
}

// asset is a static file, kept in memory also compressed, as phones load it over mobile data.
type asset struct {
	contentType, etag string
	plain, gzipped    []byte
}

func loadAssets() map[string]asset {
	types := map[string]string{".woff": "font/woff", ".js": "text/javascript; charset=utf-8", ".svg": "image/svg+xml"}
	assets := map[string]asset{}
	err := fs.WalkDir(webFiles, "web", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := webFiles.ReadFile(name)
		if err != nil {
			return err
		}
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		z.Write(data)
		z.Close()
		ext := path.Ext(name)
		t := types[ext]
		if t == "" {
			t = mime.TypeByExtension(ext)
		}
		assets[strings.TrimPrefix(name, "web/")] = asset{t, fmt.Sprintf(`"%x"`, sha256.Sum256(data))[:18] + `"`, data, b.Bytes()}
		return nil
	})
	if err != nil {
		panic(err) // the files are inside of the binary
	}
	return assets
}

func (s asset) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", s.contentType)
	h.Set("Cache-Control", "no-cache") // may be cached, but has to be checked with ETag
	h.Set("ETag", s.etag)
	h.Set("Vary", "Accept-Encoding")
	if r.Header.Get("If-None-Match") == s.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	data := s.plain
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") && len(s.gzipped) < len(s.plain) {
		h.Set("Content-Encoding", "gzip")
		data = s.gzipped
	}
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.Write(data)
}

func reply(w http.ResponseWriter, v any, err error) {
	status := http.StatusOK
	if err != nil {
		var u userError
		if !errors.As(err, &u) {
			log.Printf("error: %v", err)
			u = userError{http.StatusInternalServerError, "Chyba serveru, zkus to prosím znovu."}
		}
		status, v = u.status, map[string]string{"error": u.msg}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func decode[T any](r *http.Request) (v T, err error) {
	if json.NewDecoder(r.Body).Decode(&v) != nil {
		err = userErrorf("Neplatný požadavek.")
	}
	return v, err
}

// stream sends the state every second as Server-Sent Events.
func (a *App) stream(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // nginx would wait for more data
	// The big screen is for players even if the admin is logged in there.
	admin := a.isAdmin(r) && r.FormValue("view") != "player"
	control := http.NewResponseController(w)
	control.SetReadDeadline(time.Time{}) // otherwise ReadTimeout of the server ends the stream
	for {
		message, changed := a.current(admin)
		control.SetWriteDeadline(time.Now().Add(10 * time.Second)) // drops phones which disappeared
		if _, err := fmt.Fprintf(w, "data: %s\n\n", message); err != nil {
			return
		}
		if err := control.Flush(); err != nil {
			return
		}
		select {
		case <-changed:
		case <-r.Context().Done():
			return
		case <-ctx.Done():
			return
		}
	}
}

// gameMessage is the settings for players. It must contain neither passwords of teams, hence
// Teams replace those of Game, nor codes of nodes.
type gameMessage struct {
	*Game
	Teams       []publicTeam `json:"teams"`
	Version     int64        `json:"version"`
	FeedbackURL string       `json:"feedback_url,omitempty"`
}

type publicTeam struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Color  string `json:"color"`
	BaseID int    `json:"base_id"`
	Locked bool   `json:"locked"` // a password is needed
}

func newGameMessage(g *Game, version int64) gameMessage {
	m := gameMessage{Game: g, Teams: []publicTeam{}, Version: version}
	for _, t := range g.Teams {
		m.Teams = append(m.Teams, publicTeam{t.ID, t.Name, t.Color, t.BaseID, t.Password != ""})
	}
	return m
}

func (a *App) getGame(*http.Request) (any, error) {
	snap, version := a.snapshot()
	m := newGameMessage(snap.Game, version)
	m.FeedbackURL = a.cfg.FeedbackURL
	return m, nil
}

// joinTeam checks the password of a team and gives the player a cookie for it.
func (a *App) joinTeam(w http.ResponseWriter, r *http.Request) {
	in, err := decode[struct {
		Team     int    `json:"team_id"`
		Password string `json:"password"`
	}](r)
	if err != nil {
		reply(w, nil, err)
		return
	}
	snap, _ := a.snapshot()
	t := snap.Game.team(in.Team)
	if t == nil {
		reply(w, nil, errNoTeam)
		return
	}
	// Phones like to add a capital letter or a space.
	if !samePassword(teamSlots, strings.ToLower(clean(in.Password)), strings.ToLower(t.Password)) {
		reply(w, nil, userError{http.StatusForbidden, "Špatné heslo týmu."})
		return
	}
	setCookie(w, r, teamCookie, a.signTeam(t), teamTime)
	reply(w, struct{}{}, nil)
}

var errNoTeam = userError{http.StatusUnauthorized, "Tento tým neexistuje, vyber si tým znovu."}

// member refuses players who have not given the password of the team.
func (a *App) member(r *http.Request, team int) error {
	snap, _ := a.snapshot()
	t := snap.Game.team(team)
	if t == nil {
		return errNoTeam
	}
	if t.Password == "" {
		return nil
	}
	c, err := r.Cookie(teamCookie)
	if err != nil || !hmac.Equal([]byte(c.Value), []byte(a.signTeam(t))) {
		return userError{http.StatusUnauthorized, "Nejdřív zadej heslo týmu."}
	}
	return nil
}

// signTeam depends on the password too, so changing it logs the team out.
func (a *App) signTeam(t *Team) string {
	h := hmac.New(sha256.New, []byte(a.cfg.Secret+"\x00team"))
	fmt.Fprintf(h, "%d %s", t.ID, t.Password)
	return hex.EncodeToString(h.Sum(nil))
}

func (a *App) postScan(r *http.Request) (any, error) {
	in, err := decode[scanInput](r)
	if err != nil {
		return nil, err
	}
	if err := a.member(r, in.Team); err != nil {
		return nil, err
	}
	return a.scan(r.Context(), in)
}

// getStats returns the whole history of the current game, or of an archived one. Times are
// in seconds of the game.
func (a *App) getStats(r *http.Request) (any, error) {
	snap, version, err := a.requested(r)
	if err != nil {
		return nil, err
	}
	g := snap.Game
	phase, _ := g.phase(snap.Saved)
	out := struct {
		gameMessage
		Phase    string   `json:"phase"`
		Until    int      `json:"until"`    // how much of the game is over
		Changes  [][4]int `json:"changes"`  // time, node, owner, attacker
		Scores   [][3]int `json:"scores"`   // time, team, points added
		Revivals [][3]int `json:"revivals"` // time, team, which team killed the player or 0
	}{newGameMessage(g, version), phase, 0, [][4]int{}, [][3]int{}, [][3]int{}}
	if phase == "unset" || phase == "waiting" {
		return out, nil
	}
	secs := func(d time.Duration) int { return int(d / time.Second) }
	out.Until = secs(min(g.played(snap.Saved), g.length()))
	state := Replay(g, snap.Events, snap.Saved)
	for _, c := range state.Changes {
		out.Changes = append(out.Changes, [4]int{secs(c.At), c.Node, c.Owner, c.Attacker})
	}
	for _, s := range state.Scores {
		out.Scores = append(out.Scores, [3]int{secs(s.At), s.Team, s.Points})
	}
	for _, v := range state.Revivals {
		out.Revivals = append(out.Revivals, [3]int{secs(v.At), v.Team, v.Killer})
	}
	return out, nil
}

// export returns the event log as event.json. Team 0 is a cancelled siege, see Event.
func (a *App) export(w http.ResponseWriter, r *http.Request) {
	type event struct {
		ID        int64     `json:"id"`
		Timestamp time.Time `json:"timestamp"`
		TeamID    int       `json:"team_id"`
		Team      string    `json:"team"`
		NodeID    int       `json:"node_id"`
		Node      string    `json:"node"`
		KillerID  int       `json:"killer_id,omitempty"` // of a revival, if it is known
		Killer    string    `json:"killer,omitempty"`
		// Only for the admin:
		Player   string   `json:"player,omitempty"`
		Distance *float64 `json:"distance,omitempty"`
		Accuracy *float64 `json:"accuracy,omitempty"`
	}
	snap, _, err := a.requested(r)
	if err != nil {
		reply(w, nil, err)
		return
	}
	admin := a.isAdmin(r)
	out := []event{}
	for _, e := range snap.Events {
		x := event{ID: e.ID, Timestamp: e.At.UTC(), TeamID: e.Team, NodeID: e.Node, KillerID: e.Killer}
		if t := snap.Game.team(e.Killer); t != nil {
			x.Killer = t.Name
		}
		if t := snap.Game.team(e.Team); t != nil {
			x.Team = t.Name
		}
		if n := snap.Game.node(e.Node); n != nil {
			x.Node = n.Name
		}
		if admin {
			x.Player, x.Distance, x.Accuracy = e.Player, e.Distance, e.Accuracy
		}
		out = append(out, x)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="event.json"`)
	w.Header().Set("Cache-Control", "no-store")
	e := json.NewEncoder(w)
	e.SetIndent("", "  ")
	e.Encode(out)
}

// Admin

const (
	sessionCookie = "grafovka_admin"
	sessionTime   = 7 * 24 * time.Hour
	teamCookie    = "grafovka_team"
	teamTime      = 30 * 24 * time.Hour
)

// These slow down guessing of passwords: only so many can be wrong in a second.
var adminSlots, teamSlots = make(chan struct{}, 4), make(chan struct{}, 8)

func samePassword(slots chan struct{}, given, want string) bool {
	slots <- struct{}{}
	defer func() { <-slots }()
	x, y := sha256.Sum256([]byte(given)), sha256.Sum256([]byte(want))
	if !hmac.Equal(x[:], y[:]) {
		time.Sleep(time.Second)
		return false
	}
	return true
}

func setCookie(w http.ResponseWriter, r *http.Request, name, value string, valid time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: int(valid.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	in, err := decode[struct {
		Password string `json:"password"`
	}](r)
	if err != nil {
		reply(w, nil, err)
		return
	}
	if !samePassword(adminSlots, in.Password, a.cfg.AdminPassword) {
		reply(w, nil, userError{http.StatusForbidden, "Špatné heslo."})
		return
	}
	expires := strconv.FormatInt(a.now().Add(sessionTime).Unix(), 10)
	setCookie(w, r, sessionCookie, expires+"."+a.sign(expires), sessionTime)
	reply(w, a.adminGame(), nil)
}

// sign depends on the password too, so changing it logs everybody out.
func (a *App) sign(expires string) string {
	h := hmac.New(sha256.New, []byte(a.cfg.Secret+"\x00"+a.cfg.AdminPassword))
	h.Write([]byte("admin session " + expires))
	return hex.EncodeToString(h.Sum(nil))
}

func (a *App) isAdmin(r *http.Request) bool {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}
	expires, signature, _ := strings.Cut(c.Value, ".")
	unix, err := strconv.ParseInt(expires, 10, 64)
	return err == nil && hmac.Equal([]byte(signature), []byte(a.sign(expires))) && a.now().Unix() < unix
}

type codeMessage struct {
	Code string `json:"code"`
	URL  string `json:"url"`
}

type adminMessage struct {
	gameMessage
	Teams    []Team              `json:"teams"` // with passwords
	Codes    map[int]codeMessage `json:"codes"`
	CodeType string              `json:"code_type"` // on labels, see Config
	Events   int                 `json:"events"`    // size of the log
	Problems []string            `json:"problems"`  // the check before the game
}

func (a *App) adminGame() adminMessage {
	snap, version := a.snapshot()
	m := adminMessage{newGameMessage(snap.Game, version), snap.Game.Teams, map[int]codeMessage{}, a.cfg.CodeType, len(snap.Events),
		problems(snap.Game, len(snap.Events), snap.Saved, a.cfg.BaseURL)}
	for _, n := range snap.Game.Nodes {
		code := a.nodeCode(n)
		m.Codes[n.ID] = codeMessage{code, a.codeURL(code)}
	}
	return m
}

func (a *App) putSchedule(r *http.Request) error {
	in, err := decode[struct {
		Start    *time.Time `json:"start"`
		Duration int        `json:"duration_minutes"`
	}](r)
	if err != nil {
		return err
	}
	return a.edit(r.Context(), func(g *Game) error {
		g.Start, g.Duration = in.Start, in.Duration
		return nil
	})
}

// putScores shows or hides the scores for players.
func (a *App) putScores(r *http.Request) error {
	in, err := decode[struct {
		Hidden bool `json:"hidden"`
	}](r)
	if err != nil {
		return err
	}
	return a.edit(r.Context(), func(g *Game) error {
		g.HideScores = in.Hidden
		return nil
	})
}

func (a *App) putPause(r *http.Request) error {
	in, err := decode[struct {
		Paused bool `json:"paused"`
	}](r)
	if err != nil {
		return err
	}
	return a.pause(r.Context(), in.Paused)
}

func queryID(r *http.Request, name string) int {
	id, _ := strconv.Atoi(r.URL.Query().Get(name))
	return id
}

func pathID(r *http.Request) int {
	id, _ := strconv.Atoi(r.PathValue("id")) // 0 is not found later
	return id
}

var errNotFound = userError{http.StatusNotFound, "Tohle už neexistuje, načti stránku znovu."}

func (a *App) postTeam(r *http.Request) error {
	t, err := decode[Team](r)
	if err != nil {
		return err
	}
	return a.edit(r.Context(), func(g *Game) error {
		t.ID = 1
		for _, other := range g.Teams {
			t.ID = max(t.ID, other.ID+1)
		}
		g.Teams = append(g.Teams, t)
		return nil
	})
}

func (a *App) putTeam(r *http.Request) error {
	in, err := decode[Team](r)
	if err != nil {
		return err
	}
	return a.edit(r.Context(), func(g *Game) error {
		t := g.team(pathID(r))
		if t == nil {
			return errNotFound
		}
		t.Name, t.Color, t.BaseID, t.Password = in.Name, in.Color, in.BaseID, in.Password
		return nil
	})
}

func (a *App) deleteTeam(r *http.Request) error {
	id := pathID(r)
	return a.edit(r.Context(), func(g *Game) error {
		if g.team(id) == nil {
			return errNotFound
		}
		g.Teams = slices.DeleteFunc(g.Teams, func(t Team) bool { return t.ID == id })
		return nil
	})
}

func (a *App) postNode(r *http.Request) error {
	n, err := decode[Node](r)
	if err != nil {
		return err
	}
	return a.edit(r.Context(), func(g *Game) error {
		n.ID, n.Neighbors = 1, nil
		for _, other := range g.Nodes {
			n.ID = max(n.ID, other.ID+1)
		}
		for id := 1; n.ID > maxNodeID && id <= maxNodeID; id++ { // fill the gaps
			if g.node(id) == nil {
				n.ID = id
			}
		}
		g.Nodes = append(g.Nodes, n)
		return nil
	})
}

func (a *App) putNode(r *http.Request) error {
	in, err := decode[Node](r)
	if err != nil {
		return err
	}
	return a.edit(r.Context(), func(g *Game) error {
		n := g.node(pathID(r))
		if n == nil {
			return errNotFound
		}
		n.Name, n.Lat, n.Lon = in.Name, in.Lat, in.Lon
		return nil
	})
}

func (a *App) deleteNode(r *http.Request) error {
	id := pathID(r)
	return a.edit(r.Context(), func(g *Game) error {
		if g.node(id) == nil {
			return errNotFound
		}
		g.Nodes = slices.DeleteFunc(g.Nodes, func(n Node) bool { return n.ID == id })
		for i := range g.Nodes {
			g.Nodes[i].Neighbors = slices.DeleteFunc(g.Nodes[i].Neighbors, func(n int) bool { return n == id })
		}
		for i := range g.Teams {
			if g.Teams[i].BaseID == id {
				g.Teams[i].BaseID = 0
			}
		}
		return nil
	})
}

// putArea sets the play area; no corners remove it.
func (a *App) putArea(r *http.Request) error {
	in, err := decode[struct {
		Corners [][2]float64 `json:"corners"`
	}](r)
	if err != nil {
		return err
	}
	return a.edit(r.Context(), func(g *Game) error {
		g.PlayArea = in.Corners
		return nil
	})
}

// toggleEdge adds the edge between two nodes, or removes it if it is there.
func (a *App) toggleEdge(r *http.Request) error {
	in, err := decode[struct{ A, B int }](r)
	if err != nil {
		return err
	}
	return a.edit(r.Context(), func(g *Game) error {
		x, y := g.node(in.A), g.node(in.B)
		if x == nil || y == nil || x == y {
			return errNotFound
		}
		if !slices.Contains(x.Neighbors, y.ID) {
			x.Neighbors = append(x.Neighbors, y.ID) // normalize adds the other direction
			return nil
		}
		x.Neighbors = slices.DeleteFunc(x.Neighbors, func(n int) bool { return n == y.ID })
		y.Neighbors = slices.DeleteFunc(y.Neighbors, func(n int) bool { return n == x.ID })
		return nil
	})
}
