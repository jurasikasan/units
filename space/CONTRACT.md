# space — contract

Knows where bodies are, and makes them perceive by it. Whoever runs the world puts locations,
occupants and things through its API; space pairs mouths with ears, sends each organ what is there,
and answers bodies that ask to go, take, drop, give, and what they hold. It alone knows where a body is
and what it holds. It knows a body only by its URL and its stream.

```
 PUT locations, occupants, things ─▶ ┌───────┐ ─▶ mouth/targets   who hears whom
 POST take, drop, give, go ────────▶ │ space │ ─▶ ear/in, eye/in  what is there, SenML
 body_<name>_events ───────────────▶ └───────┘ ─▶ held            ask anew what you hold
                                         └──────▶ space_events    entered, left, thing-*
```

Names of locations, sources, exits and things are 2 to 32 of `a-z`, `0-9`, `_`, `-`, a letter first.
An error is `{"error": "<code>: …"}`: `400` `bad_request` (no code when the body is not the JSON
asked for, or is too large), `404` `not_found`, `502` `store` (Postgres failed), and those named below.
A PUT answers what is kept.

## 1. Locations

| Field | Meaning |
|---|---|
| `name` | in the path |
| `title` | required |
| `timezone` | optional, an IANA name (not `Local`): the time the place lives by. Kept for whoever plays the world; space converts nothing by it |
| `sources` | fixed scenery a sense takes in: `{name, sense, description?, content}`. `sense` and the OpenAI content parts of `content` are those of §3; `description` is stored and served, not delivered to bodies |
| `exits` | ways out on foot (§6.5): `{name, to, appearance}`. `to` is another location's name, which **need not be there**; `appearance` is required, content parts that `sight` takes (§3). Absent when there are none |

A source's and an exit's name is unique among both. An exit leads one way: the way back is the
other location's own.

| Call | |
|---|---|
| `GET /locations`, `GET /locations/{name}` | by name, each with `occupants`, the names of the bodies there |
| `PUT /locations/{name}` | written **whole**: what is left out is cleared. `201` made, `200` written anew; with `If-None-Match: *` only made, else `412` `exists`. At most 8 MiB |
| `DELETE /locations/{name}` | `204`; `409` while somebody is in it or a thing lies in it: `in_use: in it: a, b; lying in it: rock`. Exits that lead to it stay, and lead nowhere |

What is written anew is perceived on coming in or looking around next. No event tells of it.

`SEED_FILE`, a JSON array of locations with their `name`, is read at start: one not there is made, one
there is left as it is; one deleted comes back. A seed that is refused stops the start.

## 2. Occupants

An occupant is `{name, location, body, entered_at}`. `name` is the body's on its
host, 1 to 64 of `a-z`, `0-9`, `_`, `-`; its stream is `body_<name>_events` (body CONTRACT §2.2). `body`
is its `http(s)` URL there, `http://bodies:8080/bodies/a`.

| Call | |
|---|---|
| `GET /occupants`, `GET /occupants/{body}` | |
| `PUT /occupants/{body}` `{"location"?, "body"?}` | `201` came in; `200` moved, or its URL changed; the same again: `200`, nothing happens. What is left out is as it was, out of the world too. `400` `unknown_location`, also with none named or remembered; `bad_request` with no URL known. Answers once all of §4 is done |
| `DELETE /occupants/{body}` | left the world: `204`. Where it was is remembered; it goes on holding what it held |
| `GET /occupants/{body}/held` | §6.3 |
| `GET /absent`, `GET /absent/{body}` | who left the world: `{name, location, body, left_at}` |
| `DELETE /absent/{body}` | forgotten: `204` |
| `POST /occupants/{body}/go` | §6.5 |

`entered_at` is when it came into its location, by a PUT or on foot. A PUT with no
`location` never moves a body: name one only to move it. A remembered location may be deleted, and is
then `unknown_location`.

### 2.1 `space_events`

