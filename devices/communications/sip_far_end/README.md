# devices/communications/sip_far_end

A SIP far end replayed from a recorded call. Given one leg of a call as a pcap —
the leg between the caller's side and the far end, its SIP and its RTP — it
answers every INVITE as that far end did: its 18x responses with or without SDP,
its early media, its answer or its final code, its BYE, each at the recorded
time, and its audio sent back byte for byte. So a caller (a phone, a bench, a
router) can be tested end to end on calls that really happened.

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
far_end serve                                  # generate from RECORD, run SIPp on SIP_PORT
far_end probe -record leg.pcap -to host:5060   # call it as the record's caller did; compare
far_end fixture -kind early_answer -out x.pcap # a synthetic leg (early_answer, refused_503, cancelled)
```

`record.json` is what was read from the leg: the responses with their times,
the final code or the caller's CANCEL, who hung up and when, the far end's codec,
when its audio began and how many packets it sent. Times are milliseconds since
the INVITE was captured.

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
- **The audio**: every RTP packet sent to the media address of the caller's SDP
  by anyone but the caller (without an SDP in the INVITE, the RTP from the far
  end's SDP address). RTCP is left out. Several SSRCs (early media, then the
  answered stream) stay one timeline.
- **The codec** offered back is the far end's first SDP: its payload types,
  `rtpmap`, `fmtp` and `ptime`. G.711, G.729 or any other is replayed as it was
  sent; a caller that did not offer that codec gets it anyway.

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

Not replayed: re-INVITEs and UPDATEs (the count is in `record.json`; to
SIPp a caller's re-INVITE is an unexpected message, and it aborts the call), reliable
provisional responses (100rel/PRACK), forking (several To tags), anything
after the caller cut in, and the far end's DTMF other than what is in its RTP.

## The audio

`far_end.pcap` holds the far end's RTP packets as captured, at their captured
spacing, on documentation addresses (RFC 5737): SIPp sends each payload,
header and all, from its media port to the media address in the caller's SDP.
The RTP comes from the port the SDP names (symmetric RTP). The play begins at
the recorded time of the first packet.

## Running

```
docker build -t sip-far-end .
docker run --rm -p 5060:5060/udp -p 6000-6199:6000-6199/udp \
  -v /path/to/leg.pcap:/rec/leg.pcap:ro -e RECORD=/rec/leg.pcap \
  -e SIP_ADVERTISE_ADDR=<the address callers reach> sip-far-end
```

One instance replays one record, to every call that comes in, several at once.
Config is in `unit.yaml`. A recorded leg holds real numbers, addresses and
voices: it stays out of this repository; checks and the showcase use
`far_end fixture`.

## Checks

`check.sh`: build, vet, gofmt, the manifest, lint, the unit tests (reading the
synthetic legs, the scenario's steps and jumps, the audio pcap, the comparison),
and, with docker, a replay: the image runs SIPp on each synthetic leg and
`far_end probe`, in the same container, calls it as the leg's caller did. It
passes when the same responses come in the same order, each within 200 ms of
the record, the far end hangs up within 200 ms, and at least 90% of the
recorded audio packets arrive with their payload byte for byte.

`showcase/`: a `sip_phone` dials two replayed far ends — early media then
answer then the far end's BYE, and a 503 at once — and passes the first call's
audio through `listen` to `hearing`, which hears the ringback in the early
media and the answered tone's level. `demo.sh` holds both calls to their
records within 200 ms.

```
cd showcase && docker compose up --build --abort-on-container-exit --exit-code-from demo
```
