package card

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PGXRepository keeps cards in Postgres.
type PGXRepository struct{ pool *pgxpool.Pool }

// NewPGXRepository wraps a pool whose schema db.Migrate applied.
func NewPGXRepository(pool *pgxpool.Pool) *PGXRepository { return &PGXRepository{pool: pool} }

const selectCards = `
SELECT c.id, c.owner, c.created_at,
       COALESCE((SELECT jsonb_agg(jsonb_build_object('sense', m.sense, 'value', m.value) ORDER BY m.sense, m.value)
                 FROM marks m WHERE m.card = c.id AND m.until IS NULL), '[]'),
       v.number, v.at, COALESCE(v.name, ''), v.lines, v.feeling, v.made_of
FROM cards c
LEFT JOIN LATERAL (SELECT * FROM versions WHERE card = c.id ORDER BY number DESC LIMIT 1) v ON true
WHERE c.owner = $1 `

func scanCard(row pgx.CollectableRow) (Card, error) {
	var (
		c      Card
		v      Version
		number *int // null before the first version, as all of it is
		at     *time.Time
	)
	if err := row.Scan(&c.ID, &c.Owner, &c.CreatedAt, &c.Marks,
		&number, &at, &v.Name, &v.Lines, &v.Feeling, &v.MadeOf); err != nil {
		return Card{}, err
	}
	c.CreatedAt = c.CreatedAt.UTC()
	if number != nil {
		v.Number, v.At = *number, at.UTC()
		c.Now = &v
	}
	return c, nil
}

func (r *PGXRepository) cards(ctx context.Context, sql string, args ...any) ([]Card, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanCard)
}

// marking runs f in a transaction that is its owner's only one of this kind:
// what makes, moves and drops marks goes one at a time, so that no two wait
// for each other's rows. at is when its turn came: the transaction's own time is
// from before it waited, and a mark would end before it began.
func (r *PGXRepository) marking(ctx context.Context, owner uuid.UUID, f func(tx pgx.Tx, at time.Time) error) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, owner.String()); err != nil {
			return err
		}
		var at time.Time
		if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&at); err != nil {
			return err
		}
		return f(tx, at)
	})
}

// split is marks as two columns, for unnest.
func split(marks []Mark) (senses, values []string) {
	for _, m := range marks {
		senses, values = append(senses, m.Sense), append(values, m.Value)
	}
	return senses, values
}

// Create begins a card; a mark that leads to another one is refused.
func (r *PGXRepository) Create(ctx context.Context, owner uuid.UUID, n NewCard) (Card, error) {
	id := uuid.New()
	err := r.marking(ctx, owner, func(tx pgx.Tx, at time.Time) error {
		if _, err := tx.Exec(ctx, `INSERT INTO cards (id, owner) VALUES ($1, $2)`, id, owner); err != nil {
			return err
		}
		senses, values := split(n.Marks)
		_, err := tx.Exec(ctx, `
INSERT INTO marks (owner, sense, value, card, since)
SELECT $1, s, v, $2, $5 FROM unnest($3::text[], $4::text[]) AS t(s, v)`, owner, id, senses, values, at)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return ErrTaken
		}
		return err
	})
	if err != nil {
		return Card{}, err
	}
	return r.Get(ctx, owner, id)
}

// List is the cards marks lead to, or all; the last thought over first.
func (r *PGXRepository) List(ctx context.Context, owner uuid.UUID, by []Mark, limit int) ([]Card, error) {
	const order = ` ORDER BY COALESCE(v.at, c.created_at) DESC, c.id LIMIT `
	if len(by) == 0 {
		return r.cards(ctx, selectCards+order+`$2`, owner, limit)
	}
	senses, values := split(by)
	return r.cards(ctx, selectCards+`AND c.id IN (
SELECT m.card FROM marks m JOIN unnest($2::text[], $3::text[]) AS t(s, v) ON m.sense = t.s AND m.value = t.v
WHERE m.owner = $1 AND m.until IS NULL)`+order+`$4`, owner, senses, values, limit)
}

// Get is one card.
func (r *PGXRepository) Get(ctx context.Context, owner, id uuid.UUID) (Card, error) {
	cs, err := r.cards(ctx, selectCards+`AND c.id = $2`, owner, id)
	if err != nil {
		return Card{}, err
	}
	if len(cs) == 0 {
		return Card{}, ErrNotFound
	}
	return cs[0], nil
}

