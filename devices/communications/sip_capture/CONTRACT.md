# sip_capture — contract

Status: probe, 2026-12-05 (UNIT-183).

## 1. What it is

A recorder of the wire beside one `sip_phone`. It runs in the phone's network namespace
(`network_mode: service:<phone>`), sees what the phone sends and receives, and keeps each
call as one classic pcap: the call's SIP and its RTP, both ways, as they were on the wire.
When the call is over, the pcap goes to `artifact_store` and an event says where.

The phone is not changed and does not know it is captured. A recording
(`devices/recorder`) keeps a call's sound. A capture keeps everything that goes with it:
18x timing, final codes, SDP, headers, loss, jitter, SSRC changes, payload types and
RFC 4733 events. A capture is also what `sip_far_end` replays (`RECORD`, or `load` by
URL), so every call a phone makes becomes a bench case.

### What it does not do

- It interprets nothing. It reads only what cutting by call needs: the Call-ID, the
  CSeq method, the status, From/To and the SDP's media addresses.
- It does not see calls the phone does not make or take, or the phone's `audio_in` and
  `listen` traffic.
- It captures UDP over IPv4 only. TCP or TLS SIP, SRTP and IPv6 are not captured.
- It does no live analysis.

## 2. Depends on

| What | Why |
|---|---|
| a `sip_phone`'s network namespace | `network_mode: service:<phone>` in compose |
| `CAP_NET_RAW` | a raw `AF_PACKET` socket; nothing else is needed, and no root inside the phone |
| `artifact_store` at `ARTIFACT_URL` | `PUT /v1/{CAPTURE_SPACE}/{name}` |
| Redis (`REDIS_ADDR`) | the stream `capture_events` |

| Variable | Default | Meaning |
|---|---|---|
| `ARTIFACT_URL` | required | artifact_store's base URL |
| `CAPTURE_SPACE` | `captures` | the store's space; how long a capture lives is the store's `RETENTION` for it |
| `SIP_LISTEN` | `0.0.0.0:5070` | the phone's own variable: its port is the SIP port captured |
| `RTP_PORT_MIN`, `RTP_PORT_MAX` | `42000`, `42199` | the phone's own variables: the RTP range captured |
| `CAPTURE_IFACE` | every interface but loopback | where to capture |
| `CAPTURE_LINGER` | `2s` | how long a call stays open after its end, for the ACK and late RTP |
| `CAPTURE_IDLE_TIMEOUT` | `90s` | a call nothing is seen of this long is stored as it stands (`cut: idle`) |
| `CAPTURE_MAX_MB` | `400` | frames of one call past this are left out (`truncated: true`); the store takes 512 MiB |
| `PORT` | `8081` | `GET /health` (`{"status":"ok","open_calls":n}`). This is not 8080, which the phone uses in the same namespace |

The SIP and RTP variables have the phone's names, so the phone's own values can be given
to both.

## 3. What a call is

- A call starts with an INVITE that has no To-tag. The INVITE may be sent or received:
  outbound and inbound calls are both captured. SIP on the port that starts no call
  (OPTIONS, REGISTER) is not kept.
- Every SIP message with that Call-ID belongs to the call.
- RTP and RTCP belong to it when they go to or from a media address in the call's SDP:
  - **The phone's own media is matched by port.** It is the port in the SDP the phone
    sent, plus the next one. The address the phone advertises may be one it is reached
    on rather than one it has.
  - **The far end's media is matched by address and port**, from the SDP it sent.
- A call ends at one of these:
  - the response to its BYE;
  - a final response of 300 or more to its INVITE before an answer (refused, busy or
    cancelled with 487).

  It is stored `CAPTURE_LINGER` after that. A call that never reaches its end is stored
  after `CAPTURE_IDLE_TIMEOUT` of silence, with `cut: idle`.
- IPv4 fragments are kept, and are put back together only to find which call they
  belong to.

## 4. The pcap

It is a classic pcap (libpcap format 2.4, magic `a1b2c3d4`, microsecond times) with
link type Ethernet. Each frame is as it was seen, in the order seen. The timestamps are
when the sidecar read them. This is the format `sip_far_end` reads. In artifact_store the
name is `<UTC start, 20061231T150405.000Z>-<Call-ID with every character outside
[A-Za-z0-9._-] made _>.pcap`, and the Content-Type is `application/vnd.tcpdump.pcap`.

## 5. Events

Stream `capture_events`, CloudEvents 1.0 in binary mode ([contracts/events.md](../../../contracts/events.md)),
source `/devices/communications/sip_capture`.

### `capture.call.stored`

One per call stored. `ce_subject` is the SIP Call-ID.

| Field | Meaning |
|---|---|
| `url` | `ARTIFACT_URL/v1/_sha256/<sha256>`: the bytes by their content, immutable while a name holds them. `far_end load` takes it as is |
| `space`, `name` | where in artifact_store |
| `sha256`, `bytes` | of the pcap, as the store confirmed |
| `packets` | frames in it |
| `sip_call_id` | the call's SIP Call-ID |
| `from`, `to` | the INVITE's From and To URIs (`sip:100@10.0.0.2`) |
| `started_at`, `ended_at` | RFC 3339, UTC. The start is the INVITE. The end is the call's end, or its last packet when cut idle |
| `cut` | `ended` or `idle` |
| `truncated` | `true` only when frames past `CAPTURE_MAX_MB` were left out |

A capture the store will not take (after five tries on 503) is logged and gets no event.

## 6. Tying a capture to the phone's call

`sip_phone` puts `sip_call_id` on every `phone.call.*` event (its CONTRACT §3, UNIT-185).
A reader joins `capture.call.stored.sip_call_id` with it to find which `call_id` a
capture is. No other key is needed. The capture knows nothing of the phone's `call_id`.

## 7. Licences

The unit uses the Go standard library, `golang.org/x/sys` and `golang.org/x/net` (BSD-3),
and `shared/` with go-redis (BSD-2) and google/uuid (BSD-3). It uses no libpcap, no cgo
and no GPL code. The pcap writer and the BPF filter are the unit's own.
