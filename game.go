package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Game is game.json: everything the organizers set up, and pauses of the game. What teams
// did during the game is not here, that is only in the event log.
type Game struct {
	Start    *time.Time   `json:"start"` // nil until the admin sets it
	Duration int          `json:"duration_minutes"`
	PlayArea [][2]float64 `json:"play_area,omitempty"` // where players should stay, an optional polygon of [lat, lon]
	// HideScores hides points, statistics and the log from players, but not the map.
	HideScores bool    `json:"hide_scores"`
	Pauses     []Pause `json:"pauses,omitempty"`
	Teams      []Team  `json:"teams"`
	Nodes      []Node  `json:"nodes"`
}

type Pause struct {
	From time.Time  `json:"from"`
	To   *time.Time `json:"to"` // nil if the game is paused now
}

type Team struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Color  string `json:"color"`
	BaseID int    `json:"base_id"` // 0 if the team has no base yet
	// Password is needed to join the team, unless it is empty. It is readable, so that the
	// organizers can tell it to players who forgot it. Only the admin may get it, see gameMessage.
	Password string `json:"password,omitempty"`
}

type Node struct {
	ID        int     `json:"id"`
	Name      string  `json:"name"`
	Lat       float64 `json:"lat"`
	Lon       float64 `json:"lon"`
	Neighbors []int   `json:"neighbors"`
}

const (
	maxNodeID   = 999     // the id has three digits in the code
	maxDuration = 48 * 60 // minutes
	maxCorners  = 200     // of the play area
)

