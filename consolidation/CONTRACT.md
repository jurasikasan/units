# consolidation — contract

What sleep does to memory. By command, it goes through what an owner lived since it last did, and
writes anew the cards of whom, what and where the owner met, and of the owner itself. It runs
without whoever plays the owner.

```
 threads ──the journal──▶ one subject at a time ──lines, numbered──▶ a model
                                    │                                  │ statements, and the lines they rest on
 memory ◀──a version a subject── how each was learned, derived ◀──────┘
```

It keeps nothing of its own: the progress is on the cards (§3). It does not forget or dream.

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
| `voice` | who speaks, in English words, up to 200 characters: `a woman`. Without it the model is to see it from the owner's own words | |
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

`GET` tells how the owner's last run goes or went; `DELETE` stops it, waits for that, and tells the
same. `404` when there was none since this process began.

### 1.2 The state

| Field | Meaning |
|---|---|
| `state` | `going`, `done`, `stopped` |
| `reason`, `error` | why it stopped (§4) |
| `from`, `to`, `through` | entries of the thread: the first to go through, the last there was at the beginning, and the one up to which all is gone through. `from` over `to`: nothing was lived since |
| `model`, `budget`, `spent` | `{calls, tokens}` |
| `reasoning_tokens` | of those spent, the model's thoughts, when its door tells them apart |
| `waited_seconds` | how long it has waited for the model's door, in all |
| `cards_made`, `cards_changed`, `cards_unchanged` | versions written, by what they brought |
| `lines` | `written`, `replaced`, and what the model wrote that was not taken: `malformed`, `unfounded` (named no line), `repeated`, `told_of_self` (§2.3), `unfelt` (§2.2), `passing`, `no_room`; `of_the_day`, taken as `lived`. Of old lines (§2.3): `past`, said as past; `outranked` and `held`, were to give place to one less sure, or to one that may not end them, and did not; `guesses_gone`, `plans_gone`, gave it for want of room |
| `passed_over` | `{source, from, to, again}`: nothing readable was had of this stretch (§4); `again`, the next run comes back to it |
| `unreadable` | such answers, by what they were: `cut` at the limit of their length, `empty`, `no_list`, `other` than was asked for |
| `salvaged` | answers cut short, of which the whole statements were taken |
| `owner`, `thread`, `started_at`, `ended_at` | |

`GET /health`: `{status, version, going}`.

## 2. What it writes

### 2.1 Of whom

Of every `source` perceived in the stretch, as [the brain](../brain/CONTRACT.md) writes it beside a
percept (§2.4 there); of whoever has a card and was spoken of by name; and of the owner. Not of an
RTP SSRC, which names another tomorrow.

**A place and its parts are one.** `urn:space:<place>:<part>:`, a door, a counter, a hum, can be taken
nowhere, and goes to the card of `urn:space:<place>:`, unless the part has a card already.

**Names** are known across scripts: `bruno` in "Бруно". One that two bear, or the owner too, names
neither: each then has the lines perceived of itself, and those around them. A place is named only by
what somebody says.

**Marks.** A new card gets the source under `sight` and `hearing` both, and under any other channel it
was perceived on (`proprioception`, for a thing held), so that
[recollection](../senses/recollection/CONTRACT.md) finds it by each; a place perceived by its parts
alone, theirs too. A card that lacks some is given them. The owner's has
`{"sense": "self", "value": "<owner>"}`. Sources that lead to one card are thought over as one.

**Name.** A new card is named by the last segment of its source, the owner's by `name`. A name that
is there is kept, and so is a `feeling`: it writes none.

A subject of whom nothing was worth keeping gets a version all the same: it says how far that
subject is gone through.

### 2.2 How it was learned

The model is asked about one subject, with its card's lines and the journal's where it occurs, and
names for each statement the lines it rests on. From those, not from the model:

| It rests on | `by` |
|---|---|
| somebody's words, whatever else | `told`, `teller` the source who said most of them, of two the later |
| else the owner's own words or thoughts, whatever else | `guessed`: that one said so does not make it so |
| else percepts and acts | `seen`; `guessed` for `toward_me` and `expect` |

`rests_on` is the entries named, the sources of an old line named among them. A statement that rests
on nothing is not written. What a place sounds like is `seen`: a hum comes to the ear as words, and only
its source, `urn:space:…`, tells it from speech. What an act answered is `seen` too, a
message read off a phone among it.

**What the owner felt** is written only when it rests on the owner's own word, as `lived`, `guessed`. One
the model passes off as something else is not told apart.

What recollection brought is left out of the journal as it is read.

### 2.3 What stays

An old line stays as it is, sources and all, unless a new one is put in its place that is at least as
sure: `seen`, then `told`, then `guessed`. When a card with old lines gets new ones, the model is asked
once more, which of the old are no longer so:

| The old line | Ended by | Then |
|---|---|---|
| any | one at least as sure | it gives its place |
| `seen` | `told` | it stays `seen`, its sources too, and is said as past: "was broken" |
| `seen` or `told` | `guessed` | it stays as it is |
| `lived` | one that rests on it too, and so says both | it gives its place; it is not asked about |
| `toward_me` | a `toward_me` that rests on it too and keeps a word of it | it gives its place. By any other it stays, one `told` said as past |

