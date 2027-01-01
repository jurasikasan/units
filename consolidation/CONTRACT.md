# consolidation — contract

What sleep does to memory. By command, it goes through what an owner lived since it last did, and
writes anew the cards of whom, what and where the owner met, and of the owner itself. It runs
without whoever plays the owner, so that nobody is the author of its memories.

```
 threads ──the journal──▶ one subject at a time ──lines, numbered──▶ a model
                                    │                                  │ statements, and the lines they rest on
 memory ◀──a version a subject── how each was learned, derived ◀──────┘
```

It keeps nothing of its own: the progress is on the cards (§3). It does not forget, dream, or know
when somebody falls asleep.

## 1. Calls

### `POST /owners/{owner}/run`

Begins a run for the owner, a uuid: whose memory it is. `202` with the state (§1.2).

| Field | Meaning | Default |
|---|---|---|
| `thread` | the thread in threads where its journal is; required | |
| `name` | what the owner is called, 1–200 characters; required | |
| `subject` | the `sender` of the owner's own entries there | the owner |
| `is` | the sources by which the owner perceives itself: `["urn:body:nora:"]`. Its voice heard is then its own word, and no card of a stranger is begun for it | those on its own card |
| `language` | what the cards are written in, in English words: `Russian` | as most of the lines |
| `voice` | who speaks, in English words, up to 200 characters: `a woman`. Without it the model has the owner's own words to see it from, and where they do not show it is asked to word it so that nothing does | |
| `senders` | `{channel: sender}`, when the brain was given `senders` of its own | as the brain derives them |
| `model` | `{url, model, key?}`, an OpenAI chat door with its `/v1` | the config's |
| `budget` | `{calls?, tokens?}`, 2 and 30000 or more; never over the config's | the config's |

| Code | When |
|---|---|
| `400` | `bad_argument: …`, an unknown field too |
| `404` | `unknown_thread: …` |
| `409` | a run goes for this owner: its state |
| `503` | `unavailable: …`, threads does not answer; `capacity: …`, too many runs |

### `GET`, `DELETE /owners/{owner}/run`

`GET` tells how the owner's last run goes or went; `DELETE` stops it where it stands, waits for that,
and tells the same. `404` when there was none since this process began. Neither tells a word of what
is remembered.

### 1.2 The state

| Field | Meaning |
|---|---|
| `state` | `going`, `done`, `stopped` |
| `reason`, `error` | why it stopped (§4) |
| `from`, `to`, `through` | entries of the thread: the first to go through, the last there was at the beginning, and the one up to which all is gone through. `from` over `to`: nothing was lived since |
| `model`, `budget`, `spent` | `{calls, tokens}` |
| `waited_seconds` | how long it has waited for the model's door, in all |
| `cards_made`, `cards_changed`, `cards_unchanged` | versions written, by what they brought |
| `lines` | `written`, `replaced`, and what the model wrote that was not taken: `malformed`, `unfounded` (named no line), `repeated`, `told_of_self` (§2.3), `unfelt` (§2.2), `no_room`. Of old lines: `past`, said as past; `outranked`, were to give place to one less sure and did not (§2.3); `guesses_gone`, gave it on a full card |
| `passed_over` | `{source, from, to}`: of whom nothing readable was had in this stretch (§4) |
| `owner`, `thread`, `started_at`, `ended_at` | |

`GET /health`: `{status, version, going}`.

## 2. What it writes

### 2.1 Of whom

Of every `source` perceived in the stretch, as [the brain](../brain/CONTRACT.md) writes it beside a
percept (§2.4 there); of whoever has a card and was spoken of by name; and of the owner. Not of an
RTP SSRC, which names another tomorrow, nor of somebody only spoken of who has no card. Names are
known across scripts: `bruno` in "Бруно".

**Marks.** A new card gets the source under `sight` and `hearing` both, whichever it was met by, and
under any other channel it was perceived on (`proprioception`, for a thing held), so that
[recollection](../senses/recollection/CONTRACT.md) finds it by each. A card that lacks some of them is
given them. The owner's has `{"sense": "self", "value": "<owner>"}`. Sources that lead to one card are
thought over as one.

**Name.** A new card is named by the last segment of its source, the owner's by `name`. A name that
is there is kept, and so is a `feeling`: it writes none.

A subject of whom nothing was worth keeping gets a version all the same, a new one with a name and no
lines: it says how far that subject is gone through.

### 2.2 How it was learned

The model is asked about one subject, with its card's lines and the journal's where it occurs, and
names for each statement the lines it rests on. From those, not from the model:

| It rests on | `by` |
|---|---|
| somebody's words, whatever else | `told`, `teller` the source who said most of them, of two the later |
| else the owner's own words or thoughts, whatever else | `guessed`: that one said so does not make it so |
| else percepts and acts | `seen`; `guessed` for `toward_me` and `expect` |

