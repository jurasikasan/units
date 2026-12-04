# sip_capture

A sidecar beside a `sip_phone` that keeps every call as one classic pcap (SIP and RTP
both ways) in artifact_store and says so on `capture_events`. What it promises is
[CONTRACT.md](CONTRACT.md). This file is for working inside it.

- `internal/sniff` — the raw `AF_PACKET` socket (`golang.org/x/sys/unix`) and the
  classic BPF filter that keeps only the phone's SIP port and RTP range in the kernel.
  It is Linux only and needs `CAP_NET_RAW`.
- `internal/cut` — sorts frames into calls, by Call-ID and by the media addresses in the
  SDP, and hands each call out once it is over. It is pure, and the tests use
  synthetic frames.
- `internal/pcap` — the classic pcap writer, about 40 lines.
- `internal/store` — the `PUT` to artifact_store, the name, and the sha256 check.
- `cmd/capture` — the env, the loop, the event, and `/health`.
- `showcase/` — the compose. It holds a phone, a far end playing a synthetic leg, the
  capture in the phone's namespace, and artifact_store on Postgres and SeaweedFS.
  `demo.sh` dials and holds the event and the pcap to the call. `replay.sh` loads the
  pcap by its URL into a resident `sip_far_end` and probes it as the phone did.

In a compose, beside any phone:

```yaml
capture:
  image: <sip_capture image>
  network_mode: service:phone
  cap_add: [NET_RAW]
  environment:
    REDIS_ADDR: redis:6379
    ARTIFACT_URL: http://artifact_store:8094
```

```bash
bash check.sh
```

`check.sh` runs the showcase when docker is there. It builds four images: the capture,
sip_phone, sip_far_end and artifact_store.