// Delete forgets a card, its marks and versions.
func (r *PGXRepository) Delete(ctx context.Context, owner, id uuid.UUID) error {
	return r.marking(ctx, owner, func(tx pgx.Tx, _ time.Time) error {
		tag, err := tx.Exec(ctx, `DELETE FROM cards WHERE owner = $1 AND id = $2`, owner, id)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return err
	})
}

// hold locks an owner's card until the transaction ends.
func hold(ctx context.Context, tx pgx.Tx, owner, id uuid.UUID) error {
	var got uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM cards WHERE owner = $1 AND id = $2 FOR UPDATE`, owner, id).Scan(&got)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// Lead has marks lead to a card, taken from whichever one they led to.
func (r *PGXRepository) Lead(ctx context.Context, owner, id uuid.UUID, marks []Mark) error {
	return r.marking(ctx, owner, func(tx pgx.Tx, at time.Time) error {
		if err := hold(ctx, tx, owner, id); err != nil {
			return err
		}
		senses, values := split(marks)
		if _, err := tx.Exec(ctx, `
UPDATE marks m SET until = $5 FROM unnest($3::text[], $4::text[]) AS t(s, v)
WHERE m.owner = $1 AND m.sense = t.s AND m.value = t.v AND m.until IS NULL AND m.card <> $2`, owner, id, senses, values, at); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
INSERT INTO marks (owner, sense, value, card, since)
SELECT $1, s, v, $2, $5 FROM unnest($3::text[], $4::text[]) AS t(s, v)
ON CONFLICT (owner, sense, value) WHERE until IS NULL DO NOTHING`, owner, id, senses, values, at)
		return err
	})
}

// Unmark has marks lead to a card no more.
func (r *PGXRepository) Unmark(ctx context.Context, owner, id uuid.UUID, marks []Mark) error {
	return r.marking(ctx, owner, func(tx pgx.Tx, at time.Time) error {
		if err := hold(ctx, tx, owner, id); err != nil {
			return err
		}
		senses, values := split(marks)
		_, err := tx.Exec(ctx, `
UPDATE marks m SET until = $5 FROM unnest($3::text[], $4::text[]) AS t(s, v)
WHERE m.owner = $1 AND m.sense = t.s AND m.value = t.v AND m.until IS NULL AND m.card = $2`, owner, id, senses, values, at)
		return err
	})
}

// Marks is every mark a card has or had.
func (r *PGXRepository) Marks(ctx context.Context, owner, id uuid.UUID) ([]MarkSpan, error) {
	if _, err := r.Get(ctx, owner, id); err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT sense, value, since, until FROM marks WHERE card = $1 ORDER BY since, sense, value`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (MarkSpan, error) {
		var m MarkSpan
		err := row.Scan(&m.Sense, &m.Value, &m.Since, &m.Until)
		m.Since = m.Since.UTC()
		if m.Until != nil {
			*m.Until = m.Until.UTC()
		}
		return m, err
	})
}

// Add writes the version after v.After, or says somebody already did.
func (r *PGXRepository) Add(ctx context.Context, owner, id uuid.UUID, n NewVersion) (Version, error) {
	v := Version{Number: n.After + 1, Name: n.Name, Lines: n.Lines, Feeling: n.Feeling, MadeOf: n.MadeOf}
	if v.Lines == nil {
		v.Lines = []Line{}
	}
	if v.MadeOf == nil {
		v.MadeOf = []Source{}
	}
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := hold(ctx, tx, owner, id); err != nil {
			return err
		}
		var last int
		if err := tx.QueryRow(ctx, `SELECT COALESCE(max(number), 0) FROM versions WHERE card = $1`, id).Scan(&last); err != nil {
			return err
		}
		if n.After < last {
			return ErrStale
		}
		if n.After > last {
			return invalid("the card has %d versions, this is after %d", last, n.After)
		}
		return tx.QueryRow(ctx, `
INSERT INTO versions (card, number, name, lines, feeling, made_of) VALUES ($1, $2, $3, $4, $5, $6) RETURNING at`,
			id, v.Number, v.Name, v.Lines, v.Feeling, v.MadeOf).Scan(&v.At)
	})
	v.At = v.At.UTC()
	return v, err
}

// Versions is a card's, oldest first.
func (r *PGXRepository) Versions(ctx context.Context, owner, id uuid.UUID) ([]Version, error) {
	if _, err := r.Get(ctx, owner, id); err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT number, at, name, lines, feeling, made_of FROM versions WHERE card = $1 ORDER BY number`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Version, error) {
		var v Version
		err := row.Scan(&v.Number, &v.At, &v.Name, &v.Lines, &v.Feeling, &v.MadeOf)
		v.At = v.At.UTC()
		return v, err
	})
}