`rests_on` is the entries named, the sources of an old line named among them. A statement that rests
on nothing is not written. What an act answered is `seen`, whatever words it brought: a message read
off a phone is not told apart.

**What the owner felt** is written only when one of the lines it rests on is the owner's own word, as
`lived`, `guessed`: a percept of a place does not show what was felt there. It is the model that says a
statement is of a feeling; one it passes off as something else is not told apart.

What [recollection](../senses/recollection/CONTRACT.md) brought is left out of the journal as it is read.

### 2.3 What stays

An old line stays as it is, sources and all, unless a new one is put in its place that is at least as
sure: `seen`, then `told`, then `guessed`. When a card with old lines gets new ones, the model is asked
once more, which of the old are no longer so:

| The old line | Ended by | Then |
|---|---|---|
| any | one at least as sure | it gives its place |
| `seen` | `told` | it stays `seen`, its sources too, and is said as past: "was broken" |
| `seen` or `told` | `guessed` | it stays as it is |
| `lived` | | it is not asked about: what happened has happened |

An answer to this that cannot be read changes no old line. On a full card (16 lines) the oldest guesses give their
place, and then there is no room. `what` lines come first, then the newest.

**On the owner's own card nothing is `told`**: what somebody takes the owner for is on that
somebody's card, as told by them.

`made_of` is the stretches gone through for the card, `rests_on` the entries a line comes from. The
journal is named `urn:threads:thread:<id>`.

## 3. Where it stands

A card is gone through up to the last `to` of this journal in the `made_of` of any of its versions;
the journal up to that of the owner's own card, which is written last. So:

- a run again over the same stretch asks nothing and changes nothing;
- stopped anywhere, the next run goes on from there. The subject in hand is asked about again, no other;
- a card written by hand, with no `made_of`, takes nothing back;
- the owner's card deleted, its journal is gone through from the beginning, but for what each card
  says of itself.

An act whose answer is not in yet, at the journal's very end, waits for the next run. What is
appended while a run goes does too.

## 4. What goes wrong

| What | Then | `reason` |
|---|---|---|
| memory answers `409` or `404` to a version: the card was changed or forgotten meanwhile | it is read and thought over again as it is now, 3 times in all; then the run stops | `card_changing` |
| an answer with no list in it | asked again, 3 times in all; then the subject is passed over for this stretch and told in `passed_over`. Its lines there are not come back to | |
| 3 subjects in a row so, or none yet readable when all were asked | the run stops, the stretch stays open | `model_unreadable` |
| `429`, a quota | waited for: 10 s, 20, 40, then a minute each, or longer when the door says so, by `Retry-After` or in words ("try again in 19 s"); up to `CONSOLIDATION_PATIENCE` a question. A wait that would go over it is not begun: a day's quota ends the run at once where the door says when it is back, else within that time | `model_busy` |
| no answer, a `5xx` | waited for, 2 s and 8 s, 3 requests in all | `model_silent` |
| any other `4xx` of the model's door | the run stops at once | `model_refused` |
| the next request might go over the budget | it is not made | `budget` |
| threads or memory do not answer, 4 times; or refuse | the run stops | `neighbour_silent`, `neighbour_refused` |
| `DELETE`, or the process ends | the run stops | `asked` |

Every request counts as a call, answered or not, but for a `429`. Tokens are the door's `usage`, or a quarter of the
bytes when it gives none. A question is at most some 14000 characters of journal, a longer day taking
several; an answer, 4000 tokens.

## 5. Config

| Variable | Meaning | Default |
|---|---|---|
| `THREADS_URL`, `MEMORY_URL` | its neighbours | `http://threads:8085`, `http://memory:8101` |
| `MODEL_URL`, `MODEL`, `MODEL_KEY` | the door, when a call brings none | `http://litellm:4000/v1`, none, none |
| `CONSOLIDATION_CALLS`, `CONSOLIDATION_TOKENS` | the most one run may spend | `100`, `500000` |
| `CONSOLIDATION_MODEL_TIMEOUT` | one answer at most | `120s` |
| `CONSOLIDATION_PATIENCE` | how long one question waits for a quota at most | `5m` |
| `CONSOLIDATION_SENSES` | the senses of §2.1's marks | `sight,hearing` |
| `CONSOLIDATION_MAX_RUNS` | at once, an owner each | `4` |
| `PORT` | | `8080` |

A malformed value stops the start.

## 6. Boundaries

- No authorisation: whoever reaches it may have any memory rewritten, and any door asked. The network
  in front of it decides who does.
- The model's door is shown what the owner lived. The log and the state have counts only, no words.
- One process an owner: two at once do no harm, memory's `after` seeing to it, and ask twice.
- After a restart nothing goes on by itself: whoever began a run begins it again.
- It writes no journal, and deletes nothing in memory.
