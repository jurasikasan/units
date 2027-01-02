# units

Self-sufficient services and libraries that are useful on their own and can be
assembled into applications: an LLM router, speech in and out, a phone line,
auth, a task board, a file store. Each unit lives in its own directory with its
own `go.mod`, and its own check script.

| unit | what it is |
|---|---|
| [`shared`](shared/) | small Go helpers the units have in common: HTTP, Redis, ops alerts, a fallback loop |
| [`notifier`](notifier/) | operational failures from a Redis stream to a Telegram chat, to mail, or both; repeats folded, a recovery always told |
| [`gate`](gate/) | the door in front of applications: Authelia's login page and nginx `auth_request`; an admin adds and removes accounts and keys, by command or from an application's own page; programs hold API keys, or short-lived tokens through `gate-token`; the application behind sees only `X-Principal-Id` |
| [`auth_service`](auth_service/) | login and sessions behind nginx `auth_request`; applications see only a principal id |
| [`subjects`](subjects/) | who exists: identities with a permanent nick, a type and free-form preferences, on their own Postgres |
| [`threads`](threads/) | what happened where: threads as append-only journals of entries — ActivityStreams kinds, typed content blocks, no roles — on their own Postgres; each append announced on its Redis stream |
| [`memory`](memory/) | what a subject knows by experience: a card for each somebody, something or somewhere it knows, itself among them, found by the marks its senses tell it by; each memory its owner's alone, on their own Postgres |
| [`consolidation`](consolidation/) | what sleep does to memory: by command, a subject's journal since the last time is gone through with a model, one somebody, something or somewhere at a time, and becomes their cards in memory and its own; the model names the journal's lines, and what was seen, told and by whom is derived from them; keeps nothing, and stopped anywhere goes on from there |
| [`artifact_store`](artifact_store/) | named files in spaces: put, get, list, delete, read by sha256; identical bytes kept once, expiry per space; names in its own Postgres, bytes in any S3 (SeaweedFS in checks and showcases) |
| [`task_board`](task_board/) | tasks and their flow: per-project handles, statuses with the moves allowed between them, assignees by nick, dependencies and subtasks, on their own Postgres; every move published as an event. An agent connects from [AGENTS.md](task_board/AGENTS.md) |
| [`job_runner`](job_runner/) | an isolated machine for agents: files in, a script runs under gVisor with no network unless asked, files out; answered when it ends, looked at with `peek` while it runs. An agent sets it up from [AGENTS.md](job_runner/AGENTS.md) |
| [`engines`](engines/) | speech engines behind OpenAI's audio API: piper, silero, voxcpm, zonos3 (TTS), whisper (STT); [`tts/silent`](engines/tts/silent/), a voice that makes no sound and takes as long as one, for a phrase nobody listens to; [`tts/cache`](engines/tts/cache/), a lazy cache in front of any TTS door, so a phrase said again is not made again, nginx's own proxy_cache; [`vad/silero`](engines/vad/silero/), speech detection per 32 ms window; [`voice/sherpa`](engines/voice/sherpa/), a speaker embedding of a clip; [`sound/sherpa`](engines/sound/sherpa/), the sound classes in a clip; [`text/tei`](engines/text/tei/), a text's embedding behind OpenAI's Embeddings API; and pictures behind OpenAI's Images API: [`images/diffusers`](engines/images/diffusers/) on our own GPU, offline, and [`images/cloudflare`](engines/images/cloudflare/) drawn at Cloudflare |
| [`senses/hearing`](senses/hearing/) | takes a sound stream in as RTP, finds the utterances, has them transcribed, reports them as MRCP recognizer events; on request also keys, call-progress tones, silence and level, RTP quality, a speaker embedding per utterance, and the kinds of sound heard (music, a dog, a beep) in spans |
| [`senses/sight`](senses/sight/) | takes RTP video (H.264, decoded through ffmpeg) and already-worded observations (SenML) in, notices a change in the scene, keeps the changed and described frames in artifact_store, has them put into words through a vision model, reports it in MRCP's recognizer shape with the stream's own times |
| [`senses/recollection`](senses/recollection/) | the sense that perceives inwardly: follows what a character's other senses tell, asks memory by the marks they tell it by, and tells what comes to mind as a percept like theirs, on meeting and not at each word, each thing with how it was learned |
| [`senses/proprioception`](senses/proprioception/) | the sense a body has of itself: told by its body how it is, says in words what is so now (what it is seen doing, what its hands hold) and what somebody else did to it (a thing put into a hand, taken away) |
| [`brain`](brain/) | the first brain, a minimal multiplexer of the senses: their recognitions in off the streams, gated and buffered per channel by perception time, one thought at a time through an OpenAI chat door with the frames as pictures; the thought to its log and, with what it perceived, to its thread in threads; with a body, what its senses say is so now last in every request, one act per thought through the body's MCP tools, turn by turn, several in a row within a bound when set to; one process carries many, made through `PUT /brains/{name}`, each one's policy (who answers a thought) changed on its own |
| [`body`](body/) | a body, one subject: a socket between the world and a head. Has organs — an ear, an eye, a mouth — that everything passes through: the ear and the eye relay RTP and ready signals to its own hearing and sight sessions, the mouth sends what speaking says to whatever space pairs it with, in sound, in words, or both (`GET /body`, with its appearance: content parts, words and pictures); republishes its own perception, and only its own, onto its stream, served over HTTP as server-sent events; has hands, how much fits being its own and what they hold asked of space, and the tools of a held thing; has a state beside its looks, what it is doing now in words; offers its acts — `speak_aloud`, `pick_up`, `drop`, `give`, `go`, `set_state`, `skip_turn` — as MCP tools to whoever drives it; one process carries many, made through `PUT /bodies/{name}`, each under `/bodies/{name}/` |
| [`space`](space/) | where bodies are, and what they perceive by it: locations with their sources (hearing, sight; OpenAI content parts) and exits to one another on its own Postgres, occupants put in them through its API and each move told on its stream; every mouth paired with every other ear in a location, in sound or in words beside it, what is there sent to each perceiving organ as SenML — on coming in, on a body made anew, on a sense attached, on a `look_around` — read off the bodies' own streams; things (an MCP Registry `server.json`, optional) lying in a location and seen there, or on somebody, moved when a body asks, and a holder's body answered what it holds; where one who left the world was, remembered; `go` through an exit answered; what a body is doing shown to the others there, once when it changes and on a look around |
| [`seat`](seat/) | the policy seat: an OpenAI chat completions door answered by whoever sits in the seat the model names — a person on a page (SSE of turns, `POST` an answer) or Claude over MCP (`await_turn`, `answer`) — each turn held until answered or given up, answered as a model would |
| [`abilities/speaking`](abilities/speaking/) | speaking: text in through MCP, audio out as RTP through a TTS engine, MRCP synthesizer events saying what was spoken |
| [`tools/images`](tools/images/) | a tool that draws, the first of the tools agents call: one MCP tool, `draw`, a prompt in, a picture and a line of words out, from any OpenAI Images endpoint; the picture is the tool's |
| [`tools/web`](tools/web/) | a tool that looks at the web: two MCP tools, `search` (Brave's Search API; with no key, said not configured) and `fetch` (a public page's words, HTML as markdown), fetching from a process on an egress-only network that refuses every address that is not public |
| [`devices/communications/sip_phone`](devices/communications/sip_phone/) | a telephone line over SIP: places and takes calls, carries the call's audio both ways as RTP, presses keys (RFC 4733 or in-band DTMF), reports what happened |
| [`devices/communications/sip_far_end`](devices/communications/sip_far_end/) | a SIP far end replayed from a recorded call leg: answers every INVITE as the record's far end did — 18x with or without SDP, early media, the answer or the final code, its BYE — at the recorded times, its audio sent back byte for byte; SIPp runs the scenario the unit generates from the leg's pcap; one leg fixed at start, or resident with a leg loaded through MCP before each call |
| [`devices/communications/sip_capture`](devices/communications/sip_capture/) | a sidecar in a sip_phone's network namespace: every call it makes or takes kept as one classic pcap (SIP and RTP both ways, cut by Call-ID and SDP) in artifact_store, an event with its URL, sha256 and SIP Call-ID; what sip_far_end replays as a recorded leg |
| [`devices/communications/web_audio_call`](devices/communications/web_audio_call/) | a line to a browser over WebRTC: the same buttons and audio rules as sip_phone, another medium |
| [`devices/recorder`](devices/recorder/) | a call recorder: RTP of each leg on a UDP port of its own (PCMU, PCMA, L16 48 kHz), the legs on one timeline, a WAV per leg and their mix into artifact_store, MRCP recorder events; relays each leg on byte for byte, so it stands in a line with one destination |
| [`devices/phone`](devices/phone/) | a host of phones a body can hold, each a Matrix account (the host an appservice) with a messenger: `glance`, `read`, `send`, groups, edit, delete, `power` on, silent or off over MCP; its screen, `screen://`, pushed while on; its chats are the account's, not the holder's |

More units arrive one at a time, each checked and given a showcase before it
lands here.

## Contracts and manifests

- [`contracts/events.md`](contracts/events.md): how a unit publishes events, as
  CloudEvents on a Redis stream.
- [`contracts/README.md`](contracts/README.md): how a unit's `CONTRACT.md` is
  written: how it works now, for who uses it, small enough to be read whole.
  `scripts/check_contract.py` holds them to it.
- A unit that is a service carries a `unit.yaml`: what it provides (tools,
  events, HTTP calls), what it consumes, its config. `scripts/check_unit.py` holds
  each manifest to its unit's code and to the manifests of the units it
  consumes; each such unit's `check.sh` runs it.

## Working on one unit

`scripts/open_unit.sh <unit>` opens a worktree with that unit, what is everybody's
and the contracts of the units it consumes; the other units' code is not in it.
The hooks (`git config core.hooksPath scripts/hooks`) refuse a commit that changes
the code of several units without saying why.

## License

Apache-2.0, see [LICENSE](LICENSE).
