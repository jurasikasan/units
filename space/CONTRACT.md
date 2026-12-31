# space — contract

Revision 15 (UNIT-274): a holder's body is told all its hands hold, by id and in the words of
its appearance, a thing with no server too (§6.3), so its head sees what it holds and need not
remember it. In any order of release: a body host before its revision 26 is not told, and is
otherwise as before.
Revision 14 (UNIT-292): in a world in words an ear may be given the sound only while somebody
taps it for the sound (§4.2), `SPACE_SOUND=tapped` (§5), so that a body host with a silent voice
(its revision 24) has nothing synthesised that nobody listens to. Not said, everything is as before.
Revision 13 (UNIT-291): a mouth may be paired with an ear in words beside its sound (§4.2),
when the deployment says so: `SPACE_SPEECH=words` (§5). Not said, everything is as before.
**Before turning it on** release hearing (its revision 20) and the body host (its revision
21; an earlier one refuses the pairing, `400`, and nobody hears anybody), and open the ears
with no speech to recognise, or every phrase is heard twice.
Revision 12 (UNIT-284): a location may have **exits** (`exits`, §1), each leading to another
location, and a body's act `go(exit)` takes it there with what it holds (§6.5). Locations
without exits are as before, and what their occupants are sent too. The location is still
written whole: **a writer that does not know `exits` clears them**. Release space before the
body host (its revision 19): an earlier space drops the field and passes the act over.
Revision 11 (UNIT-277): a mouth is paired as its body (`as`, §4.2), so who is seen and heard
in one place is one source to a mind: `urn:body:<name>:` on both. In a world run by space a
voice's `source` is no longer its SSRC. **Release the body host first** (its revision 18): an
earlier one refuses the pairing (`400`) and nobody hears anybody. Then hearing (its revision
19) in any order: an earlier one goes on naming a voice by its SSRC.
Revision 10 (UNIT-266): those there see who picked a thing up, dropped it or gave it (§6.2):
an occurrence more on their eyes, so more for a mind to think of where things change hands.
Revision 9 (UNIT-276): one holds no more than two things by its own acts, `SPACE_HANDS`
(§5, §6.2): **a behaviour that changes for a world already running**; `0` keeps it as it
was. What is held over the bound stays held. A `pick_up` refused says what is true whether
or not the place's words name the thing: other words than before, for whoever compared them.
Revision 8 (UNIT-275): a location can be taken away, `DELETE /locations/{name}` (§1), when
nobody is in it and nothing lies in it.
Revision 7 (UNIT-265): those who stay see that somebody left, `has left`, an occurrence from
the one who left (§3.1).
Revision 6 (UNIT-264): a body is told under `urn:body:<name>:` wherever it is, as a thing is
under `urn:thing:<id>:`, not `urn:space:<location>:body:<name>:`: somebody met in another
place is the same source to a mind. Whoever read the old form reads this one. A source may
now be named `body`. Release it with a brain that knows a visit (its revision 24): an
earlier one drops somebody met in another place, looking the same, as a repeat.
Revision 5 (UNIT-263): every record of what is there carries a mark of the visit it is seen
on, `visit` (§3): the same room seen on coming back into it is no repeat to a mind, nor is
somebody who left and came back. No order of release: a unit that does not know the mark
behaves as before, and it works once space, the senses and the brain (its revision 24) have it.
Revision 4 (UNIT-261): a location may have a time zone (`timezone`, §1), kept for whoever
plays the world. Release it before one that writes it: an earlier space drops the field and
answers as if it had taken it.
Revision 3 (UNIT-258): every record of what is there carries `is_state: true` (§3), so that
a mind takes a look around an unchanged room for nothing new. Release it, with the senses
that pass the mark on, before a brain that asks for it (brain CONTRACT, revision 22).
Revision 2 (UNIT-149): things (§6). A thing lies in a location, seen there, or is held by
an occupant; space answers a body's `pick_up`, `drop`, `give` and puts a held thing's MCP
into its holder's hands. Told on `space_events` as `space.thing-*`.
Revision 1 (UNIT-125): space knows where bodies are and makes them perceive by it. Moved
here from an application that played space for its bodies, in neutral words: location,
source, occupant.

