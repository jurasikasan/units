# senses/proprioception — contract

The sense a body has of itself. Its body tells it how it is; it puts that in words for a mind:
what is so now, and what somebody else did to the body. It decides nothing, and asks nobody.
What the body is seen doing and what its hands hold is all it knows of by itself yet. Contact,
being pushed and texture are touch's, another sense: a thing put into the hand is told here only
as a change of what it holds.

```
 body ──POST proprioception_in──▶ proprioception ──▶ proprioception_events
        SenML: state, hands, held, put, taken, description   current-state, recognition-complete
```

## 1. Tools

MCP over streamable HTTP, stateless, on `/mcp`.

| Tool | In | Out |
|---|---|---|
| `open` | `idle_timeout_ms`, optional: how long without a pack closes the session; `0`: never; absent: `PROPRIOCEPTION_IDLE_TIMEOUT` | `session_id`, `proprioception_in`: the URL of §2 |
| `close` | `session_id` | `ok` |

One session to a body. Errors are tool errors whose text begins with a code: `bad_argument`,
`capacity`, `unknown_session`. Closing a closed session is `ok`, with no second event. A session
lives in memory: after a restart there is none, and its body opens another and tells everything
again. `_meta.traceparent` of `open` is on every event of the session.

## 2. Told: `POST {proprioception_in}`

A SenML pack (RFC 8428), `application/senml+json` (`application/json` is taken too), at most
1 MiB. A record is known by the last segment of its name:

```json
[{"bn": "urn:body:a:", "bt": 1798711205.12, "n": "hands", "v": 1},
 {"bn": "urn:thing:coffee-1:", "n": "held", "vs": "a cup of black coffee"},
 {"bn": "urn:thing:coffee-1:", "n": "put", "vs": "a cup of black coffee", "by": "tikhon"}]
```

| `n` | Value | Meaning |
|---|---|---|
| `state` | `vs`: what the body is doing, as others see it; `""`: nothing to say | so from then on. At most one in a pack |
| `hands` | `v`: how many things they hold; or `vb: false`: nobody knows | how the hands are from then on, **whole**: as many `held` come in the same pack. At most one in a pack |
| `held` | `vs`, optional: what it looks like | one of them; its base name is the thing's, `urn:thing:<id>:`, the last segment the id it is acted on by |
| `put`, `taken` | the same; `by`, a field beside SenML's, optional: who gave it | it came, or went, by no act of the body's own. What the body did itself is not told here: its mind knows that from the act's answer |
| `description` | `vs`: words | something felt, in words already ("Your left arm has gone to sleep."), from whoever its base name says. Of what happened only: with `is_state: true` it is refused, a state in words having nobody to say when it is over |

Times are SenML's: `bt` + `t`, absolute, or relative to the pack's arrival; events carry them, not
when they were handled. A pack is taken whole or not at all.

| Answer | When |
|---|---|
| `202` `{"accepted": n}` | its events are on the stream; `n` its records |
| `400` `bad_input: …` | not of this shape, an empty pack too; nothing is said of it |
| `404` `unknown_session`, `410` `closed` | no such session: open another |
| `413`, `415` `bad_input: …` | over 1 MiB; another `Content-Type` |
| `503` `not_told` | the stream did not take it: send it again. An event of it that was taken may come twice |

Refusals are `{"error": "<code>: …"}`.

## 3. Says: `proprioception_events`

[`contracts/events.md`](../../contracts/events.md); `ce_source` `/senses/proprioception`,
`ce_subject` the session, in `data` as `session_id` too. Of one pack what is so now comes first,
then each change.

**`propriorecog.current-state`** — what is so now, whole, of a pack with `state` or `hands`; the
one not in the pack is as it was told last. It is so until the next one of the same session: the
last is to be read, the ones before are worth nothing, and no one of them is something that
happened. `text` is empty when nothing is known.

```json
{"text": "Others see you now: sitting at a desk, writing. In your hands now: coffee-1 (a cup of black coffee); rock.", "language": "en", "is_state": true,
 "started_at": "2026-12-31T10:00:05.120Z"}
```

**`propriorecog.recognition-complete`** — something done to the body, or felt and told in words,
once, in the shape of every sense's recognition. `source` is the record's base name: the thing,
or who told the words. `input_type` is `hands` or `description`; of words that came as words
`language` is empty:

```json
{"request_id": "felt_5f0c…", "completion_cause": "success", "input_type": "hands",
 "source": "urn:thing:coffee-1:", "text": "tikhon put coffee-1 (a cup of black coffee) in your hand.", "language": "en",
 "started_at": "2026-12-31T10:00:05.120Z", "ended_at": "2026-12-31T10:00:05.120Z"}
```

**`propriorecog.session-closed`** — `{"reason": "closed" | "idle"}`.

The words, to the one whose body it is:

| Told | Said |
|---|---|
| `state` | `Others see you now: <its words>.`; nothing when empty |
| `hands` holding things | `In your hands now: <thing>; <thing>.`, a thing as `<id> (<description>)`, or `<id>` alone |
| `hands` holding none | `Your hands are empty now.` |
| `put`, `by` somebody | `<by> put <thing> in your hand.` |
| `put`, by nobody | `<thing> is in your hand now.` |
| `taken` | `<thing> is gone from your hand.` |
| `description` | its words |

The events are MRCP's recognizer's, as every sense's, under a resource of its own, `propriorecog`:
no standard has a vocabulary for this sense. Two things differ from the others:

- **There is no `start-of-input`.** Nothing is listened for: a thing is in the hand at once, and
  what has started is already known for what it is, as with any words sent to a sense.
- **There is a `current-state`.** Others perceive what goes by. What the hands hold goes on, with
  nobody doing anything; as a recognition each telling would be one more thing that happened,
  and be thought about and remembered beside the ones it replaces.

Whoever reads them takes the words as they are and knows nothing of hands. Another side of a body
is a record more in the pack and a sentence more in the same state.

## 4. Config

| Variable | Meaning | Default |
|---|---|---|
| `REDIS_ADDR` | where `proprioception_events` is | required |
| `PORT` | MCP, `proprioception_in`, health | `8080` |
| `PROPRIOCEPTION_IN_URL` | the base bodies reach it by, for `proprioception_in` | `http://proprioception:8080` |
| `PROPRIOCEPTION_MAX_SESSIONS` | sessions at once | `64` |
| `PROPRIOCEPTION_IDLE_TIMEOUT` | a session's timeout when `open` names none; `0`: never | `2m` |

`GET /health`: `{"status": "ok", "version", "sessions": n}`.
