-- A card: something its owner knows. Whose it is never changes.
CREATE TABLE cards (
    id         UUID        PRIMARY KEY,
    owner      UUID        NOT NULL,
    name       TEXT        NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (owner, id)
);

-- What a sense tells the card's object by. One mark leads its owner to one
-- card; the owner is held to be the card's by the key.
CREATE TABLE marks (
    owner UUID NOT NULL,
    sense TEXT NOT NULL,
    value TEXT NOT NULL,
    card  UUID NOT NULL,
    PRIMARY KEY (owner, sense, value),
    FOREIGN KEY (owner, card) REFERENCES cards (owner, id) ON DELETE CASCADE
);
CREATE INDEX marks_card ON marks (card);

-- What is known, each time it was thought over; never rewritten.
CREATE TABLE versions (
    card    UUID             NOT NULL REFERENCES cards (id) ON DELETE CASCADE,
    number  INTEGER          NOT NULL CHECK (number > 0),
    at      TIMESTAMPTZ      NOT NULL DEFAULT now(),
    lines   JSONB            NOT NULL DEFAULT '[]',
    feeling DOUBLE PRECISION CHECK (feeling BETWEEN -1 AND 1),
    made_of JSONB            NOT NULL DEFAULT '[]',
    PRIMARY KEY (card, number)
);