```
 PUT /locations/{name} ──▶ locations, sources ─┐                 ┌─▶ mouth/targets (who hears whom)
 PUT /occupants/{body} ──▶ occupants ──────────┼─▶ space ────────┼─▶ ear/in, eye/in (what is there, SenML)
 PUT /things/{id} ───────▶ things ─────────────┘     ▲           ├─▶ held/{thing} (a held thing's MCP)
 DELETE …                                            │           └─▶ space_events (entered / left, thing-*)
                body_<name>_events: made, sense attached, look_around, pick_up, drop, give
```

Space owns placement: who is where is its own state, put by whoever runs the world (an
application) through its API, not read from one. It pairs mouths with ears and sends what
is in a location to the organs of the bodies there (body CONTRACT §2.7). It knows bodies
only by their URL and their stream; it knows nothing of heads, games or players.

## 1. Locations

A location is `{name, title, timezone, sources, exits}`, kept on space's own Postgres (`DATABASE_URL`,
migrated on boot). `name`: 2 to 32 of `a-z`, `0-9`, `_`, `-`, starting with a letter.

`timezone` is optional: the local time the place lives by, an IANA name (`Europe/Kyiv`).
Space keeps it and gives it back, and converts nothing by it: its events and SenML stay in
absolute time. Not set, it is absent, and whoever plays the world has a default of its own.
No event tells that it changed.

A **source** is fixed scenery with content that a sense takes in, each on its own: a bard
singing, a fire in the hearth, a painting on the wall. It never moves and nobody holds it;
what moves, is held and may be an MCP server is a thing (§6).

```json
{"name": "bard", "sense": "hearing", "description": "a bard by the fire",
 "content": [{"type": "text", "text": "Once there lived Ragnar the Red…"}]}
```

| Field | Meaning |
|---|---|
| `name` | for addressing, named as a location is; unique in its location. SenML `bn` = `urn:space:<location>:<source>:` |
| `sense` | a row of the sense table (§3); another is refused |
| `description` | what a perceiver may call it ("the fire in the hearth"); stored and served, not delivered to bodies yet |
| `content` | OpenAI's content parts, in order; each a kind the sense takes (§3) |

An **exit** is a way out of the location, on foot (§6.5):

```json
{"name": "door", "to": "street", "appearance": [{"type": "text", "text": "a heavy oak door to the street"}]}
```

| Field | Meaning |
|---|---|
| `name` | for addressing, named as a location is; unique among the location's exits and sources. SenML `bn` = `urn:space:<location>:<exit>:`, as a source's, and what `go` is called with |
| `to` | the location it leads to, by its name; not its own |
| `appearance` | what is seen of it: OpenAI's content parts, held to what `sight` takes (§3); required |

It leads one way: the way back is the other location's own exit. `to` **need not be there**
when it is written, so two that lead to each other are written in either order; nothing
checks it but the one who goes (§6.5). An exit is seen by whoever comes in or looks around,
as a source is (§3). Space tells a perceiver no more of it than its appearance: say there
that it is a way out, and where to if that shows. Absent, `exits` is not told.

`SEED_FILE`, a JSON array of locations, is read at start: a location not there is made
from it, one there is left as it is, whatever was changed in it since — and whatever was
added to the seed since, a `timezone` and `exits` too: that takes a PUT. So one taken away that the
seed still names is made again at the next start: take it out of the seed too. A seed the
contract refuses stops the start.

| Call | |
|---|---|
| `GET /locations` | every location by name, with its sources and `occupants` (body names) |
| `GET /locations/{name}` | one, with who is there; `404` |
| `PUT /locations/{name}` | `{title, timezone, sources, exits}`, written whole (one without `timezone` clears it, one without `exits` them): `201` made, `200` written anew; with `If-None-Match: *` only made, `412` if it is there; `400` a name, a source or an exit against §1/§3, no title, a `timezone` that is not an IANA name (`Local` is not one). At most 8 MiB |
| `DELETE /locations/{name}` | taken away with its sources and exits: `204`; `404`; `409` when an occupant is in it (its body made or not) or a thing lies in it, `error` naming them: `in_use: in it: a, b; lying in it: rock` |

A source or an exit written anew is taken in by whoever comes in, is made anew or looks around next,
not by who is there already.

