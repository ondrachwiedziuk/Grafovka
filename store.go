package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// team_id and base_id are 0 when there is none, so they are not foreign keys.
const schema = `
CREATE TABLE IF NOT EXISTS team (
	id      integer PRIMARY KEY,
	color   text    NOT NULL,
	name    text    NOT NULL,
	points  integer NOT NULL DEFAULT 0,
	base_id integer NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS node (
	id        integer PRIMARY KEY,
	name      text    NOT NULL,
	lat       double precision NOT NULL,
	lon       double precision NOT NULL,
	team_id   integer NOT NULL DEFAULT 0,
	is_base   boolean NOT NULL DEFAULT false,
	neighbors integer[] NOT NULL DEFAULT '{}'
);
CREATE TABLE IF NOT EXISTS event (
	id      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	ts      timestamptz NOT NULL,
	team_id integer NOT NULL,
	node_id integer NOT NULL
);
ALTER TABLE event ADD COLUMN IF NOT EXISTS scan_id  text NOT NULL DEFAULT '';
ALTER TABLE event ADD COLUMN IF NOT EXISTS player   text NOT NULL DEFAULT '';
ALTER TABLE event ADD COLUMN IF NOT EXISTS distance double precision;
ALTER TABLE event ADD COLUMN IF NOT EXISTS accuracy double precision;
ALTER TABLE event ADD COLUMN IF NOT EXISTS killer   integer NOT NULL DEFAULT 0;
CREATE TABLE IF NOT EXISTS message (
	id      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	ts      timestamptz NOT NULL,
	room    integer NOT NULL, -- 0 is for everybody, otherwise the team
	team_id integer NOT NULL, -- of the author, 0 is an organizer
	author  text    NOT NULL,
	body    text    NOT NULL
);
CREATE TABLE IF NOT EXISTS archive (
	id      integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	created timestamptz NOT NULL,
	name    text  NOT NULL,
	data    jsonb NOT NULL -- Snapshot
);`

// Store keeps the event log, messages and archived games, and a copy of the teams and nodes
// with their current state.
type Store struct{ db *pgxpool.Pool }

var errInUse = errors.New("another instance is using the database")

// openStore creates tables and makes sure that this is the only instance, as the state
// of the game is kept in memory.
func openStore(ctx context.Context, url string) (*Store, error) {
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	// The lock belongs to the connection, which is therefore never returned to the pool.
	conn, err := db.Acquire(ctx)
	if err != nil {
		db.Close()
		return nil, err
	}
	lock := conn.Hijack()
	var locked bool
	if err = lock.QueryRow(ctx, `SELECT pg_try_advisory_lock(47047)`).Scan(&locked); err == nil && !locked {
		err = errInUse
	}
	if err == nil {
		_, err = db.Exec(ctx, schema)
	}
	if err != nil {
		lock.Close(ctx)
		db.Close()
		return nil, err
	}
	context.AfterFunc(ctx, func() { lock.Close(context.Background()) })
	return &Store{db}, nil
}

func (s *Store) Events(ctx context.Context) ([]Event, error) {
	rows, err := s.db.Query(ctx, `SELECT id, ts, team_id, node_id, scan_id, player, distance, accuracy, killer FROM event ORDER BY ts, id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Event])
}

const insertEvent = `INSERT INTO event (ts, team_id, node_id, scan_id, player, distance, accuracy, killer)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`

func (s *Store) AddEvent(ctx context.Context, e Event) (id int64, err error) {
	err = s.db.QueryRow(ctx, insertEvent, e.At, e.Team, e.Node, e.Scan, e.Player, e.Distance, e.Accuracy, e.Killer).Scan(&id)
	return id, err
}

func (s *Store) SetLocation(ctx context.Context, event int64, distance, accuracy float64) error {
	_, err := s.db.Exec(ctx, `UPDATE event SET distance = $2, accuracy = $3 WHERE id = $1`, event, distance, accuracy)
	return err
}

func (s *Store) SetKiller(ctx context.Context, event int64, killer int) error {
	_, err := s.db.Exec(ctx, `UPDATE event SET killer = $2 WHERE id = $1`, event, killer)
	return err
}

// ReplaceEvents removes some events and adds others, whose new ids it returns.
func (s *Store) ReplaceEvents(ctx context.Context, remove []int64, add []Event) (ids []int64, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM event WHERE id = ANY($1)`, remove); err != nil {
			return err
		}
		for _, e := range add {
			var id int64
			if err := tx.QueryRow(ctx, insertEvent, e.At, e.Team, e.Node, e.Scan, e.Player, e.Distance, e.Accuracy, e.Killer).Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return nil
	})
	return ids, err
}

func (s *Store) Messages(ctx context.Context) ([]Message, error) {
	rows, err := s.db.Query(ctx, `SELECT id, ts, room, team_id, author, body FROM message ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Message])
}

func (s *Store) AddMessage(ctx context.Context, m Message) (id int64, err error) {
	err = s.db.QueryRow(ctx, `INSERT INTO message (ts, room, team_id, author, body) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		m.At, m.Room, m.Team, m.Author, m.Text).Scan(&id)
	return id, err
}

