package space

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store keeps the locations with their sources, and who is where.
type Store interface {
	Locations(ctx context.Context) ([]Location, error)
	Location(ctx context.Context, name string) (Location, error)
	// PutLocation writes it whole, its sources and exits replaced; created says it was
	// not there. fresh only makes it: ErrExists when it is there.
	PutLocation(ctx context.Context, l Location, fresh bool) (created bool, err error)
	// DeleteLocation takes it away with its sources: ErrNotFound, or an
	// InUse when an occupant is in it or a thing lies in it. Nobody comes
	// into it between the look and its going.
	DeleteLocation(ctx context.Context, name string) error

	Occupants(ctx context.Context) ([]Occupant, error)
	Occupant(ctx context.Context, name string) (Occupant, error)
	// PutOccupant puts the body in its location: prev is where it was (nil:
	// it was nowhere). Entered is kept while the location is the same. A
	// location or a URL left out is the one it has, or, absent, had.
	// ErrUnknownLocation when the location is not there, or none is known;
	// ErrInvalid when no URL is.
	PutOccupant(ctx context.Context, o Occupant) (now Occupant, prev *Occupant, err error)
	// DeleteOccupant takes it out of the world, where it was remembered: what
	// it was, or ErrNotFound.
	DeleteOccupant(ctx context.Context, name string) (Occupant, error)
	// Absents are those who left the world and are not back, by name.
	Absents(ctx context.Context) ([]Absent, error)
	Absent(ctx context.Context, name string) (Absent, error)
	// Forget is one of them not to come back where it was, or ErrNotFound.
	Forget(ctx context.Context, name string) error

	// Things by id, narrowed by f.
	Things(ctx context.Context, f ThingFilter) ([]Thing, error)
	Thing(ctx context.Context, id string) (Thing, error)
	// PutThing writes it whole: prev is what it was (nil: it was not).
	// Headers nil keeps those kept; Since is kept while it lies or is held
	// where it was. ErrUnknownLocation when it lies in a
	// location that is not there.
	PutThing(ctx context.Context, t Thing) (now Thing, prev *Thing, err error)
	// DeleteThing takes it out of the world: what it was, or ErrNotFound.
	DeleteThing(ctx context.Context, id string) (Thing, error)
}

const schema = `
CREATE TABLE IF NOT EXISTS locations (
    name       text PRIMARY KEY,
    title      text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS sources (
    location    text NOT NULL REFERENCES locations (name) ON DELETE CASCADE,
    name        text NOT NULL,
    ord         int  NOT NULL,
    sense       text NOT NULL,
    description text NOT NULL DEFAULT '',
    content     jsonb NOT NULL,
    PRIMARY KEY (location, name)
);
CREATE TABLE IF NOT EXISTS occupants (
    body       text PRIMARY KEY,
    location   text NOT NULL REFERENCES locations (name),
    url        text NOT NULL,
    entered_at timestamptz NOT NULL DEFAULT now()
);
-- UNIT-149: things, lying in a location or held by an occupant (who may
-- have left the world, and still holds them: no reference to occupants).
CREATE TABLE IF NOT EXISTS things (
    id          text PRIMARY KEY,
    appearance  jsonb NOT NULL,
    state       text NOT NULL,
    location    text REFERENCES locations (name),
    held_by     text,
    server      jsonb,
    headers     jsonb NOT NULL DEFAULT '{}',
    made_at     timestamptz NOT NULL DEFAULT now(),
    CHECK ((location IS NULL) <> (held_by IS NULL))
);
-- UNIT-155: a thing's description became its appearance, content parts;
-- a table made before keeps its words as one text part.
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM information_schema.columns
             WHERE table_schema = current_schema() AND table_name = 'things' AND column_name = 'description') THEN
    ALTER TABLE things ADD COLUMN IF NOT EXISTS appearance jsonb;
    UPDATE things SET appearance = jsonb_build_array(jsonb_build_object('type', 'text', 'text', description))
      WHERE appearance IS NULL;
    ALTER TABLE things ALTER COLUMN appearance SET NOT NULL;
    ALTER TABLE things DROP COLUMN description;
  END IF;
END $$;
-- UNIT-261: the time zone a location lives by, an IANA name; '' when not said.
ALTER TABLE locations ADD COLUMN IF NOT EXISTS timezone text NOT NULL DEFAULT '';
-- UNIT-263: since when a thing lies where it lies.
ALTER TABLE things ADD COLUMN IF NOT EXISTS lies_since timestamptz NOT NULL DEFAULT now();
-- UNIT-284: a location's exits, as they are told. Where one leads is no
-- reference: it may be a location not made yet, or taken away since.
ALTER TABLE locations ADD COLUMN IF NOT EXISTS exits jsonb NOT NULL DEFAULT '[]';
-- UNIT-329: where one who left the world was. No reference to the location: it
-- may be taken away meanwhile.
CREATE TABLE IF NOT EXISTS absent (
    body     text PRIMARY KEY,
    location text NOT NULL,
    url      text NOT NULL,
    left_at  timestamptz NOT NULL DEFAULT now()
);
-- Who gave a held thing to its holder; '' when nobody did.
ALTER TABLE things ADD COLUMN IF NOT EXISTS given_by text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS things_location ON things (location);
CREATE INDEX IF NOT EXISTS things_held_by ON things (held_by);
`