A location is never taken from under somebody: move them, move or remove the things, then
take it away. A thing held by somebody who left the world while in it lies nowhere and
keeps no location. Once gone, nobody can be put into it and nothing laid there (`400`), until
a PUT makes one of that name anew. No event tells it. Exits of others that lead to it keep
nothing from being taken away, and stay as they are written: they lead nowhere (§6.5) until
a location of that name is made anew, and then to it.

## 2. Occupants

An occupant is a body in a location. `{body}` is the body's name, as its host names it:
its stream is `body_<name>_events` (body CONTRACT §2.2).

| Call | |
|---|---|
| `PUT /occupants/{body}` | `{"location": "tavern", "body": "http://bodies:8080/bodies/a"}` — came in (`201`), or moved, or its body's URL changed (`200`). The same again is `200` and nothing happens. `400` a location that is not there, a name or URL against the rule |
| `DELETE /occupants/{body}` | left the world: `204`, `404`. What it holds it holds still (§6.3) |
| `GET /occupants` | every one: `{name, location, body, entered_at}` |
| `GET /occupants/{body}` | one; `404` |

`body` is the body's URL on its host: `GET {body}` is the body (§2.4 there), `{body}/ear/in`
and `{body}/eye/in` its ready buses, `{body}/mouth/targets/{id}` its mouth's pairings.
`entered_at` is when it came into the location it is in, by a PUT or on foot (§6.5: the
moment of the walk); it stays while it is PUT there again. So a PUT that names a place the
body has since walked out of takes it back there: whoever keeps places of its own reads
`GET /occupants` and takes a later `entered_at` for a walk. The PUT answers once space has done what a coming in does (§4); what a body did not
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

Each record of what is there — a source's, a thing's, a body's appearance — carries its
source in `bn` and **`is_state: true`**: it tells a state, not an occurrence, and sent again
unchanged it is nothing new. `is_state` is a field beside SenML's own (a reader that does
not know it passes it over, RFC 8428 §4.4); hearing and sight pass it on in their events.

**`visit`** beside it marks the visit it is seen on, a string to be compared and nothing
else. It is another when the one who looks came into the location — back into one it was in,
too — or when what is seen came to be there: a body that came in again, a thing that came to
lie there again. A source is always there. It is the same for a look around, for a body made
anew where it is, for a thing broken or described anew where it lies, and after a restart of
space. A mind takes a state for a repeat only on the same visit (brain CONTRACT §3).
What space says of an act refused (§6.2) is an occurrence and carries neither: refused twice
is told twice.

