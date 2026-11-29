# space — contract

Revision 1 (UNIT-125): space knows where bodies are and makes them perceive by it. Moved
here from an application that played space for its bodies, in neutral words: location,
source, occupant.

```
 PUT /locations/{name} ──▶ locations, sources ─┐                 ┌─▶ mouth/targets (who hears whom)
 PUT /occupants/{body} ──▶ occupants ──────────┼─▶ space ────────┼─▶ ear/in, eye/in (what is there, SenML)
 DELETE …                                      │     ▲           └─▶ space_events (space.entered / left)
                                  body_<name>_events: made, sense attached, look_around
```

Space owns placement: who is where is its own state, put by whoever runs the world (an
application) through its API, not read from one. It pairs mouths with ears and sends what
is in a location to the organs of the bodies there (body CONTRACT §2.7). It knows bodies
only by their URL and their stream; it knows nothing of heads, games or players.

## 1. Locations

A location is `{name, title, sources}`, kept on space's own Postgres (`DATABASE_URL`,
migrated on boot). `name`: 2 to 32 of `a-z`, `0-9`, `_`, `-`, starting with a letter.

A **source** is a thing in a location that a sense takes in, each on its own: a bard
singing, a fire in the hearth, a painting on the wall.

```json
{"name": "bard", "sense": "hearing", "description": "a bard by the fire",
 "content": [{"type": "text", "text": "Once there lived Ragnar the Red…"}]}
```

| Field | Meaning |
|---|---|
| `name` | for addressing, named as a location is, not `body`; unique in its location. SenML `bn` = `urn:space:<location>:<source>:` |
| `sense` | a row of the sense table (§3); another is refused |
| `description` | what a perceiver may call it ("the fire in the hearth"); stored and served, not delivered to bodies yet |
| `content` | OpenAI's content parts, in order; each a kind the sense takes (§3) |

`SEED_FILE`, a JSON array of locations, is read at start: a location not there is made
from it, one there is left as it is, whatever was changed in it since. A seed the contract
refuses stops the start.

| Call | |
|---|---|
| `GET /locations` | every location by name, with its sources and `occupants` (body names) |
| `GET /locations/{name}` | one, with who is there; `404` |
| `PUT /locations/{name}` | `{title, sources}`, written whole: `201` made, `200` written anew; with `If-None-Match: *` only made, `412` if it is there; `400` a name or a source against §1/§3, no title. At most 8 MiB |

A source written anew is taken in by whoever comes in, is made anew or looks around next,
not by who is there already. There is no taking a location away.

## 2. Occupants

An occupant is a body in a location. `{body}` is the body's name, as its host names it:
its stream is `body_<name>_events` (body CONTRACT §2.2).

| Call | |
|---|---|
| `PUT /occupants/{body}` | `{"location": "tavern", "body": "http://bodies:8080/bodies/a"}` — came in (`201`), or moved, or its body's URL changed (`200`). The same again is `200` and nothing happens. `400` a location that is not there, a name or URL against the rule |
| `DELETE /occupants/{body}` | left the world: `204`, `404` |
| `GET /occupants` | every one: `{name, location, body, entered_at}` |
| `GET /occupants/{body}` | one; `404` |

`body` is the body's URL on its host: `GET {body}` is the body (§2.4 there), `{body}/ear/in`
and `{body}/eye/in` its ready buses, `{body}/mouth/targets/{id}` its mouth's pairings.
`entered_at` is when it came into the location it is in; it stays while it is PUT there
again. The PUT answers once space has done what a coming in does (§4); what a body did not
take then is owed to it (§4.1).

### 2.1 `space_events`

The envelope of [`contracts/events.md`](../contracts/events.md), `ce_source` `/space`,
`ce_subject` the body's name, `data` `{"body": "a", "location": "tavern"}`:

| `ce_type` | When |
|---|---|
| `space.entered` | its PUT put it in a location it was not in: came in, or moved there |
| `space.left` | it moved out of a location (before its `space.entered`), or its DELETE |

A restart tells nothing: nobody moved.

## 3. The sense table

One table maps a sense to the organ that takes it, and each kind of content part to SenML
records (RFC 8428) on that organ's ready bus. A source of a sense not in it, or with a part
its sense does not take, is refused (`400`). Adding a sense is one row.

| `sense` | organ, ready bus | content part | SenML record |
|---|---|---|---|
| `hearing` | ear, `POST {body}/ear/in` | `{"type": "text", "text"}` | `{n: "speech", vs: text}` (hearing CONTRACT §4.2) |
| `sight` | eye, `POST {body}/eye/in` | `{"type": "text", "text"}` | `{n: "description", vs: text}` (sight CONTRACT §4.2) |
| `sight` | | `{"type": "image_url", "image_url": {"url": "data:image/jpeg;base64,…"}}` — a `data:` URL, JPEG or PNG | `{n: "frame", vd: the bytes, base64url}` |