// PGStore is the Store on space's own Postgres.
type PGStore struct{ pool *pgxpool.Pool }

// NewPGStore migrates the schema (idempotent) and answers the store.
func NewPGStore(ctx context.Context, pool *pgxpool.Pool) (*PGStore, error) {
	if _, err := pool.Exec(ctx, schema); err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	return &PGStore{pool: pool}, nil
}

func (p *PGStore) Locations(ctx context.Context) ([]Location, error) {
	rows, err := p.pool.Query(ctx, `SELECT name, title, timezone, exits FROM locations ORDER BY name`)
	if err != nil {
		return nil, err
	}
	ls, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Location, error) {
		var l Location
		return l, r.Scan(&l.Name, &l.Title, &l.Timezone, &l.Exits)
	})
	if err != nil {
		return nil, err
	}
	srcs, err := p.sources(ctx, "")
	if err != nil {
		return nil, err
	}
	for i := range ls {
		ls[i].Sources = srcs[ls[i].Name]
		if ls[i].Sources == nil {
			ls[i].Sources = []Source{}
		}
	}
	return ls, nil
}

func (p *PGStore) Location(ctx context.Context, name string) (Location, error) {
	l := Location{Name: name}
	err := p.pool.QueryRow(ctx, `SELECT title, timezone, exits FROM locations WHERE name = $1`, name).Scan(&l.Title, &l.Timezone, &l.Exits)
	if errors.Is(err, pgx.ErrNoRows) {
		return Location{}, ErrNotFound
	}
	if err != nil {
		return Location{}, err
	}
	srcs, err := p.sources(ctx, name)
	if err != nil {
		return Location{}, err
	}
	l.Sources = srcs[name]
	if l.Sources == nil {
		l.Sources = []Source{}
	}
	return l, nil
}

// sources by location: one location's, or every one's ("").
func (p *PGStore) sources(ctx context.Context, location string) (map[string][]Source, error) {
	rows, err := p.pool.Query(ctx, `SELECT location, name, sense, description, content FROM sources
		WHERE $1 = '' OR location = $1 ORDER BY location, ord`, location)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]Source{}
	for rows.Next() {
		var l string
		var s Source
		if err := rows.Scan(&l, &s.Name, &s.Sense, &s.Description, &s.Content); err != nil {
			return nil, err
		}
		out[l] = append(out[l], s)
	}
	return out, rows.Err()
}