func (s *Store) DeleteMessage(ctx context.Context, id int64) error {
	_, err := s.db.Exec(ctx, `DELETE FROM message WHERE id = $1`, id)
	return err
}

// Archive saves the game under the name, and clears the event log and messages.
func (s *Store) Archive(ctx context.Context, name string, snap Snapshot) error {
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO archive (created, name, data) VALUES ($1, $2, $3)`, snap.Saved, name, data); err != nil {
			return err
		}
		return clearGame(ctx, tx)
	})
}

// Clear deletes the event log and messages.
func (s *Store) Clear(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { return clearGame(ctx, tx) })
}

func clearGame(ctx context.Context, tx pgx.Tx) error {
	// Message ids go on, as phones remember which ones were read.
	_, err := tx.Exec(ctx, `DELETE FROM event; DELETE FROM message`)
	return err
}

type ArchivedGame struct {
	ID      int       `json:"id"`
	Created time.Time `json:"created"`
	Name    string    `json:"name"`
}

func (s *Store) Archives(ctx context.Context) ([]ArchivedGame, error) {
	rows, err := s.db.Query(ctx, `SELECT id, created, name FROM archive ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ArchivedGame])
}

func (s *Store) Archived(ctx context.Context, id int) (snap Snapshot, err error) {
	var data []byte
	err = s.db.QueryRow(ctx, `SELECT data FROM archive WHERE id = $1`, id).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		return snap, errNotFound
	}
	if err == nil {
		err = json.Unmarshal(data, &snap)
	}
	return snap, err
}

func (s *Store) DeleteArchive(ctx context.Context, id int) error {
	_, err := s.db.Exec(ctx, `DELETE FROM archive WHERE id = $1`, id)
	return err
}

// SaveGame copies the settings of the game to the database. The save function runs before
// the transaction is committed, and nothing changes if it fails.
func (s *Store) SaveGame(ctx context.Context, g *Game, save func() error) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := saveGame(ctx, tx, g); err != nil {
			return err
		}
		return save()
	})
}

func saveGame(ctx context.Context, tx pgx.Tx, g *Game) error {
	bases := g.bases()
	b := &pgx.Batch{}
	teams, nodes := []int{}, []int{}
	for _, t := range g.Teams {
		teams = append(teams, t.ID)
		b.Queue(`INSERT INTO team (id, color, name, base_id) VALUES ($1, $2, $3, $4)
			ON CONFLICT (id) DO UPDATE SET color = $2, name = $3, base_id = $4`, t.ID, t.Color, t.Name, t.BaseID)
	}
	for _, n := range g.Nodes {
		nodes = append(nodes, n.ID)
		b.Queue(`INSERT INTO node (id, name, lat, lon, is_base, neighbors) VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (id) DO UPDATE SET name = $2, lat = $3, lon = $4, is_base = $5, neighbors = $6`,
			n.ID, n.Name, n.Lat, n.Lon, bases[n.ID] != 0, n.Neighbors)
	}
	b.Queue(`DELETE FROM team WHERE id <> ALL($1)`, teams)
	b.Queue(`DELETE FROM node WHERE id <> ALL($1)`, nodes)
	return tx.SendBatch(ctx, b).Close()
}

// Restore replaces the game, the event log and messages. Archived games stay.
func (s *Store) Restore(ctx context.Context, snap Snapshot, save func() error) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := saveGame(ctx, tx, snap.Game); err != nil {
			return err
		}
		b := &pgx.Batch{}
		b.Queue(`DELETE FROM event`)
		b.Queue(`DELETE FROM message`)
		for _, e := range snap.Events {
			b.Queue(`INSERT INTO event (id, ts, team_id, node_id, scan_id, player, distance, accuracy, killer) OVERRIDING SYSTEM VALUE
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, e.ID, e.At, e.Team, e.Node, e.Scan, e.Player, e.Distance, e.Accuracy, e.Killer)
		}
		for _, m := range snap.Messages {
			b.Queue(`INSERT INTO message (id, ts, room, team_id, author, body) OVERRIDING SYSTEM VALUE
				VALUES ($1, $2, $3, $4, $5, $6)`, m.ID, m.At, m.Room, m.Team, m.Author, m.Text)
		}
		// New ids have to follow the restored ones, and never return to those already used.
		for _, table := range []string{"event", "message"} {
			b.Queue(`SELECT setval(pg_get_serial_sequence('` + table + `', 'id'),
				GREATEST((SELECT COALESCE(max(id), 0) FROM ` + table + `) + 1, nextval(pg_get_serial_sequence('` + table + `', 'id'))), false)`)
		}
		if err := tx.SendBatch(ctx, b).Close(); err != nil {
			return err
		}
		return save()
	})
}

// SaveState stores the computed points and owners.
func (s *Store) SaveState(ctx context.Context, st State) error {
	b := &pgx.Batch{}
	for id, points := range st.Points {
		b.Queue(`UPDATE team SET points = $2 WHERE id = $1 AND points <> $2`, id, points)
	}
	for id, n := range st.Nodes {
		b.Queue(`UPDATE node SET team_id = $2 WHERE id = $1 AND team_id <> $2`, id, n.Owner)
	}
	return s.db.SendBatch(ctx, b).Close()
}