Each record carries its source in `bn`. **Other bodies are sources too, for sight**: each
occupant's `description` (from its `body.made` or `GET {body}`) is seen by the others in
its location as `{bn: "urn:space:<location>:body:<name>:", n: "description", vs}`. A body
with no description is not seen.

**What is there** for one organ of a body: every record of every source of the organ's
sense in its location, in the sources' order, then (for the eye) the others' descriptions
by name — one pack, `Content-Type: application/senml+json`. Nothing there sends nothing.

## 4. What space does — on events, not by polling

| Happened | Space does |
|---|---|
| an occupant came in or moved (its PUT) | follows its stream from now; asks its body (`GET {body}`); pairs anew (§4.2); sends what is there to each perceiving organ of the newcomer; the newcomer's description to the eyes of those there |
| `body.made` on its stream | takes its body from the event; pairs anew (its organs are new); its arrival is owed again: what is there to its organs, its description to the others' eyes |
| `body.sense-attached` `{organ}` | sends what is owed to that organ, if anything |
| `body.sense-detached` `{organ}` | that organ is owed what is there (a new session behind it has taken nothing in) |
| `body.act-complete`, `tool: look_around`, not an error | sends what is there to the organs in `args.organs` |
| `body.let-go` | the body is gone: the others' mouths unpaired from its ear; it is still an occupant, and its next `body.made` brings it back |
| an occupant's DELETE | its mouth unpaired from every ear, the others' from its ear; its stream no more read |
| space's start | a hard reload: every occupant's stream followed from now, its body asked, everything paired, what is there sent to every occupant's every perceiving organ (as a look_around of each) |
| every `SPACE_RECONCILE` (30 s) | every body asked anew; pairings fixed; a body found made that space had not seen made is owed its arrival; what is owed to an organ with a sense behind it now is sent. In case an event was missed |

The bodies' streams are read with space's own consumer group `SPACE_GROUP`, each from the
moment space follows it (the group made at its end, or moved there): what a body told
before that, space learns by asking it. Other types on the stream are acknowledged and
passed over. One thing happens at a time: an event, a PUT and a reconcile never interleave.

### 4.1 Owed

An organ with no sense behind it (`sense: false` in `GET {body}`, or its ready bus
answering `503 no_sense`) takes nothing: what is there is **owed** to it and sent on its
`body.sense-attached` (or the next reconcile). A closed organ (`409 closed`) drops what it
is sent, as the body says; nothing is owed to it. A body not made yet (`GET {body}` `404`)
is in its location all the same, paired with nobody; its `body.made` brings it in.

### 4.2 Pairing

In a location every mouth is paired with every other ear there
(`PUT {body}/mouth/targets/{other} {"to": <other's ear audio_in>}`), and with no ear
elsewhere (`DELETE …/targets/{id}`, a `404` taken as done): space owns a mouth's targets,
and one it did not make is undone. A body made anew whose ear came back at the same
address is not paired again; one at another address is.

## 5. Health and config

`GET /health`: `{"status": "ok", "occupants": n, "counts": {paired, unpaired, sent, owed,
dropped, events, errors}, "last_error"?}`. The log is JSON lines on stdout: `entered`,
`left`, `made`, `let go`, `looks around`, `paired`, `unpaired`, `sent`, and every failure
with its `err`.

| Variable | Meaning | Default |
|---|---|---|
| `DATABASE_URL` | its own Postgres | required |
| `REDIS_ADDR` | where the bodies' streams and `space_events` are | required |
| `PORT` | the API | `8080` |
| `SEED_FILE` | locations made at start when not there | none |
| `SPACE_RECONCILE` | how often bodies are asked anew and pairings fixed | `30s` |
| `SPACE_GROUP` | the consumer group on the bodies' streams | `space` |

## 6. Not now

- What sounds now, not only what is always there: a location's events by sense in Redis
  (a stream and a `now` hash per sense), sound with its freshness; the bodies' own last
  phrases as sources.
- Smell, touch: a row of §3 each, when a body has the organ.
- Propagation: everyone in a location hears and sees everyone; no walls, distance, light.
- Source descriptions delivered with what is there (UNIT-142).
- A body on a stream not named `body_<name>_events` (a host's env body with `BODY_STREAM`).
- One space per Redis and Postgres: two would pair against each other.