**Other bodies are sources too**: each occupant's
`appearance` (from its `body.made` or `GET {body}`, body CONTRACT §2.4) — OpenAI content
parts, as a source's content — is shown to the others in its location by the same table,
under `bn` `urn:body:<name>:`, the same in every location: a text part as `{n: "description", vs}`, an
image as `{n: "frame", vd}`. A row takes an appearance only where it says so: today sight
(a body's words are not speech to the ear). A part no organ there takes, or one its row
cannot make a record of (an image by link, not a JPEG or PNG), is skipped, not refused —
an appearance is the body's, not put here. A body with no appearance is not seen. A body
host of the release before tells a `description` instead: read as one text part
(UNIT-155, for one release).
A source's, a thing's or a body's words and picture reach an eye in one pack under one
`bn`, so the eye takes them as **one observation, the words its description** — the
picture travels, the vision model is not asked (sight CONTRACT §4.2, UNIT-158). A picture
without words is described by the eye's model; two pictures of one source keep the words
apart.

**What is there** for one organ of a body: every record of every source of the organ's
sense in its location, in the sources' order, then (for the eye) its exits in theirs, then the others' appearances
by name, each in its parts' order — one pack, `Content-Type: application/senml+json`. Nothing there sends nothing.
For the eye, the things lying there (§6.1) come between the exits and the others, by id.

**What place it is**: in a location with exits the eye is told first `This is <title>.`, from
the place itself (`bn` `urn:space:<location>:`), a state on its visit as a source's: one who
walks from place to place can say where it is, and a look around says it again. A location
without exits says nothing of itself.

### 3.1 Leaving

When an occupant is moved out of a location by a PUT, or leaves the world (its DELETE), those
who stay see it (one who goes on foot is seen to go by its exit instead, §6.5): `{bn: "urn:body:<name>:", n: "description", vs: "has left"}` to every organ that takes
its appearance — an occurrence, so with no `is_state` and no `visit`: leaving twice is told
twice. The words are space's own and the same for both; where it went is not said, one sees
that it left. Neither the one who left nor those where it came to are told of it; of two who
go together, each its own PUT, the second sees the first leave, then meets it. One never seen (no appearance) leaves unseen. An organ closed or
with no sense behind it never learns, as with an act refused (§6.2): a look around shows who
is there. A restart of space, a body made anew or let go by its host, and a PUT into the same
location are no leaving. How it left, a door slammed, is an act of its own, done before; what
it carried goes with it unsaid.

## 4. What space does — on events, not by polling

| Happened | Space does |
|---|---|
| an occupant came in or moved (its PUT) | follows its stream from now; asks its body (`GET {body}`); pairs anew (§4.2); puts what it holds that it lacks into its hands, and tells it what they hold (§6.3); sends what is there to each perceiving organ of the newcomer; the newcomer's appearance to the organs of those there that take it; to those where it was, that it left (§3.1) |
| `body.made` on its stream | takes its body from the event; pairs anew (its organs are new); puts what it holds back into its hands (§6.3); its arrival is owed again: what is there to its organs, its appearance to the others' organs |
| `body.sense-attached` `{organ}` | sends what is owed to that organ, if anything |
| `body.organ-tapped`, `body.organ-untapped` `{organ, tap, to?}` | with `SPACE_SOUND=tapped`: pairs the mouths there with that ear in sound, or in words only again (§4.2) |
| `body.sense-detached` `{organ}` | that organ is owed what is there (a new session behind it has taken nothing in) |
| `body.act-complete`, `tool: look_around`, not an error | sends what is there to the organs in `args.organs` |
| `body.act-complete`, `tool: pick_up`, `drop`, `give`, not an error | answers the act in the world, and shows it to the others there (§6.2) |
| `body.act-complete`, `tool: go`, not an error | moves it through the exit, or refuses (§6.5): then all that a PUT into another location does, but how it is seen to go and come |
| `body.let-go` | the body is gone: the others' mouths unpaired from its ear; it is still an occupant, and its next `body.made` brings it back |
| an occupant's DELETE | its mouth unpaired from every ear, the others' from its ear; what it holds taken out of its hands (held still); its stream no more read; those there see it leave (§3.1) |
| space's start | a hard reload: every occupant's stream followed from now, its body asked, everything paired, its hands fixed, what is there sent to every occupant's every perceiving organ (as a look_around of each) |
| every `SPACE_RECONCILE` (30 s) | every body asked anew; pairings fixed; hands fixed (a mount the body lacks put, by its `held` ids and URLs; one it has and should not taken out); a body found made that space had not seen made is owed its arrival; what is owed to an organ with a sense behind it now is sent. In case an event was missed |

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
(`PUT {body}/mouth/targets/{other} {"to": <other's ear audio_in>, "as": "urn:body:<name>:"}`,
`<name>` the mouth's own body), and with no ear
elsewhere (`DELETE …/targets/{id}`, a `404` taken as done): space owns a mouth's targets,
and one it did not make is undone. A body made anew whose ear came back at the same
address is not paired again; one at another address is.

`as` is whose voice it is, under the name its appearance is seen by (§3): the voice carries
it from its first packet, and hearing tells it as the `source` (hearing CONTRACT §4.1), so
what a body says comes from the same source as its looks, whichever is met first. It is
said by space because who is there is space's; a sender space did not pair — a phone line, a
device — has no name from it, and stays a voice. At its start space pairs everything again,
pairings that stand too, so each has its `as`.

**In words** (UNIT-291). With `SPACE_SPEECH=words` the pairing carries the other ear's ready bus
too, `"in": <other's ear hearing_in>`, and the mouth tells it what it says in words, as it is
said (body CONTRACT §2.7): nothing has to be recognised, and nobody mishears. The sound goes
beside it, for whoever taps that ear. An ear without a `hearing_in` is paired by sound only.

It is the whole world's setting, as the ears it needs are made for it: an ear told in words
is opened by its application with nothing of speech to recognise (the body spec's
`"hearing": {"recognize": []}`), which space neither sees nor checks. Such an ear does not hear
**who comes in sound only**: a person at a microphone, a phone line. Where they are to be
heard, the world stays on `sound`.

**The sound where it is listened to** (UNIT-292). With `SPACE_SOUND=tapped` beside
`SPACE_SPEECH=words`, an ear told in words is paired with no `to` while nobody taps it for its sound:
the words come alone, and a body host with a silent voice makes no other (body CONTRACT §2.7). An ear
with a tap that has a `to` (somebody listens, a recorder records) is paired in sound as well, and
the taps are read off the body's own: `body.organ-tapped` and `body.organ-untapped` on its stream,
`taps` in its `GET`. So:

- the sound is there from the phrase after the tap. One begun before the pairing reached the mouth,
  some milliseconds after the tap, is told in words and stays silent;
- while one ear is tapped, every mouth in its location speaks in its own voice, and with a slow one
  all who are there wait for its phrases, those told in words too;
- a tap for words only (`in`) and one on the eye are nobody listening; a tap on a closed ear is
  somebody. The same tap put again changes nothing;
- an ear with no `hearing_in` is paired by sound, tapped or not. One opened to recognise something
  else in the sound (its levels, music) has none of a voice to recognise it in until it is tapped.

A space started with the other setting mends every pairing at its start.

## 5. Health and config

`GET /health`: `{"status": "ok", "occupants": n, "counts": {paired, unpaired, sent, owed,
dropped, events, errors, mounted, unmounted, refused}, "last_error"?}`. The log is JSON
lines on stdout: `entered`, `left`, `made`, `let go`, `looks around`, `paired`, `unpaired`,
`sent`, `thing put`, `thing removed`, `acts`, `refused`, `mounted`, `unmounted`, `hands told`, and every
failure with its `err` — never a thing's header values.

| Variable | Meaning | Default |
|---|---|---|
| `DATABASE_URL` | its own Postgres | required |
| `REDIS_ADDR` | where the bodies' streams and `space_events` are | required |
| `PORT` | the API | `8080` |
| `SEED_FILE` | locations made at start when not there | none |
| `SPACE_RECONCILE` | how often bodies are asked anew and pairings fixed | `30s` |
| `SPACE_GROUP` | the consumer group on the bodies' streams | `space` |
| `SPACE_SPEECH` | how a mouth is paired with an ear (§4.2): `sound`, or `words`, in words beside the sound. Another value stops the start | `sound` |
| `SPACE_SOUND` | whether an ear told in words is given the sound too (§4.2): `always`, or `tapped`, only while somebody taps it for the sound. `tapped` without `SPACE_SPEECH=words`, or another value, stops the start | `always` |
| `SPACE_HANDS` | how many things one holds by its own acts (§6.2); `0`: no bound | `2` |

## 6. Things

A **thing** moves: it lies in a location or is held by an occupant, it can be given,
dropped, broken, and it may be an MCP server — its holder's hands carry it (body CONTRACT
§2.8). A key, a rock: a thing without one, seen and carried, never mounted. Where it is and
who holds it is space's, put by whoever runs the world, and changed by the bodies' acts.

| Field | Meaning |
|---|---|
| `id` | `{id}` in the path, named as a location is. SenML `bn` = `urn:thing:<id>:` — the same source the body gives what a held thing shows |
| `appearance` | what an observer perceives of it: OpenAI content parts, a JSON array of one or more objects each with a `type`, as a body's; required. Told as kept |
| `description` | appearance's older name, read for one release (UNIT-155) as `[{"type": "text", "text": description}]`; with `appearance` too, `400`; never told |
| `state` | `whole` (absent: whole) or `broken` |
| `location` \| `held_by` | exactly one: a location that is there, or an occupant's name |
| `server` | optional: the thing's [`server.json`](https://github.com/modelcontextprotocol/registry) as the MCP Registry has it, read through the registry's own Go types. Its MCP is the first `remotes[]` entry of type `streamable-http`: an `http(s)` URL without `{variables}` |
| `headers` | optional, `{name: value}`: the values of that remote's declared `headers` (a bearer token). Secrets of the world: kept on space's Postgres, sent to the holder's body, never returned, never logged |

A header's value is the one in `headers`, else the remote's own `value`, else its
`default`; a `required` header left without one, a name in `headers` the remote does not
declare, a value with `{variables}`, or a server with no `streamable-http` remote is refused
(`400`). GET leaves out the `value` of a header the server.json marks `isSecret`.

| Call | |
|---|---|
| `PUT /things/{id}` | written whole: `201` made, `200` written anew. `headers` absent keeps those kept (GET never shows them); `{}` clears them. `400` against the table above, a location not there, or `held_by` nobody in the world — but one who left it may go on holding what it held. At most 1 MiB |
| `GET /things` | every one by id; `?location=` those lying there, `?held_by=` those held by one |
| `GET /things/{id}` | one; `404` |
| `DELETE /things/{id}` | gone from the world, out of its holder's hands: `204`, `404` |

Breaking is not an act: whoever runs the world PUTs `state: broken` (and `whole` to mend).
Broken, a thing is still seen and carried, given and dropped, but not mounted.

### 6.1 Seen

A thing lying in a location is perceived there by its appearance, under
`bn` `urn:thing:<id>:`, as a body's is (§3: text → `description`, image → `frame` to the
eye, a part no organ takes skipped): in what is there (§3), and on coming to lie there —
made there, put there, dropped there — sent at once to those there, the dropper too, as a
newcomer's appearance is. A thing held is not seen
lying anywhere: that it is held, its holder's body is told (§6.3; what a held thing shows is the body's own, body CONTRACT §2.8). A thing
going sends nothing of itself: who picked it up is seen (§6.2), and a look around shows it
gone.