var colorPattern = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// loadGame reads game.json. A missing file is an empty game, to be set up by the admin.
func loadGame(path string) (*Game, error) {
	g := &Game{Duration: 60}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal(data, g); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	if err := g.normalize(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return g, nil
}

func (g *Game) save(path string) error {
	data, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(path, append(data, '\n'), 0o600) // passwords of teams are inside
}

// writeFile replaces the file atomically, so that a crash cannot leave half of it.
func writeFile(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".grafovka-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // fails after the rename, which is fine
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (g *Game) clone() *Game {
	c := *g
	c.Teams = slices.Clone(g.Teams)
	c.Nodes = slices.Clone(g.Nodes)
	c.Pauses = slices.Clone(g.Pauses)
	c.PlayArea = slices.Clone(g.PlayArea)
	for i := range c.Nodes {
		c.Nodes[i].Neighbors = slices.Clone(c.Nodes[i].Neighbors)
	}
	return &c
}

func (g *Game) length() time.Duration { return time.Duration(g.Duration) * time.Minute }

func (g *Game) paused() bool {
	return len(g.Pauses) > 0 && g.Pauses[len(g.Pauses)-1].To == nil
}

// played returns the game time: how long the game has been played, without pauses.
// It is negative before the start.
func (g *Game) played(t time.Time) time.Duration {
	d := t.Sub(*g.Start)
	for _, p := range g.Pauses {
		from, to := p.From, t
		if from.Before(*g.Start) {
			from = *g.Start
		}
		if p.To != nil && p.To.Before(t) {
			to = *p.To
		}
		if to.After(from) {
			d -= to.Sub(from)
		}
	}
	return d
}

// wall is the opposite of played: when the game had been played for the given time.
func (g *Game) wall(played time.Duration) time.Time {
	t := g.Start.Add(played)
	for _, p := range g.Pauses {
		from := p.From
		if from.Before(*g.Start) {
			from = *g.Start
		}
		if p.To == nil || !t.After(from) {
			break
		}
		if p.To.After(from) {
			t = t.Add(p.To.Sub(from))
		}
	}
	return t
}

// phase returns the phase of the game and the time until the next one.
func (g *Game) phase(now time.Time) (string, time.Duration) {
	if g.Start == nil {
		return "unset", 0
	}
	if now.Before(*g.Start) {
		return "waiting", g.Start.Sub(now)
	}
	left := g.length() - g.played(now)
	switch {
	case left <= 0:
		return "ended", 0
	case g.paused():
		return "paused", left
	}
	return "running", left
}

func (g *Game) team(id int) *Team {
	if i := slices.IndexFunc(g.Teams, func(t Team) bool { return t.ID == id }); i >= 0 {
		return &g.Teams[i]
	}
	return nil
}

func (g *Game) node(id int) *Node {
	if i := slices.IndexFunc(g.Nodes, func(n Node) bool { return n.ID == id }); i >= 0 {
		return &g.Nodes[i]
	}
	return nil
}

// bases maps a node to the team which has its base there.
func (g *Game) bases() map[int]int {
	b := map[int]int{}
	for _, t := range g.Teams {
		if t.BaseID != 0 {
			b[t.BaseID] = t.ID
		}
	}
	return b
}

func validPlace(lat, lon float64) bool {
	return lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180
}

// inArea says if the place is in the play area, which has to be set. It counts how many sides
// are crossed on the way from the place to the east.
func (g *Game) inArea(lat, lon float64) bool {
	in := false
	for i, a := range g.PlayArea {
		b := g.PlayArea[(i+1)%len(g.PlayArea)]
		if (a[0] > lat) != (b[0] > lat) && lon < a[1]+(lat-a[0])/(b[0]-a[0])*(b[1]-a[1]) {
			in = !in
		}
	}
	return in
}

// normalize tidies the game up and checks it. Errors are shown to the admin, hence in Czech.
func (g *Game) normalize() error {
	if g.Duration < 1 || g.Duration > maxDuration {
		return userErrorf("Délka hry musí být 1 až %d minut.", maxDuration)
	}
	for i, p := range g.Pauses {
		last := i == len(g.Pauses)-1
		if (p.To == nil && !last) || (p.To != nil && p.To.Before(p.From)) || (i > 0 && p.From.Before(*g.Pauses[i-1].To)) {
			return userErrorf("Pauzy hry nejdou po sobě.")
		}
	}
	if n := len(g.PlayArea); n != 0 && (n < 3 || n > maxCorners) {
		return userErrorf("Herní oblast musí mít 3 až %d rohů, nebo žádný.", maxCorners)
	}
	for _, c := range g.PlayArea {
		if !validPlace(c[0], c[1]) {
			return userErrorf("Herní oblast má neplatné souřadnice.")
		}
	}
	if g.Teams == nil {
		g.Teams = []Team{}
	}
	if g.Nodes == nil {
		g.Nodes = []Node{}
	}

	nodes := map[int]*Node{}
	for i := range g.Nodes {
		n := &g.Nodes[i]
		n.Name = strings.Join(strings.Fields(n.Name), " ")
		switch {
		case n.ID < 1 || n.ID > maxNodeID:
			return userErrorf("ID stanoviště musí být 1 až %d.", maxNodeID)
		case nodes[n.ID] != nil:
			return userErrorf("Stanoviště s ID %d je tu dvakrát.", n.ID)
		case n.Name == "" || len([]rune(n.Name)) > 60:
			return userErrorf("Název stanoviště musí mít 1 až 60 znaků.")
		case !validPlace(n.Lat, n.Lon):
			return userErrorf("Stanoviště %s má neplatné souřadnice.", n.Name)
		}
		nodes[n.ID] = n
	}

	// Edges go both ways, even if the file lists only one of them.
	edges := map[[2]int]bool{}
	for id, n := range nodes {
		for _, other := range n.Neighbors {
			if nodes[other] == nil {
				return userErrorf("Stanoviště %s sousedí s neexistujícím ID %d.", n.Name, other)
			}
			if other != id {
				edges[[2]int{id, other}] = true
				edges[[2]int{other, id}] = true
			}
		}
	}
	for _, n := range nodes {
		n.Neighbors = []int{}
	}
	for e := range edges {
		nodes[e[0]].Neighbors = append(nodes[e[0]].Neighbors, e[1])
	}
	for _, n := range nodes {
		slices.Sort(n.Neighbors)
	}

	ids, names, bases := map[int]bool{}, map[string]bool{}, map[int]bool{}
	for i := range g.Teams {
		t := &g.Teams[i]
		t.Name = strings.Join(strings.Fields(t.Name), " ")
		t.Password = clean(t.Password)
		key := strings.ToLower(t.Name)
		switch {
		case t.ID < 1 || ids[t.ID]:
			return userErrorf("Tým %s nemá platné a jedinečné ID.", t.Name)
		case t.Name == "" || len([]rune(t.Name)) > 40:
			return userErrorf("Název týmu musí mít 1 až 40 znaků.")
		case names[key]:
			return userErrorf("Tým %s už existuje.", t.Name)
		case t.Password != "" && (len([]rune(t.Password)) < 4 || len([]rune(t.Password)) > 40):
			return userErrorf("Heslo týmu %s musí mít 4 až 40 znaků, nebo žádné.", t.Name)
		case !colorPattern.MatchString(t.Color):
			return userErrorf("Barva týmu %s musí být ve tvaru #RRGGBB.", t.Name)
		case t.BaseID != 0 && nodes[t.BaseID] == nil:
			return userErrorf("Základna týmu %s neexistuje.", t.Name)
		case t.BaseID != 0 && bases[t.BaseID]:
			return userErrorf("Základna týmu %s už patří jinému týmu.", t.Name)
		}
		ids[t.ID], names[key], bases[t.BaseID] = true, true, true
	}
	return nil
}
