# recollection — contract

Status: v0.1.0.

The sense that perceives inwardly: its source is a character's own memory
(units/memory). It follows what the character's other senses tell, asks memory
by the marks they tell it by, and tells what comes to mind as a percept like
theirs. To a mind it is one more channel, `recollection`.

It decides nothing and keeps nothing. It writes no cards: what is worth keeping
is somebody else's to say.

## 1. Attaching it

A character has a body, a mind and a memory; a session joins the three.

1. `open` with the character's name and its owner's id in memory. It follows the
   body's stream and answers the name of its own.
2. Add that stream to what the mind reads. For units/brain:
   `"senses": ["body_alice_events", "recollection_alice_events"]` in the spec
   (named, they replace the default, so the body's is named too), and
   `"keep": "4s,recollection:5m"`, so that a card waits for the next thought.

Neither the body nor the mind has to know of it.

**After a restart** it has no sessions: open them again. Opening what is open,
the same, changes nothing, so whoever declares a character may simply repeat it.

## 2. Tools

MCP over streamable HTTP at `/mcp`. An error's text starts with its code.

### `open(name, owner, senses?)` → `{events}`

| Argument | Meaning |
|---|---|
| `name` | the character: 1 to 64 of `a-z`, `0-9`, `_`, `-` |
| `owner` | uuid: whose memory is asked |
| `senses` | the streams to follow; default `["body_<name>_events"]` |

`events` is the stream told on, `recollection_<name>_events`. What was on the
followed streams before `open` is not looked at. The same name opened otherwise is
begun anew, its stream kept.

### `close(name)` → `{ok: true}`

It recollects no more; its stream is readable for a day after.

| Code | When |
|---|---|
| `bad_argument` | a name, an owner or a stream that is not as above |
| `capacity` | `RECOLLECTION_MAX_SESSIONS` are open |
| `unknown_session` | `close` of what is not open |
| `unavailable` | Redis does not answer |

## 3. What it follows

Every `*.start-of-input` and `*.recognition-complete` with a `source` and
`started_at`, whatever the sense. The **mark** is the last segment of `ce_source`
and that `source`, as it is: `/bodies/alice/hearing` with `urn:body:tikhon:` is
`{"sense": "hearing", "value": "urn:body:tikhon:"}`. It may be somebody, a thing
or a place. Passed over: a source that is an RTP SSRC (8 hex digits, another each
time for the same voice), one memory would refuse, and the channel
`recollection` itself.

With whatever is perceived, **oneself** is there too: the mark
`{"sense": "self", "value": "<owner>"}`, memory's custom for a card of its owner.

A mark is asked by exactly. Somebody whose card has only the mark of sight does
not come to mind by voice: whoever writes the card gives it both.

## 4. When something comes to mind

**On meeting**: at the first percept of a source, not at each word. While nothing
of it is perceived for longer than `RECOLLECTION_AWAY`, it is away; perceived
after that, it is met again. A source told by another sense for the first time is
asked about at once, by every sense it was told by.

**While it is near**, memory is asked again at the next percept of it, at most
every `RECOLLECTION_ASK_EVERY`, and the card is told again, as it is then. A card
begun or thought over meanwhile so comes within that time. One that has not
changed is for the mind to pass over.

What keeps it from flooding or waking a mind is in each event:

- `is_state: true` and a `visit`, the same through one meeting and another at the
  next. To units/brain the same card on the same visit is a repeat while the mind
  still has it before it, and is told again once it has not; met anew after an
  absence, or changed, it is new.
- `urgency: low`, always: it waits for the next thought and starts none.
- No more than 6 are told in 10 seconds. In a crowd the rest come as they go on
  being perceived.

**A card comes after the percept that brought it**, by as long as Redis and memory
take, milliseconds as a rule. Within the mind's settling it is in the same
thought. Later, it goes with the next one: no thought is held for it or made
again. Somebody who begins to speak is already met, so a card is mostly there
before the phrase is.

**With memory away** nothing comes to mind, and nothing says so; the other senses
are untouched. It is asked again at a later percept, 5 seconds on at the soonest.

A card led to by two sources (a voice's print, a body) is told under the one that
brought it first, while that one is near. Two cards led to by one source are told
together. A card forgotten in memory comes no more; what the mind was told of it
stays told.

## 5. The event

One type, `recollectionrecog.recognition-complete`, in the envelope of
[`contracts/events.md`](../../contracts/events.md): `ce_source`
`/senses/recollection`, `ce_subject` the owner, `ce_traceparent` of the percept
that brought it. The stream holds about the last 2000.

```json
{"request_id": "rc-59715838", "completion_cause": "success", "input_type": "recollection",
 "source": "urn:body:pasha:",
 "text": "What you remember of Pasha, from before, not from now: You saw: makes coffee in the cafe. mira told you: was a sailor once. You guess (toward you): warm, takes me for another Alice. Pleasant to you.",
 "started_at": "2027-01-01T11:15:31.348Z", "ended_at": "2027-01-01T11:15:31.348Z",
 "is_state": true, "visit": "dda00f92", "urgency": "low",
 "cards": [{"id": "0f900c3a-6d92-46b3-bbc3-a55f0a4b755b", "version": 1}]}
```

`source` is whom it is of, as the other senses name them, so a mind calls them the
same; of oneself it is `urn:recollection:yourself:`. The times are when it came to
mind. `cards` is what it was made of.

**The words.** First that it is of before. Then each line of the card, behind how
it was learned, in the card's order:

| `by` | Said |
|---|---|
| `seen` | `You saw: …` |
| `told` | `mira told you: …`, by the last segment of `teller`; with none, or an SSRC, `You were told: …` |
| `guessed` | `You guess: …` |

After it, in brackets, what the line says: `lived` is `(what was)`, `toward_me`
`(toward you)`, `expect` `(what to expect)`; `what` has none. Last, a `feeling` of
0.3 or more is `Pleasant to you.`, of -0.3 or less `Unpleasant to you.` Of a long
card the first lines within 1000 characters are told, then `There is more you do
not recall now.` A card with nothing to say is not told. The frame is English; the
lines are as they were written.

## 6. Config

| Variable | Meaning | Default |
|---|---|---|
| `REDIS_ADDR` | the streams followed and told on | required |
| `MEMORY_URL` | units/memory | `http://memory:8101` |
| `RECOLLECTION_AWAY` | nothing perceived of a source for longer is an absence | `10m` |
| `RECOLLECTION_ASK_EVERY` | how often memory is asked of a source that is near, at most | `1m` |
| `RECOLLECTION_MAX_SESSIONS` | sessions at once | `64` |
| `PORT` | MCP and health | `8080` |

`GET /health`: `{status, version, sessions: [{name, owner, senses, events,
perceived, asked, told, memory_errors, dropped}]}`. `dropped` counts percepts
passed over because 256 were waiting.

## 7. Boundaries

- No authorisation: whoever reaches it may open any memory onto a stream. The
  network in front of it decides who does.
- Who is near is in the process only: after a restart everybody is met anew, and
  comes to mind once more.
- What a card says is not logged.