### 6.2 Acts

Space answers a body's acts (body CONTRACT §2.3), read off its stream as `look_around` (`go`: §6.5):

| Act | Done when | Then | Refused with |
|---|---|---|---|
| `pick_up(thing)` | the thing lies in the actor's location, and its hands are not full | held by the actor; `space.thing-picked-up` | `The <thing> is part of the place and cannot be picked up.` (a source or an exit of the location, by its name), `You hold the <thing> already.`, `Nothing called <thing> can be picked up here.` (anything else), `Your hands are full: you hold <thing>, <thing>.` |
| `drop(thing)` | the actor holds it | lies in the actor's location, seen there; `space.thing-dropped` | `You hold no <thing>.` |
| `give(thing, to)` | the actor holds it, and `to` is another occupant in its location whose hands are not full | held by `to`; `space.thing-given` | `You hold no <thing>.`, `There is no <to> here.`, `You hold the <thing> already.`, `The hands of <to> are full.` |

Space does not know what a source's words name: a kettle its description puts on the stove
is no thing, and yet the actor has just seen it. So the refusal does not say that it is not
there, only that it is not to be had.

**Hands are full** at `SPACE_HANDS` things held (default 2, whole or broken, with a server
or without; `0`: never). The bound is on acts: whoever runs the world puts into anybody's
hands what it will (`held_by`), and what is held over the bound — put there, or before
there was one — stays held; its holder takes no more until it holds fewer. Weight and bags
are not here.

