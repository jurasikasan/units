# memory — contract

Status: v0.1.0 — cards: what a subject knows by experience.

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
| `marks` | what it is known by now |
| `created_at` | RFC 3339, UTC |
| `now` | its last version; absent while nothing was written |

People, things and places are all cards. There is no field for which it is: that
is said in its lines, when the owner knows.

### mark

`{sense, value}`: what one sense tells the card's object by. `sense` is a word
(`sight`, `hearing`, `smell`…, `[a-z][a-z0-9_-]{0,31}`), `value` opaque, 1 to 512
bytes, not blank: an id the sense gives, a voice's print, a face's. Compared
exactly, to the last sign (`urn:body:tikhon:`, as space and hearing give it, is
not `urn:body:tikhon`): telling one face from a like one is the sense's. The same
value by sight and by hearing is two marks: who looks for somebody by either asks
by both.

- One mark leads its owner to one card at a time. A card begins with at least one; it may
  come to have none, when they are moved or taken off.
- A mark can be moved to another card: the voice turned out to be Pasha's. Since
  when a card had it and until when is kept (`GET …/marks`), so that a wrong move
  can be seen and undone.
- An owner's card of itself has, by custom, the mark `{"sense": "self", "value": "<owner>"}`.

### version

| Field | Meaning |
|---|---|
| `number` | 1, 2, 3… within the card |
| `at` | when it was written |
| `name` | up to 200 characters: what the owner calls it, `""` while it has no name for it |
| `lines` | what is known, up to 16 |
| `feeling` | optional, -1 to 1: how pleasant its object is; absent is not felt, `0` is neither |
| `made_of` | up to 64 `{journal, from, to}`: the stretches of a journal it came from, `journal` opaque, 1 to 512 bytes, `from` 1 or more, both ends in |

A version is the whole of what is known, not a change to it: **what is left out is
no longer known**, so who changes only the feeling sends the name and the lines
again. It has a name, lines or a feeling: one without words is a whole memory
too, a cat's.

### line

| Field | Values |
|---|---|
| `says` | `what` who or what it is · `lived` what I have been through with it · `toward_me` how it seems to take me, for what can · `expect` what I expect of it, or mean to do |
| `text` | 1 to 500 characters |
| `by` | `seen` perceived or done by the owner · `told` said by somebody · `guessed` concluded |
| `teller` | optional, with `told` only: who said so, opaque, up to 512 bytes |
| `rests_on` | optional, up to 64 stretches of a journal, as in `made_of`: where the line comes from |

`by` is required: what was told, once written as seen, is not told apart again.
A weak model asked for `by` says `seen` of what it was only told; asked which
entries a line rests on, it names them, and `by` and `teller` follow from those.

## 2. Routes

- `POST /owners/{owner}/cards` `{marks}`, 1 to 32: 201 with the card; 409 when a
  mark leads to another card of this owner, and then nothing is made.
- `GET /owners/{owner}/cards`: each with `now`, the last thought over first. No
  paging: of more than 1000 the rest are left out, and nothing says so.
  `?mark=sense:value`, repeated up to 32 times: only those the marks lead to,
  each once; a mark that leads nowhere brings nothing and is no error.
  Any other parameter, or a query that cannot be read, is 400: never all cards.
  This is recall: what is near is asked by its marks.
- `GET /owners/{owner}/cards/{id}`: one.
- `DELETE /owners/{owner}/cards/{id}`: 204, forgotten with every version, for good.
- `POST /owners/{owner}/cards/{id}/marks` `{marks}`: these lead here from now on,
  whichever card of this owner they led to; 1 to 32, 200 with the card.
- `DELETE /owners/{owner}/cards/{id}/marks?mark=sense:value`, repeated up to 32
  times: these lead here no more; 200 with the card, one that did not is no error.
- `GET /owners/{owner}/cards/{id}/marks`: every mark it has or had, `{sense,
  value, since, until?}`.
- `POST /owners/{owner}/cards/{id}/versions` `{after, name?, lines?, feeling?, made_of?}`:
  201 with the version. `after` is the version it was made from, `0` for the
  first: 409 when the card has a newer one, 400 when it has no such one.
- `GET /owners/{owner}/cards/{id}/versions`: all, oldest first.
- `GET /health`, `GET /ready` (503 while Postgres does not answer).

400 for a body with a field that is not here or more than one JSON value, an id
that is no uuid or the empty one, words with a NUL or not UTF-8, anything against
section 1. 404 for a card that is not this owner's, whoever else's it is.
The full shapes are the swagger spec in `docs/`.

## 3. Boundaries

- Its database is its own; the schema is migrated on boot. The store is behind
  one interface (`card.Repository`), the contract says nothing of it.
- No authorisation: whoever reaches it may read and write any memory. The
  network in front of it decides who does.
- What it answers is not logged.
- It publishes and consumes no events, asks no model, and does not check that a
  journal, a teller or an owner exists.
- Not here yet: how strong a memory is and its fading, likeness of situations,
  links from card to card. A card is already an edge, from owner to object.