[`contracts/events.md`](../contracts/events.md); `ce_source` `/space`, `ce_subject` the body's name, `data`
`{"body", "location"}`. Things' are in §6.4.

| `ce_type` | When |
|---|---|
| `space.left` | it moved or walked out of a location (before its `space.entered`), or left the world |
| `space.entered` | it is in a location it was not in |

A restart tells nothing.

## 3. The sense table

What a content part becomes on an organ's ready bus, `POST {body}/<organ>/in`, as SenML (RFC 8428,
`application/senml+json`). On a source, another sense, part or image is refused.

| `sense` | Organ | Content part | Record |
|---|---|---|---|
| `hearing` | ear | `{"type": "text", "text"}` | `n: speech`, `vs` (hearing CONTRACT §4.2) |
| `sight` | eye | `{"type": "text", "text"}` | `n: description`, `vs` (sight CONTRACT §4.2) |
| `sight` | eye | `{"type": "image_url", "image_url": {"url"}}`, a base64 `data:` URL of a JPEG or PNG | `n: frame`, `vd` |

**What is there** for an organ is one pack, in this order; nothing there sends nothing:

| What | `bn` | To |
|---|---|---|
| in a location with exits, or with others doing something: `This is <title>.`, then for each of them, by name, `<name>: <state>.` | `urn:space:<location>:` | eye |
| sources of its sense, as written | `urn:space:<location>:<source>:` | ear, eye |
| exits, as written | `urn:space:<location>:<exit>:` | eye |
| things lying there, by id | `urn:thing:<id>:` | eye |
| the other bodies, by name | `urn:body:<name>:` | eye |