The body answers its act at once and knows nothing of what is around (body CONTRACT
§2.3), so a refusal can only be perceived: a record
`{bn: "urn:space:<location>:", n: "description", vs: <why>}` from the location itself, sent
to the actor's eye. **An actor whose eye is closed, has no sense behind it, or that has no
eye never learns** that its act was refused; nothing is owed. A failed act (`is_error`) and
a call through a held thing (`thing` in its event) are nothing to space.

**Those there see an act done**, who did it and what: from the one who did it,
`{bn: "urn:body:<name>:", n: "description", vs}`, `vs` `picks up <thing>`, `drops <thing>` or
`gives <thing> to <to>`, the thing by its id — an occurrence, as a leaving is (§3.1): no
`is_state`, no `visit`, told to every other body in the location whose eye is open with
sight behind it, once, the one given to included. The one who did it is not told: it knows
what it did. One with no appearance does it unseen. A dropped thing is then seen lying there
(§6.1). A refused act is told to nobody but the actor. What whoever runs the world does to a
thing (a PUT, a DELETE) is nobody's act and shows no doer.

### 6.3 Hands

A thing held, whole, with a server is **mounted**: `PUT {holder's body}/held/{id}`
`{"mcp": <the remote's url>, "headers": {…}}` (body CONTRACT §2.8). It is taken out
(`DELETE …/held/{id}`, a `404` taken as done) when dropped, given away, broken, removed, or
when its holder leaves the world; given, it is put into the new holder's hands.

