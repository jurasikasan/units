# senses/proprioception — contract

The sense a body has of itself. Its body tells it how it is; it puts that in words for a mind:
what is so now, and what somebody else did to the body. It decides nothing, and asks nobody.
What the hands hold is all it feels yet.

```
 body ──POST proprioception_in──▶ proprioception ──▶ proprioception_events
        {at, hands, changed}                          current-state, recognition-complete
```

## 1. Tools

MCP over streamable HTTP, stateless, on `/mcp`.

| Tool | In | Out |
|---|---|---|
| `open` | `idle_timeout_ms`, optional: how long without a pack closes the session; `0`: never; absent: `PROPRIOCEPTION_IDLE_TIMEOUT` | `session_id`, `proprioception_in`: the URL of §2 |
| `close` | `session_id` | `ok` |

One session to a body. Errors are tool errors whose text begins with a code: `bad_argument`,
`at_capacity`, `unknown_session`. A session lives in memory: after a restart there is none, and
its body opens another and tells everything again. `_meta.traceparent` of `open` is on every
event of the session.

## 2. Told: `POST {proprioception_in}`

JSON, at most 1 MiB: how the body is, **whole**, each time that changes.

```json
{"at": "2026-12-31T10:00:05.120Z",
 "hands": [{"id": "coffee-1", "description": "a cup of black coffee"}],
 "changed": [{"at": "2026-12-31T10:00:05.120Z", "what": "put",
              "thing": {"id": "coffee-1", "description": "a cup of black coffee"}, "by": "tikhon"}]}
```

| Field | Meaning |
|---|---|
| `at` | since when it is so; required |
| `hands` | all the hands hold, each by the `id` it is acted on by and, optionally, what it looks like in words; `[]`: empty; `null` or absent: nobody knows |
| `changed` | optional: what came (`put`) or went (`taken`) by no act of the body's own, in order; `by`: who gave it. What the body did itself is not told here: its mind knows that from the act's answer |

| Answer | When |
|---|---|
| `202` `{"accepted": 1}` | its events are on the stream |
| `400` `bad_input: …` | not of this shape, or with a field not named here; nothing is said of it |
| `404` `unknown_session`, `410` `closed` | no such session: open another |
| `413` `bad_input: …` | over 1 MiB |
| `503` `not_told` | the stream did not take it: send it again. An event of it that was taken may come twice |

Refusals are `{"error": "<code>: …"}`.

## 3. Says: `proprioception_events`

[`contracts/events.md`](../../contracts/events.md); `ce_source` `/senses/proprioception`,
`ce_subject` the session. Of one pack the state comes first, then each change.

**`propriorecog.current-state`** — what is so now, whole. It is so until the next one of the same
session: the last is to be read, the ones before are worth nothing, and no one of them is
something that happened. `text` is empty when nothing is known.

```json
{"text": "In your hands now: coffee-1 (a cup of black coffee); rock.", "is_state": true,
 "started_at": "2026-12-31T10:00:05.120Z"}
```

**`propriorecog.recognition-complete`** — something done to the body, once, in the shape of every
sense's recognition:

```json
{"request_id": "felt_5f0c…", "completion_cause": "success", "input_type": "hands",
 "text": "tikhon put coffee-1 (a cup of black coffee) in your hand.", "language": "en",
 "started_at": "2026-12-31T10:00:05.120Z", "ended_at": "2026-12-31T10:00:05.120Z"}
```

**`propriorecog.session-closed`** — `{"reason": "closed" | "idle"}`.

The words, to the one whose body it is:

| Told | Said |
|---|---|
| `hands` with things | `In your hands now: <thing>; <thing>.`, a thing as `<id> (<description>)`, or `<id>` alone |
| `hands` `[]` | `Your hands are empty now.` |
| `put`, `by` somebody | `<by> put <thing> in your hand.` |
| `put`, by nobody | `<thing> is in your hand now.` |
| `taken` | `<thing> is gone from your hand.` |

Whoever reads the events takes the words as they are and knows nothing of hands. Another side of
a body (how it stands, what touches it) is a field more in the pack and a sentence more in the
same state.

## 4. Config

| Variable | Meaning | Default |
|---|---|---|
| `REDIS_ADDR` | where `proprioception_events` is | required |
| `PORT` | MCP, `proprioception_in`, health | `8080` |
| `PROPRIOCEPTION_IN_URL` | the base bodies reach it by, for `proprioception_in` | `http://proprioception:8080` |
| `PROPRIOCEPTION_MAX_SESSIONS` | sessions at once | `64` |
| `PROPRIOCEPTION_IDLE_TIMEOUT` | a session's timeout when `open` names none; `0`: never | `2m` |

`GET /health`: `{"status": "ok", "version", "sessions": n}`.