func (p *PGStore) PutLocation(ctx context.Context, l Location, fresh bool) (bool, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // a committed tx rolls back to nothing
	exits := []byte("[]")
	if len(l.Exits) > 0 {
		if exits, err = json.Marshal(l.Exits); err != nil {
			return false, err
		}
	}
	var created bool
	q := `INSERT INTO locations (name, title, timezone, exits) VALUES ($1, $2, $3, $4)
		ON CONFLICT (name) DO UPDATE SET title = $2, timezone = $3, exits = $4
		RETURNING (xmax = 0)`
	if fresh {
		q = `INSERT INTO locations (name, title, timezone, exits) VALUES ($1, $2, $3, $4)
		ON CONFLICT (name) DO NOTHING
		RETURNING true`
	}
	err = tx.QueryRow(ctx, q, l.Name, l.Title, l.Timezone, exits).Scan(&created)
	if fresh && errors.Is(err, pgx.ErrNoRows) {
		return false, ErrExists
	}
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sources WHERE location = $1`, l.Name); err != nil {
		return false, err
	}
	for i, s := range l.Sources {
		if _, err := tx.Exec(ctx, `INSERT INTO sources (location, name, ord, sense, description, content)
			VALUES ($1, $2, $3, $4, $5, $6)`, l.Name, s.Name, i, s.Sense, s.Description, []byte(s.Content)); err != nil {
			return false, err
		}
	}
	return created, tx.Commit(ctx)
}

func (p *PGStore) DeleteLocation(ctx context.Context, name string) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // a committed tx rolls back to nothing
	// The row locked, a PUT that puts somebody or something in it waits (its
	// foreign key wants the row) and then finds no such location.
	var title string
	err = tx.QueryRow(ctx, `SELECT title FROM locations WHERE name = $1 FOR UPDATE`, name).Scan(&title)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	var in InUse
	if err := tx.QueryRow(ctx, `SELECT
		ARRAY(SELECT body FROM occupants WHERE location = $1 ORDER BY body),
		ARRAY(SELECT id FROM things WHERE location = $1 ORDER BY id)`, name).Scan(&in.Occupants, &in.Things); err != nil {
		return err
	}
	if len(in.Occupants)+len(in.Things) > 0 {
		return in
	}
	if _, err := tx.Exec(ctx, `DELETE FROM locations WHERE name = $1`, name); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

const occupantCols = `body, location, url, entered_at`

func scanOccupant(r pgx.Row) (Occupant, error) {
	var o Occupant
	err := r.Scan(&o.Name, &o.Location, &o.Body, &o.Entered)
	if errors.Is(err, pgx.ErrNoRows) {
		return Occupant{}, ErrNotFound
	}
	o.Entered = o.Entered.UTC()
	return o, err
}

func (p *PGStore) Occupants(ctx context.Context) ([]Occupant, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+occupantCols+` FROM occupants ORDER BY body`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Occupant, error) { return scanOccupant(r) })
}

func (p *PGStore) Occupant(ctx context.Context, name string) (Occupant, error) {
	return scanOccupant(p.pool.QueryRow(ctx, `SELECT `+occupantCols+` FROM occupants WHERE body = $1`, name))
}

func (p *PGStore) PutOccupant(ctx context.Context, o Occupant) (Occupant, *Occupant, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return Occupant{}, nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // a committed tx rolls back to nothing
	var prev *Occupant
	was, err := scanOccupant(tx.QueryRow(ctx, `SELECT `+occupantCols+` FROM occupants WHERE body = $1 FOR UPDATE`, o.Name))
	switch {
	case err == nil:
		prev = &was
	case !errors.Is(err, ErrNotFound):
		return Occupant{}, nil, err
	}
	var left Absent
	if prev != nil {
		left = Absent{Location: prev.Location, Body: prev.Body}
	} else if left, err = scanAbsent(tx.QueryRow(ctx, `DELETE FROM absent WHERE body = $1 RETURNING `+absentCols, o.Name)); err != nil && !errors.Is(err, ErrNotFound) {
		return Occupant{}, nil, err
	}
	o, err = o.filled(left)
	if err != nil {
		return Occupant{}, nil, err
	}
	now, err := scanOccupant(tx.QueryRow(ctx, `INSERT INTO occupants (body, location, url) VALUES ($1, $2, $3)
		ON CONFLICT (body) DO UPDATE SET location = EXCLUDED.location, url = EXCLUDED.url,
		  entered_at = CASE WHEN occupants.location = EXCLUDED.location THEN occupants.entered_at ELSE now() END
		RETURNING `+occupantCols, o.Name, o.Location, o.Body))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" { // foreign_key_violation
		return Occupant{}, nil, fmt.Errorf("%w: %s", ErrUnknownLocation, o.Location)
	}
	if err != nil {
		return Occupant{}, nil, err
	}
	return now, prev, tx.Commit(ctx)
}

func (p *PGStore) DeleteOccupant(ctx context.Context, name string) (Occupant, error) {
	return scanOccupant(p.pool.QueryRow(ctx, `WITH gone AS (DELETE FROM occupants WHERE body = $1 RETURNING `+occupantCols+`),
		kept AS (INSERT INTO absent (body, location, url) SELECT body, location, url FROM gone
		  ON CONFLICT (body) DO UPDATE SET location = EXCLUDED.location, url = EXCLUDED.url, left_at = now())
		SELECT `+occupantCols+` FROM gone`, name))
}

// filled is o with what it leaves out as it was.
func (o Occupant) filled(was Absent) (Occupant, error) {
	if o.Location == "" {
		o.Location = was.Location
	}
	if o.Body == "" {
		o.Body = was.Body
	}
	switch {
	case o.Location == "":
		return o, fmt.Errorf("%w: %s was never in the world, say where it comes in", ErrUnknownLocation, o.Name)
	case o.Body == "":
		return o, fmt.Errorf("%w: %s was never in the world, say where its body is", ErrInvalid, o.Name)
	}
	return o, nil
}

const absentCols = `body, location, url, left_at`

func scanAbsent(r pgx.Row) (Absent, error) {
	var a Absent
	err := r.Scan(&a.Name, &a.Location, &a.Body, &a.Left)
	if errors.Is(err, pgx.ErrNoRows) {
		return Absent{}, ErrNotFound
	}
	a.Left = a.Left.UTC()
	return a, err
}

func (p *PGStore) Absents(ctx context.Context) ([]Absent, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+absentCols+` FROM absent ORDER BY body`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Absent, error) { return scanAbsent(r) })
}

func (p *PGStore) Absent(ctx context.Context, name string) (Absent, error) {
	return scanAbsent(p.pool.QueryRow(ctx, `SELECT `+absentCols+` FROM absent WHERE body = $1`, name))
}

func (p *PGStore) Forget(ctx context.Context, name string) error {
	tag, err := p.pool.Exec(ctx, `DELETE FROM absent WHERE body = $1`, name)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

const thingCols = `id, appearance, state, coalesce(location, ''), coalesce(held_by, ''), server, headers, made_at, lies_since, given_by`

func scanThing(r pgx.Row) (Thing, error) {
	var t Thing
	var server, appearance []byte
	err := r.Scan(&t.ID, &appearance, &t.State, &t.Location, &t.HeldBy, &server, &t.Headers, &t.Made, &t.Since, &t.GivenBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return Thing{}, ErrNotFound
	}
	if err != nil {
		return Thing{}, err
	}
	if server != nil {
		if err := json.Unmarshal(server, &t.Server); err != nil {
			return Thing{}, fmt.Errorf("thing %s: server: %w", t.ID, err)
		}
	}
	t.Appearance = appearance
	t.Made, t.Since = t.Made.UTC(), t.Since.UTC()
	return t, nil
}

func (p *PGStore) Things(ctx context.Context, f ThingFilter) ([]Thing, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+thingCols+` FROM things
		WHERE ($1 = '' OR location = $1) AND ($2 = '' OR held_by = $2) ORDER BY id`, f.Location, f.HeldBy)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Thing, error) { return scanThing(r) })
}

func (p *PGStore) Thing(ctx context.Context, id string) (Thing, error) {
	return scanThing(p.pool.QueryRow(ctx, `SELECT `+thingCols+` FROM things WHERE id = $1`, id))
}

func (p *PGStore) PutThing(ctx context.Context, t Thing) (Thing, *Thing, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return Thing{}, nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // a committed tx rolls back to nothing
	var prev *Thing
	was, err := scanThing(tx.QueryRow(ctx, `SELECT `+thingCols+` FROM things WHERE id = $1 FOR UPDATE`, t.ID))
	switch {
	case err == nil:
		prev = &was
	case !errors.Is(err, ErrNotFound):
		return Thing{}, nil, err
	}
	var server []byte
	if t.Server != nil {
		server, _ = json.Marshal(t.Server)
	}
	var headers []byte // NULL: those kept
	if t.Headers != nil {
		headers, _ = json.Marshal(t.Headers)
	}
	now, err := scanThing(tx.QueryRow(ctx, `INSERT INTO things (id, appearance, state, location, held_by, server, headers, given_by)
		VALUES ($1, $2, $3, nullif($4, ''), nullif($5, ''), $6, coalesce($7::jsonb, '{}'), $8)
		ON CONFLICT (id) DO UPDATE SET appearance = EXCLUDED.appearance, state = EXCLUDED.state,
		  location = EXCLUDED.location, held_by = EXCLUDED.held_by, server = EXCLUDED.server,
		  headers = coalesce($7::jsonb, things.headers), given_by = EXCLUDED.given_by,
		  lies_since = CASE WHEN things.location IS NOT DISTINCT FROM EXCLUDED.location
		    AND things.held_by IS NOT DISTINCT FROM EXCLUDED.held_by THEN things.lies_since ELSE now() END
		RETURNING `+thingCols, t.ID, []byte(t.Appearance), t.State, t.Location, t.HeldBy, server, headers, t.GivenBy))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" { // foreign_key_violation
		return Thing{}, nil, ErrUnknownLocation
	}
	if err != nil {
		return Thing{}, nil, err
	}
	return now, prev, tx.Commit(ctx)
}

func (p *PGStore) DeleteThing(ctx context.Context, id string) (Thing, error) {
	return scanThing(p.pool.QueryRow(ctx, `DELETE FROM things WHERE id = $1 RETURNING `+thingCols, id))
}

// Seed makes the locations that are not there yet; one already made is left
// as it is, whatever was changed in it since. made are those it made.
func Seed(ctx context.Context, st Store, ls []Location) (made []string, err error) {
	for _, l := range ls {
		l, err := l.Check()
		if err != nil {
			return made, fmt.Errorf("seed %s: %w", l.Name, err)
		}
		_, err = st.PutLocation(ctx, l, true)
		if errors.Is(err, ErrExists) {
			continue
		}
		if err != nil {
			return made, fmt.Errorf("seed %s: %w", l.Name, err)
		}
		made = append(made, l.Name)
	}
	return made, nil
}