**Who or what it is**, a `what` line, gives its place only to a `what` that keeps some word of it (names
apart). By any other `what` it is said as past; a line of another kind does not end it. On the owner's
own card it is not asked about, and a new one has to keep half its words. There it is what will be so
tomorrow: 6 at most, 2 of them new in a stretch, and the rest is written as `lived`.

**A mention.** What rests only on somebody else's words of a person, or on the owner's while that person
was not there, ends nothing but a `what`. Of a person not there at all it brings no guesses, no
`toward_me`, no `expect`.

**What is over.** The model may end a line of `expect` with nothing in its place, naming what shows it;
and so a guessed `what` of this same stretch, which somebody put right.

An answer that cannot be read changes no old line. Of `expect` a card keeps 4, or all those just
written: the oldest give their place, the guessed first; of `toward_me` 4, the first and the latest staying. On a full card (16 lines) the oldest guesses
do, `toward_me` and then `what` the last and the owner's never; then there is no room. `what` lines come first, then the newest.

**On the owner's own card nothing is `told`**: what somebody takes it for is on that one's card.

`made_of` is the stretches gone through for the card, `rests_on` the entries a line comes from. The
journal is named `urn:threads:thread:<id>`.

## 3. Where it stands

A card is gone through up to the last `to` of this journal in the `made_of` of any of its versions;
the journal up to that of the owner's own card, which is written last. So:

- a run again over the same stretch changes nothing, and asks only of what was unread;
- stopped anywhere, the next run goes on from there;
- a card written by hand, with no `made_of`, takes nothing back;
- the owner's card deleted, its journal is gone through from the beginning, but for what each card
  says of itself.

What was left unread (§4) stands there too, its journal called `urn:threads:thread:<id>#unread`, until
it is read or passed over for good.

An act with no answer yet, at the journal's very end, waits for the next run, as does what is appended
while a run goes.

## 4. What goes wrong

| What | Then | `reason` |
|---|---|---|
| memory answers `409` or `404` to a version: the card was changed or forgotten meanwhile | it is read and thought over again as it is now, 3 times in all; then the run stops | `card_changing` |
| an answer cut short | its whole statements are taken | |
| an answer with none | asked again, 3 times in all, once if it was cut; then in pieces of some 3500 characters, each twice. A piece still unread is left, and told in `passed_over`. The next run begins with it, and passes it over for good if it is unread again while others are read | |
| 15 unreadable in a row, or none yet readable when all were asked | the run stops, the stretch stays open | `model_unreadable` |
| `429`, a quota | waited for: 10 s, 20, 40, then a minute each, or as long as the door says, by `Retry-After` or in words ("try again in 19 s"); up to `CONSOLIDATION_PATIENCE` a question. A longer wait is not begun | `model_busy` |
| no answer, a `5xx` | waited for, 2 s and 8 s, 3 requests in all | `model_silent` |
| any other `4xx` of the model's door | the run stops at once | `model_refused` |
| the budget has no room for the question and twice the usual answer (4000 tokens before the first) | it is not made; an answer cut for want of budget is not unreadable | `budget` |
| threads or memory do not answer, 4 times; or refuse | the run stops | `neighbour_silent`, `neighbour_refused` |
| `DELETE`, or the process ends | the run stops | `asked` |

Every request counts as a call, answered or not, but for a `429`. Tokens are the door's `usage`, or a quarter of the
bytes when it gives none. A question is at most some 14000 characters of journal, a longer day taking
several; an answer, `CONSOLIDATION_ANSWER`.

## 5. Config

| Variable | Meaning | Default |
|---|---|---|
| `THREADS_URL`, `MEMORY_URL` | its neighbours | `http://threads:8085`, `http://memory:8101` |
| `MODEL_URL`, `MODEL`, `MODEL_KEY` | the door, when a call brings none | `http://litellm:4000/v1`, none, none |
| `CONSOLIDATION_CALLS`, `CONSOLIDATION_TOKENS` | the most one run may spend | `100`, `500000` |
| `CONSOLIDATION_ANSWER` | tokens of one answer at most, the model's thoughts before it among them; 1000 or more, and no more than the door allows | `16000` |
| `CONSOLIDATION_MODEL_TIMEOUT` | one answer at most | `5m` |
| `CONSOLIDATION_PATIENCE` | how long one question waits for a quota at most | `5m` |
| `CONSOLIDATION_SENSES` | the senses of §2.1's marks | `sight,hearing` |
| `CONSOLIDATION_MAX_RUNS` | at once, an owner each | `4` |
| `PORT` | | `8080` |

A malformed value stops the start.

## 6. Boundaries

- No authorisation: whoever reaches it may have any memory rewritten, and any door asked. The network
  in front of it decides who does.
- The model's door is shown what the owner lived. The log and the state have counts only, no words.
- One process an owner: two at once do no harm, and ask twice.
- It writes no journal and deletes nothing.
