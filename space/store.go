package space

import (
	"context"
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
	// PutLocation writes it whole, its sources replaced; created says it was
	// not there. fresh only makes it: ErrExists when it is there.
	PutLocation(ctx context.Context, l Location, fresh bool) (created bool, err error)

	Occupants(ctx context.Context) ([]Occupant, error)
	Occupant(ctx context.Context, name string) (Occupant, error)
	// PutOccupant puts the body in its location: prev is where it was (nil:
	// it was nowhere). Entered is kept while the location is the same.
	// ErrUnknownLocation when the location is not there.
	PutOccupant(ctx context.Context, o Occupant) (now Occupant, prev *Occupant, err error)
	// DeleteOccupant takes it out of the world: what it was, or ErrNotFound.
	DeleteOccupant(ctx context.Context, name string) (Occupant, error)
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
	rows, err := p.pool.Query(ctx, `SELECT name, title FROM locations ORDER BY name`)
	if err != nil {
		return nil, err
	}
	ls, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Location, error) {
		var l Location
		return l, r.Scan(&l.Name, &l.Title)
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
	err := p.pool.QueryRow(ctx, `SELECT title FROM locations WHERE name = $1`, name).Scan(&l.Title)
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
	var created bool
	q := `INSERT INTO locations (name, title) VALUES ($1, $2)
		ON CONFLICT (name) DO UPDATE SET title = $2
		RETURNING (xmax = 0)`
	if fresh {
		q = `INSERT INTO locations (name, title) VALUES ($1, $2)
		ON CONFLICT (name) DO NOTHING
		RETURNING true`
	}
	err = tx.QueryRow(ctx, q, l.Name, l.Title).Scan(&created)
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
	now, err := scanOccupant(tx.QueryRow(ctx, `INSERT INTO occupants (body, location, url) VALUES ($1, $2, $3)
		ON CONFLICT (body) DO UPDATE SET location = EXCLUDED.location, url = EXCLUDED.url,
		  entered_at = CASE WHEN occupants.location = EXCLUDED.location THEN occupants.entered_at ELSE now() END
		RETURNING `+occupantCols, o.Name, o.Location, o.Body))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" { // foreign_key_violation
		return Occupant{}, nil, ErrUnknownLocation
	}
	if err != nil {
		return Occupant{}, nil, err
	}
	return now, prev, tx.Commit(ctx)
}

func (p *PGStore) DeleteOccupant(ctx context.Context, name string) (Occupant, error) {
	return scanOccupant(p.pool.QueryRow(ctx, `DELETE FROM occupants WHERE body = $1 RETURNING `+occupantCols, name))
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
