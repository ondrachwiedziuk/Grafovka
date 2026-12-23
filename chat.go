package main

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Messages are in rooms: one for everybody, and one for each team with the organizers.
// The room of a team is only for its members, see App.member.

type Message struct {
	ID     int64     `json:"id"`
	At     time.Time `json:"timestamp"`
	Room   int       `json:"room"`    // team id, or 0 for everybody
	Team   int       `json:"team_id"` // of the author, 0 for organizers
	Author string    `json:"author"`
	Text   string    `json:"text"`
}

const (
	maxAuthor   = 30
	maxText     = 500
	roomHistory = 100 // how many messages of each room clients get
	floodLimit  = 10  // messages of one team in floodTime
	floodTime   = 10 * time.Second
)

// clean makes one line of the text, without characters that the database refuses.
func clean(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\x00", "")), " ")
}

func shorten(s string, length int) string {
	if r := []rune(s); len(r) > length {
		return string(r[:length])
	}
	return s
}

func (a *App) post(ctx context.Context, m Message) error {
	m.Author = clean(m.Author)
	m.Text = strings.TrimSpace(strings.ReplaceAll(m.Text, "\x00", ""))
	if m.Author == "" || len([]rune(m.Author)) > maxAuthor {
		return userErrorf("Přezdívka musí mít 1 až %d znaků.", maxAuthor)
	}
	if m.Text == "" || len([]rune(m.Text)) > maxText {
		return userErrorf("Zpráva musí mít 1 až %d znaků.", maxText)
	}

	a.writing.Lock()
	defer a.writing.Unlock()
	if (m.Team != 0 && a.game.team(m.Team) == nil) || (m.Room != 0 && a.game.team(m.Room) == nil) {
		return userErrorf("Tento tým neexistuje, vyber si tým znovu.")
	}
	m.At = a.now().Truncate(time.Microsecond)
	recent := 0
	for _, old := range slices.Backward(a.messages) {
		if m.At.Sub(old.At) > floodTime {
			break
		}
		if old.Team == m.Team {
			recent++
		}
	}
	if m.Team != 0 && recent >= floodLimit {
		return userError{http.StatusTooManyRequests, "Tým píše moc rychle, chvilku počkejte."}
	}
	ctx, cancel := dbContext(ctx)
	defer cancel()
	id, err := a.store.AddMessage(ctx, m)
	if err != nil {
		return err
	}
	m.ID = id
	a.mu.Lock()
	defer a.mu.Unlock()
	a.messages = append(a.messages, m)
	a.roomChanged(m.Room)
	return nil
}

func (a *App) deleteMessage(ctx context.Context, id int64) error {
	a.writing.Lock()
	defer a.writing.Unlock()
	i := slices.IndexFunc(a.messages, func(m Message) bool { return m.ID == id })
	if i < 0 {
		return errNotFound
	}
	ctx, cancel := dbContext(ctx)
	defer cancel()
	if err := a.store.DeleteMessage(ctx, id); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	room := a.messages[i].Room
	a.messages = slices.Delete(slices.Clone(a.messages), i, i+1)
	a.roomChanged(room)
	return nil
}

// roomChanged tells clients to load the room again. Call with both locks held.
func (a *App) roomChanged(room int) {
	versions := map[int]int64{room: 0}
	for r, v := range a.roomVersion {
		versions[r] = v
	}
	versions[room] = max(versions[room]+1, a.version) // never the same as before a restart
	a.roomVersion = versions
	a.publish()
}

// room returns the last messages of one room.
func room(messages []Message, id int) []Message {
	out := []Message{}
	for _, m := range messages {
		if m.Room == id {
			out = append(out, m)
		}
	}
	return out[max(0, len(out)-roomHistory):]
}

// getMessages returns the room for everybody, and that of the team.
func (a *App) getMessages(r *http.Request) (any, error) {
	snap, _ := a.snapshot()
	out := room(snap.Messages, 0)
	if team := queryID(r, "team"); team != 0 {
		if err := a.member(r, team); err != nil {
			return nil, err
		}
		out = append(out, room(snap.Messages, team)...)
	}
	return out, nil
}

func (a *App) postMessage(r *http.Request) (any, error) {
	in, err := decode[struct {
		Team     int    `json:"team_id"`
		TeamOnly bool   `json:"team_only"`
		Author   string `json:"author"`
		Text     string `json:"text"`
	}](r)
	if err != nil {
		return nil, err
	}
	if in.Team <= 0 { // 0 would be an organizer
		return nil, userErrorf("Nejdřív si vyber tým.")
	}
	if err := a.member(r, in.Team); err != nil {
		return nil, err
	}
	m := Message{Team: in.Team, Author: in.Author, Text: in.Text}
	if in.TeamOnly {
		m.Room = in.Team
	}
	return struct{}{}, a.post(r.Context(), m)
}

func (a *App) adminMessages(*http.Request) (any, error) {
	snap, _ := a.snapshot()
	out := room(snap.Messages, 0)
	for _, t := range snap.Game.Teams {
		out = append(out, room(snap.Messages, t.ID)...)
	}
	return out, nil
}

func (a *App) adminPostMessage(r *http.Request) (any, error) {
	in, err := decode[struct {
		Room int    `json:"room"`
		Text string `json:"text"`
	}](r)
	if err != nil {
		return nil, err
	}
	return struct{}{}, a.post(r.Context(), Message{Room: in.Room, Author: "Organizátoři", Text: in.Text})
}