A body's or a thing's `bn` is the same wherever it is. A body looks as its host tells (`appearance`, body
CONTRACT §2.4; a host's older `description` is read as one text part). A part the eye does not take, an
image by link too, is skipped. A body with none is not seen, nor what it does. Words beside one picture are
its description, and no model is asked (sight §4.2).

Each of these records is a state, and carries two fields beside SenML's:

- `is_state: true`: sent again unchanged, it is nothing new.
- `visit`: a string to compare, nothing else. It is another when the one who looks, or what is seen, came
  into the location again, and only then.

What happened (§3.1, §6.2, §6.5) is an occurrence: one `description` record with neither field, told
each time, to eyes that are open with sight behind them, and owed to nobody (§4.1). A body with no
appearance acts unseen.

**What a body is doing**, its state (body CONTRACT §2.9), is in the location's record. A change is an occurrence from `urn:body:<name>:`, `is now:
<state>`, or `is no longer: <state>` when none follows.

### 3.1 Leaving

When a PUT moves an occupant elsewhere, or it leaves the world, those who stay see `has left`, from
`urn:body:<name>:`. Where to is not said; on foot, §6.5.

## 4. What space does

| Happened | Space |
|---|---|
| an occupant came in, moved, or its URL changed | reads its stream from now and asks its body (`GET {body}`); pairs anew (§4.2); has it ask what it holds (§6.3); sends its ear and eye what is there, and the others there its appearance and, when it is doing something, the location's record |
| `body.made` | the same, its body taken from the event |
| `body.sense-attached` | sends that organ what it is owed |
| `body.sense-detached` | that organ is owed what is there |
| `body.organ-tapped`, `body.organ-untapped` | pairs anew, with `SPACE_SOUND=tapped` |
| `body.act-complete` of `look_around` | sends what is there to the organs in `args.organs` |
| `body.woke` | sends its ear and eye what is there |
| `body.state-changed` | shows the change to the others there |
| `body.let-go` | unpairs it; it is still an occupant, and its next `body.made` brings it back |
| an occupant's DELETE | unpairs it, has its body ask what it holds, reads its stream no more |
| space's start | for every occupant as if it came in, every pairing made again; no leaving, coming or event is told. Nothing is done before who is where is read; with no Postgres it exits |
| every `SPACE_RECONCILE` | asks every body; mends pairings; sends what is owed; brings in a body made unnoticed |

An act that failed (`is_error`) or went through a held thing (`thing`) is nothing to space. Events, PUTs of occupants and things, and acts are done
one at a time.

### 4.1 Owed

An organ with no sense behind it (`sense: false`, or `503` from its ready bus) is **owed** what is
there, and gets it on `body.sense-attached` or at the next reconcile. So is one that could not be
reached. A closed organ (`409`) is owed nothing. A body not made yet (`404`) is in its location,
paired with nobody, until its `body.made`.

### 4.2 Pairing

Every mouth is paired with every other ear in its location, and no other: space owns a mouth's
targets, and undoes one it did not make. The call is the body's (body CONTRACT §2.7):

`PUT {body}/mouth/targets/{other}` `{"as": "urn:body:<name>:", "to"?, "in"?}`

`as` is whose voice it is, the name its looks have too, so to a mind they are one source. `to` is the
other ear's `audio_in`, the sound; `in` its `hearing_in`, the words as they are said:

| `SPACE_SPEECH`, `SPACE_SOUND` | An ear is given |
|---|---|
| `sound`, `always` | `to` |
| `words`, `always` | `to` and `in` |
| `words`, `tapped` | `in`; `to` too while the ear has a tap with a `to` |

An ear with no `hearing_in` is paired by sound.

**In a world of `words`** the ears are to be opened with no speech to recognise (`"hearing":
{"recognize": []}`), or every phrase is heard twice. Such ears do not hear who comes in sound only: a
person at a microphone, a phone line.

**With `tapped`**, for a body host with a silent voice, a tap gets the sound from the next phrase on.
While one ear is tapped, every mouth there speaks aloud. An ear opened to recognise something else in the
sound gets none until tapped.

## 5. Health and config

`GET /health`: `{"status": "ok", "occupants": n, "counts": {paired, unpaired, sent, owed, dropped, events,
errors, refused}, "last_error"?}`; `503`, `"status": "starting"`, until who is where is read.

| Variable | Meaning | Default |
|---|---|---|
| `DATABASE_URL` | its own Postgres, migrated at start | required |
| `REDIS_ADDR` | the bodies' streams and `space_events` | required |
| `PORT` | the API | `8080` |
| `SEED_FILE` | §1 | none |
| `SPACE_RECONCILE` | how often bodies are asked anew, above zero | `30s` |
| `SPACE_GROUP` | the consumer group on the bodies' streams | `space` |
| `SPACE_SPEECH` | `sound` or `words` (§4.2) | `sound` |
| `SPACE_SOUND` | `always` or `tapped`, which needs `SPACE_SPEECH=words` (§4.2) | `always` |

Another value of the last two, or of `SPACE_RECONCILE`, stops the start. One space to a Redis and a
Postgres.

## 6. Things

A thing lies in a location or is held by an occupant, and may be an MCP server for its holder. One holds
as many as its body's `hands` (body CONTRACT §2.4); only a PUT puts more on it.

| Field | Meaning |
|---|---|
| `id` | in the path |
| `appearance` | required: OpenAI content parts, each with a `type`. `description`, its older name, is read as one text part; both are refused |
| `state` | `whole` (the default) or `broken` |
| `location` \| `held_by` | exactly one |
| `server` | optional: an MCP Registry [`server.json`](https://github.com/modelcontextprotocol/registry). Its first `remotes[]` of type `streamable-http` is the MCP, required, an `http(s)` URL |
| `headers` | optional, `{name: value}`: values of the headers that remote declares, else its own `value`, else its `default`. Secret: told to the holder's body only |
| `made_at` | told only |

Refused: a `required` header with no value, one the remote does not declare, `headers` with no `server`, and
`{variables}` in the URL or a value. A GET leaves out the `value` of a header marked `isSecret`.

| Call | |
|---|---|
| `GET /things`, `GET /things/{id}` | by id; `?location=` those lying there, `?held_by=` those held by one |
| `PUT /things/{id}` | written whole, but `headers` absent keeps those kept, `{}` clears them. `201` made, `200` written anew; `400` `unknown_location`, `unknown_holder` (nobody in the world, unless it holds it already). At most 1 MiB |
| `DELETE /things/{id}` | `204` |

Breaking and mending are PUTs of `state`. A broken thing is seen and moved as before, but its holder is
told no MCP of it.

### 6.1 Seen

A thing that comes to lie in a location, made, put or dropped, is shown to all there at once. A held thing
is not seen. One changed where it lies is seen at the next look around; one the world takes, nobody sees go.

### 6.2 Moved by a body

A body asks, `by` its name. Each call is done or refused, `409` `{"error": <words for the one who acts>}`
with nothing moved; `404` when `by` is nobody in the world. A request closed before its
turn is not done; one begun is done whole.

| `POST /things/{id}/…` | Done when | Answer | Refused with |
|---|---|---|---|
| `take` `{"by"}` | it lies where `by` is, and its hands have room | `204` | `You hold the <id> already.`, `Your hands are full: you hold <ids>.`, `The <id> is part of the place and cannot be picked up.` (a source or an exit), `Nothing called <id> can be picked up here.` |
| `drop` `{"by"}` | `by` holds it | `204` | `You hold no <id>.` |
| `give` `{"by", "to"}` | `by` holds it, `to` is there too, made, and has room | `204` | `You hold no <id>.`, `You hold the <id> already.` (to oneself), `There is no <to> here.`, `The hands of <to> are full.`, `<to> cannot take it now.` (not made, no answer) |

The others there see it done, from `urn:body:<by>:`, an occurrence (§3): `picks up <id>`, `drops <id>`,
`gives <id> to <to>`. A PUT shows no doer.

### 6.3 A holder asks what it holds

`GET /occupants/{body}/held`: `{"things": [{"id", "description"?, "mcp"?, "headers"?, "by"?, "since"}]}`, by
id; `404` when it is in no world. `description` is its text parts on one line; `mcp` and `headers` its
server's remote while it is whole, secret values too; `by` who gave it, if somebody did; `since` when it
came into these hands.

When it changes by no act of the body's own (a gift, a PUT or DELETE of a thing, coming in, leaving), space
says so, `POST {body}/held` with no content, and the body asks. It asks by itself too (body CONTRACT §2.8).

### 6.4 `space_events`

`ce_subject` the thing's id; `data` `{"thing", "state", "location" | "held_by"}` as it is now, and more:

| `ce_type` | When | More |
|---|---|---|
| `space.thing-made` | its first PUT | |
| `space.thing-moved` | a PUT put it elsewhere | `from`: `{location}` \| `{held_by}` |
| `space.thing-picked-up` | a `take` | |
| `space.thing-dropped` | a `drop` | `by` |
| `space.thing-given` | a `give` | `from`, `to` |
| `space.thing-broken`, `space.thing-mended` | a PUT changed `state` | |
| `space.thing-removed` | its DELETE | |

### 6.5 Going through an exit

A body asks, as in §6.2: `POST /occupants/{body}/go` `{"from", "exit"}`, `from` the location it makes the
step in. `200`, the occupant: it is where the exit leads with all it holds, as if PUT there (§4), doing
nothing. The others see, each an occurrence (§3):

- where it was: `is no longer: <state>`, if it had one, and `leaves by <exit>`;
- where it comes: `comes in by <exit>`, the exit there that leads back when just one does, else
  `comes in`; then its appearance.

Refused, it stays: `There is no exit called <exit> here.`, `The <exit> leads nowhere.`, or, no longer in
`from`, `You are not in <from> any more, and did not go through its <exit>.`

## 7. Not now

No walls, distance or light within a location; a walk takes no time, an exit has no lock, a thing makes
no sound.
