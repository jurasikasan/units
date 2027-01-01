# memory — contract

Status: v0.1.0 — cards: what a subject knows by experience (UNIT-302).

What one subject knows of somebody, something, somewhere or itself, as it
seemed to it. Each memory is its owner's alone: two who know the same person
have a card each, and the two may disagree. What really happened is not here
but in a journal (units/threads), which a card is made of and may be wrong about.

memory keeps and finds; it does not think. What is worth keeping, when a card is
thought over, how it is put to a mind, are its caller's.

## 1. What it keeps

### card

| Field | Meaning |
|---|---|
| `id` | uuid, minted on create |
| `owner` | uuid: the subject whose memory it is |
| `name` | optional, up to 200 characters: what the owner calls it |
| `marks` | what it is known by |
| `created_at` | RFC 3339, UTC |
| `now` | its last version; absent while nothing was written |

People, things and places are all cards. There is no field for which it is: that
is said in its lines, when the owner knows.

### mark

`{sense, value}`: what one sense tells the card's object by. `sense` is a word
(`sight`, `hearing`, `smell`…, `[a-z][a-z0-9_-]{0,31}`), `value` opaque, 1 to 512
bytes: an id the sense gives, a voice's print, a face's. Compared exactly:
telling one face from a like one is the sense's.

- One mark leads its owner to one card; a card has any number of marks, or none.
- A mark can be moved to another card: the voice turned out to be Pasha's.
- An owner's card of itself has, by custom, the mark `{"sense": "self", "value": "<owner>"}`.

### version

| Field | Meaning |
|---|---|
| `number` | 1, 2, 3… within the card |
| `at` | when it was written |
| `lines` | what is known, up to 16 |
| `feeling` | optional, -1 to 1: how pleasant its object is; absent is not felt, `0` is neither |
| `made_of` | up to 64 `{journal, from, to}`: the stretches of a journal it came from, `journal` opaque, both ends in |

A version is the whole of what is known, not a change to it. It has lines, a
feeling or both: one without words is a whole memory too, a cat's.

### line

| Field | Values |
|---|---|
| `says` | `what` who or what it is · `lived` what I have been through with it · `toward_me` how it seems to take me, for what can · `expect` what I expect of it, or mean to do |
| `text` | 1 to 500 characters |
| `by` | `seen` perceived or done by the owner · `told` said by somebody · `guessed` concluded |
| `teller` | optional, with `told` only: who said so, opaque |
| `rests_on` | optional, up to 64 stretches of a journal, as in `made_of`: where the line comes from |

`by` is required: what was told, once written as seen, is not told apart again.
A weak model asked for `by` says `seen` of what it was only told; asked which
entries a line rests on, it names them, and `by` and `teller` follow from those.

## 2. Routes

- `POST /owners/{owner}/cards` `{name?, marks}`: 201 with the card; 409 when a
  mark leads to another card of this owner, and then nothing is made.
- `GET /owners/{owner}/cards`: each with `now`, the last thought over first, 1000
  at most, no paging. `?mark=sense:value`, repeated up to 32 times: only those the marks
  lead to, each once; a mark that leads nowhere brings nothing and is no error.
  This is recall: what is near is asked by its marks.
- `GET /owners/{owner}/cards/{id}`: one.
- `DELETE /owners/{owner}/cards/{id}`: 204, forgotten with every version, for good.
- `POST /owners/{owner}/cards/{id}/marks` `{marks}`: these lead here from now on,
  whichever card of this owner they led to; 200 with the card.
- `POST /owners/{owner}/cards/{id}/versions` `{after, lines?, feeling?, made_of?}`:
  201 with the version. `after` is the version it was made from, `0` for the
  first: 409 when the card has a newer one, 400 when it has no such one.
- `GET /owners/{owner}/cards/{id}/versions`: all, oldest first.
- `GET /health`, `GET /ready` (503 while Postgres does not answer).

400 for a body with a field that is not here, an id that is no uuid, anything
against section 1. 404 for a card that is not this owner's, whoever else's it is.
The full shapes are the swagger spec in `docs/`.

## 3. Boundaries

- Its database is its own; the schema is migrated on boot. The store is behind
  one interface (`card.Repository`), the contract says nothing of it.
- No authorisation: whoever reaches it may read and write any memory. The
  network in front of it decides who does.
- It publishes and consumes no events, asks no model, and does not check that a
  journal, a teller or an owner exists.
- Not here yet: how strong a memory is and its fading, likeness of situations,
  links from card to card. A card is already an edge, from owner to object.
