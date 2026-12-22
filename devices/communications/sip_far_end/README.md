# devices/communications/sip_far_end

A SIP far end replayed from a recorded call. Given one leg of a call as a pcap —
the leg between the caller's side and the far end, its SIP and its RTP — it
answers every INVITE as that far end did: its 18x responses with or without SDP,
its early media, its answer or its final code, its BYE, each at the recorded
time, and its audio sent back byte for byte. So a caller (a phone, a bench, a
router) can be tested end to end on calls that really happened.

It runs two ways: with `RECORD`, one leg fixed at start and replayed to every
call; without, resident, told through MCP before each call which leg to play
(see [Resident](#resident)), so a bench replays many recorded calls through one
instance.

It does not hear the caller. Whatever the recorded far end did because of what
it heard (an IVR that waited for a key, a person who answered a question) is
replayed at the recorded times regardless.

## How

The SIP side is [SIPp](https://github.com/SIPp/sipp) — a separate program,
Ubuntu's `sip-tester` package installed in the image (GPL-2.0; none of its code
is in this unit). The unit is what SIPp has not: a generator from a recorded
leg to a SIPp UAS scenario and a pcap of the far end's audio for SIPp's
`play_pcap_audio`, and a container that runs SIPp with them.

```
far_end generate -record leg.pcap -out dir     # dir/scenario.xml, dir/far_end.pcap, dir/record.json
far_end serve                                  # with RECORD: generate from it, run SIPp on SIP_PORT
                                               # without: resident, MCP on PORT, a leg loaded per call
far_end load -pcap /rec/leg.pcap               # ask a resident far end (-mcp URL) to load a leg
far_end probe -record leg.pcap -to host:5060   # call it as the record's caller did; compare
far_end fixture -kind early_answer -out x.pcap # a synthetic leg (early_answer, codec_at_answer,
                                               # refused_503, cancelled, moved, moved_codec, far_moved)
```

`record.json` is what was read from the leg: the responses with their times and
each one's own SDP (`media`: `formats`, `attrs`),
the final code or the caller's CANCEL, who hung up and when, what the answer offers (`media`),
when its audio began and how many packets it sent, and each move of the
call's media (`media_moves`: `at_ms`, the re-INVITE's time; `by`, `caller` or
`far_end`, who sent it; `to`, the caller's media address after it; and
`formats`, those of the 2xx answer to it, when the answer carried an SDP). Times are milliseconds since the INVITE was
captured.

## What is read from the leg

- **The call** is the first INVITE outside a dialog; when the caller sent it
  again after a challenge (a higher CSeq, same Call-ID), the last one. Its
  sender is the caller's side, its receiver the far end.
- **The far end's responses** to that INVITE: every 101–199 in order, each with
  or without SDP (a 180 with SDP is early media as much as a 183), and the
  first final response with its phrase and its `Reason` header. `100 Trying` is
  not replayed from the record: the simulator sends its own at once, so a
  caller never retransmits into the recorded silence.
- **The caller's CANCEL**: a final response after it (the `487`) answers the
  CANCEL and is not replayed as the far end's own.
- **The hangup**: the first BYE after a 2xx, and whose it was.
- **The media moves**: each re-INVITE with an SDP, from either side, and its
  2xx — an offer/answer exchange after the call's own. The caller's media
  often moves in one: to a new port in its own re-INVITE, or in its 2xx answer
  to the far end's; often with a new codec. Each side's re-INVITEs are told
  apart by their own CSeq. The re-INVITE is not replayed; the audio after it
  is.
- **The audio**: every RTP packet sent, by anyone but the caller, to any media
  address the caller's side named in an SDP of the call — its INVITE, its
  re-INVITEs, its answers to the far end's re-INVITEs (without an SDP in the
  INVITE, the RTP from the addresses in any of the far end's SDPs). RTCP is
  left out. Several SSRCs (early media, the answered stream, the stream after
  a move) stay one timeline, in time order, played to the caller's one media
  address; packets the far end still sent to the old port after a move are
  in it too. Packets go out as recorded, payload type and bytes: nothing is
  transcoded, and a packet of a payload type no SDP named is played as it
  came.
- **The codec** of each response is its own SDP's — payload types, `rtpmap`,
  `fmtp` and `ptime`: a far end whose 183 says PCMA and whose 200 says PCMU is
  replayed so, the `o=` version one up where the SDP changes. An answer without
  an SDP takes the last one sent before it. The media address is always the
  simulator's. The answer's SDP, and only it, then adds every payload type that first appears in
  the answer of a later exchange (the far end's 2xx to the caller's
  re-INVITE, or the caller's 2xx to the far end's), with its `rtpmap` and
  `fmtp` from the answer, or else from the offer. So a far end that went from
  PCMU to PCMA after a move is offered as `0 8`, and the PCMA after the move is
  a codec the caller was told of; a codec only offered and not answered (G.729
  offered by the far end, refused by the caller) is not added. A payload type
  number a later answer uses for another codec keeps its first meaning. G.711, G.729
  or any other is replayed as it was sent; a caller that did not offer that
  codec gets it anyway.

Readable: classic pcap (micro- or nanosecond, either byte order), Ethernet
(VLAN tags too), Linux cooked capture or raw IP; UDP over IPv4, fragments put
back together. Not read: pcapng, IPv6, SIP over TCP or TLS.

## The scenario

A timeline from the INVITE: each recorded step (a response, the start of the
audio, the final response, the far end's BYE) after a wait that is a `recv`
with a timeout, so the caller can cut in at any moment:

- before the final response, a CANCEL is answered `200` and the INVITE `487`;
- after the answer, the caller's BYE is answered `200`;
- with neither, the next recorded step is played when its time comes.

After the last recorded step it waits for the caller: for a CANCEL when the
record was cancelled while ringing, for a BYE when the caller hung up an
answered call. A refused call ends with the recorded code after its ACK.

Times drift by the few milliseconds each step takes to send, so a long call
with many steps arrives a little late at its end: 26 ms over seven steps and
33 s is the worst seen on real legs.

Not replayed: re-INVITEs and UPDATEs themselves (the count is in
`record.json`; to SIPp a caller's re-INVITE is an unexpected message, and it
aborts the call). The audio after a re-INVITE with an SDP, from either side,
is played, to the caller's first media address; after an UPDATE with SDP, or
a re-INVITE without one (its offer in the 2xx, its answer in the ACK), the
audio sent to a new address is not. Nor are reliable
provisional responses (100rel/PRACK), forking (several To tags), anything
after the caller cut in, and the far end's DTMF other than what is in its RTP.

## Resident

Without `RECORD`, `far_end serve` listens for MCP on `PORT` (8080; `tools/call`
over streamable HTTP, `GET /health` beside it) and nothing answers SIP until a
leg is loaded. Its one tool, `load` (`far_end.load` behind a hub):

- **in**: exactly one of `pcap`, the leg's path inside the far end (a mounted
  volume), and `url`, an http(s) URL it GETs (artifact_store's read URL is
  one; at most 1 GiB).
- **out**: what was read from the leg, `record.json` as above. It returns once
  SIPp listens with the leg's scenario, so the INVITE may follow at once.
- **refusals**: a tool error whose text starts with its code: `busy` (a call
  is playing), `bad_source` (not exactly one of `pcap` and `url`, or it cannot
  be read), `bad_record` (not a call leg this unit reads), `not_started`
  (SIPp did not come up).

One call per load, one at a time:

- the leg is played to the next INVITE, and SIPp exits after that call; until
  the next load nothing listens on the SIP port (an INVITE then gets an ICMP
  port unreachable);
- a leg loaded before the previous one was called replaces it;
- a load while a call plays is refused `busy`; load again once it ended — when
  its caller has seen it end;
- a second INVITE while a call plays gets no answer at all: SIPp takes one
  call per load and drops what it cannot place. Not a 486: an answer of
  its own would need a SIP front of this unit's in front of SIPp.

Each load gets a directory of its own under `WORK_DIR`; the previous one is
removed with the next load.

## The audio

`far_end.pcap` holds the far end's RTP packets as captured, at their captured
spacing, on documentation addresses (RFC 5737): SIPp sends each payload,
header and all, from its media port to the media address in the caller's SDP.
The RTP comes from the port the SDP names (symmetric RTP). The play begins at
the recorded time of the first packet.

When the recorded caller's media moved in a re-INVITE exchange, what the far
end sent before and after the move is one pcap, in time order, played to the
one media address the replayed caller's INVITE named; its payload types change
where the recorded far end's did, among those offered (see the codec above).

## Running

```
docker build -t sip-far-end .
docker run --rm -p 5060:5060/udp -p 6000-6199:6000-6199/udp \
  -v /path/to/leg.pcap:/rec/leg.pcap:ro -e RECORD=/rec/leg.pcap \
  -e SIP_ADVERTISE_ADDR=<the address callers reach> sip-far-end
```

With `RECORD`, one instance replays one record, to every call that comes in,
several at once. Resident, leave `RECORD` out, publish 8080 to whoever runs the
calls, and mount the legs (or give URLs):

```
docker run --rm -p 8080:8080 -p 5060:5060/udp -p 6000-6199:6000-6199/udp \
  -v /path/to/legs:/rec:ro -e SIP_ADVERTISE_ADDR=<the address callers reach> sip-far-end
far_end load -mcp http://<far end>:8080/ -pcap /rec/leg.pcap
```

Config is in `unit.yaml`. A recorded leg holds real numbers, addresses and
voices: it stays out of this repository; checks and the showcase use
`far_end fixture`.

## Checks

`check.sh`: build, vet, gofmt, the manifest, lint, the unit tests (reading the
synthetic legs, the scenario's steps and jumps, the audio pcap, the comparison),
and, with docker, a replay: the image runs SIPp on each synthetic leg (a
caller's media move with a codec switch among them, one by each side, the far
end's shaped like the real legs that move) and
`far_end probe`, in the same container, calls it as the leg's caller did. It
passes when the same responses come in the same order, each within 200 ms of
the record and with the codecs its SDP had, the far end hangs up within 200 ms, and at least 90% of the
recorded audio packets arrive with their payload byte for byte. Then the
resident replay: one container without `RECORD` loads each synthetic leg
through MCP and the probe calls it, three legs one after the other, and a load
during the first call is refused `busy`. The unit tests drive the player with a
stand-in for SIPp: replacing a leg not yet called, `busy`, fetching by URL, the
refusals.

`showcase/`: one resident far end; before each call the demo loads its leg
through `far_end.load`, and a `sip_phone` dials it — early media then answer
then the far end's BYE, then a call whose 183 names PCMA and whose 200
PCMU, which the phone must report so, then a 503 at once — and passes the first call's audio
through `listen` to `hearing`, which hears the ringback in the early media and
the answered tone's level. `demo.sh` holds the first and the last to their records within
200 ms.

```
cd showcase && docker compose up --build --abort-on-container-exit --exit-code-from demo
```
