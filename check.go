package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// problems is the check before the game: what the organizers have probably forgotten.
// It is shown to the admin, hence in Czech.
func problems(g *Game, events int, now time.Time, baseURL string) []string {
	out := []string{}
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }

	phase, _ := g.phase(now)
	switch phase {
	case "unset":
		add("Hra nemá nastavený začátek.")
	case "ended":
		add("Čas hry už uplynul, nastav nový začátek.")
	}
	if events > 0 && (phase == "unset" || phase == "waiting") {
		add("V záznamu je %d skenů z minula. Archivuj nebo smaž hru, ať začíná od nuly.", events)
	}
	if len(g.Teams) < 2 {
		add("Hra potřebuje aspoň dva týmy.")
	}
	if len(g.Nodes) == 0 {
		add("Mapa je prázdná.")
	}
	if g.HideScores {
		add("Skóre je před hráči skryté.")
	}
	if !strings.HasPrefix(baseURL, "https://") {
		add("Adresa v kódech na štítcích (%s) nezačíná https://, telefony na ní nepovolí kameru ani polohu.", baseURL)
	}

	var open []string
	for _, t := range g.Teams {
		if t.Password == "" {
			open = append(open, t.Name)
		}
	}
	if len(open) > 0 {
		add("Týmy bez hesla, vstoupit do nich a číst jejich zprávy může kdokoli: %s.", strings.Join(open, ", "))
	}

	bases := g.bases()
	reached := map[int]bool{}
	for _, t := range g.Teams {
		if t.BaseID == 0 {
			add("Tým %s nemá základnu, takže nemůže nic obsadit.", t.Name)
			continue
		}
		found := false
		for queue := []int{t.BaseID}; len(queue) > 0; queue = queue[1:] {
			for _, next := range g.node(queue[0]).Neighbors {
				if bases[next] == 0 {
					found = true
					if !reached[next] {
						reached[next] = true
						queue = append(queue, next)
					}
				}
			}
		}
		if !found {
			add("Ze základny týmu %s nevede hrana na žádné stanoviště k obsazení.", t.Name)
		}
	}
	names := map[string]bool{}
	for i, n := range g.Nodes {
		if bases[n.ID] == 0 && !reached[n.ID] {
			add("Na stanoviště %s se nedostane žádný tým.", n.Name)
		}
		if len(g.PlayArea) > 0 && !g.inArea(n.Lat, n.Lon) {
			add("Stanoviště %s je mimo herní oblast.", n.Name)
		}
		key := strings.ToLower(n.Name)
		if names[key] {
			add("Název %s má víc stanovišť.", n.Name)
		}
		names[key] = true
		for _, m := range g.Nodes[:i] {
			if (location{Lat: n.Lat, Lon: n.Lon}).distance(m) < maxDistance {
				add("Stanoviště %s a %s jsou od sebe méně než %d m.", m.Name, n.Name, maxDistance)
			}
		}
	}
	for i, t := range g.Teams {
		if colorDistance(t.Color, "#ffffff") < 60 {
			add("Barva týmu %s je podobná bílé, kterou mají neobsazená stanoviště.", t.Name)
		}
		for _, u := range g.Teams[:i] {
			if colorDistance(t.Color, u.Color) < 60 {
				add("Týmy %s a %s mají podobné barvy.", u.Name, t.Name)
			}
		}
	}
	return out
}

// colorDistance is a rough one, between colors like #RRGGBB: 0 is the same, 441 is black and white.
func colorDistance(a, b string) float64 {
	sum := 0.0
	for i := 1; i < 7; i += 2 {
		x, _ := strconv.ParseUint(a[i:i+2], 16, 8)
		y, _ := strconv.ParseUint(b[i:i+2], 16, 8)
		sum += (float64(x) - float64(y)) * (float64(x) - float64(y))
	}
	return math.Sqrt(sum)
}