**A holder leaving the world keeps holding** what it held: its things leave with it,
taken out of its hands, and are put back when it is PUT into a location again. A body let
go or made anew holds nothing: on its `body.made` space puts back what it holds; a body's
`body.let-go` takes nothing out on space's side. A holder not made yet is mounted on its
`body.made`. An occupant whose body's URL changed has its things taken out at the old URL
and put in at the new one.

**The holder is told what it holds** (UNIT-274): `PUT {holder's body}/hands`
`{"things": [{"id", "description"}]}` (body CONTRACT §2.8), everything it holds, by id — whole or
broken, with a server or without — and `[]` for nothing, so empty hands are known to be empty.
`description` is the text parts of its appearance on one line; a picture is not told, and a
thing with only a picture goes by its id. Told when it changes, whatever changed it: a
`pick_up`, a `drop`, a `give` (both), a PUT that puts it there, takes it away or describes it
anew, a DELETE; when an occupant comes in and when its body is made; and by a reconcile when the
body has it otherwise. One who leaves the world is told nothing more (`DELETE …/hands`). A `404`
is a body host that is not told such things: nothing is wrong. An act is told of in the hands
before those there see it done (§6.2).

### 6.4 `space_events`

`ce_subject` the thing's id; `data` `{"thing", "state", "location" | "held_by"}` as it is
now, and:

| `ce_type` | When | more in `data` |
|---|---|---|
| `space.thing-made` | its first PUT | |
| `space.thing-moved` | a PUT put it somewhere else (lying elsewhere, or in other hands) | `from` `{location}` \| `{held_by}` |
| `space.thing-picked-up` | a `pick_up` done | |
| `space.thing-dropped` | a `drop` done | `by` |
| `space.thing-given` | a `give` done | `from`, `to` |
| `space.thing-broken`, `space.thing-mended` | a PUT changed its `state` | |
| `space.thing-removed` | its DELETE | |

### 6.5 Going through an exit

`go(exit)` (body CONTRACT §2.3), read off the actor's stream as the acts of §6.2 are:

| Done when | Then | Refused with |
|---|---|---|
| the actor's location has an exit of that name, and the location it leads to is there | the actor is in that location, as if PUT there: `entered_at` is that moment, `space.left` and `space.entered` are told, its mouth and ear are paired there and no more where it was, it is sent what is there, and what it holds goes with it, in its hands | `There is no exit called <exit> here.`, `The <exit> leads nowhere.` |

Refused, nothing moves; the refusal is told as any other's (§6.2), from the location to the
actor's eye.

**The others see it go and come**, from the one who goes, each once, as an act done is seen
(§6.2: an occurrence, to every open eye with sight behind it; one with no appearance goes
unseen):

- where it was: `leaves by <exit>`, instead of `has left` (§3.1);
- where it comes to: `comes in by <exit>`, the exit **there** that leads back, when just one
  does; else `comes in`. Then its appearance, a state, as any newcomer's (§4): that says who
  is there, this what happened, and a look around later repeats only the first, which a mind
  knows already. They are two packs, so that its words and its picture stay one observation
  (§3).

The one who goes is told of neither. A PUT into another location stays what it was, a move by
whoever runs the world: `has left`, and there only the appearance.

## 7. Not now

- A lock on an exit, a time on the way, a sound through a door.
- Things made by an act (craft), lost by a rule, broken by a person's act: only the world's
  PUT breaks and mends.
- A thing's `remotes[]` URL or header with `{variables}`; `packages` (stdio) — a thing is
  reached over the network or not at all.
- A thing that sounds or is seen in more than words (its own sight or hearing content, as
  a source has).
- A thing put elsewhere or removed by whoever runs the world: where it lay, nobody sees it go.

- What sounds now, not only what is always there: a location's events by sense in Redis
  (a stream and a `now` hash per sense), sound with its freshness; the bodies' own last
  phrases as sources.
- Smell, touch: a row of §3 each, when a body has the organ — and parts of an appearance
  for them (a scent, footsteps) go the same way, the shape unchanged.
- Propagation: everyone in a location hears and sees everyone; no walls, distance, light.
- Source descriptions delivered with what is there (UNIT-142).
- A body on a stream not named `body_<name>_events` (a host's env body with `BODY_STREAM`).
- One space per Redis and Postgres: two would pair against each other.
