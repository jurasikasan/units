"""A browser stand-in: calls the line over WebRTC with a 440 Hz tone, has the
line send what it hears to this script, sends two voices back through audio_in
at once, and checks both ways; then calls again only to listen, through a quiet
room."""

import asyncio, fractions, json, math, socket, struct, urllib.request as u

import numpy as np
from aiortc import MediaStreamTrack, RTCPeerConnection, RTCSessionDescription
from aiortc.mediastreams import MediaStreamError
from av import AudioFrame

LINE = "http://line:8080"
QUIET = 5  # s: longer than the line's unattended timeout (compose.yaml)


def check(ok, what):
    if not ok:
        raise SystemExit("FAIL: " + what)
    print("ok:", what, flush=True)


class Tone(MediaStreamTrack):
    kind = "audio"

    def __init__(self):
        super().__init__()
        self.n = 0

    async def recv(self):
        await asyncio.sleep(0.02)
        t = (np.arange(960) + self.n * 960) / 48000
        pcm = (8000 * np.sin(2 * math.pi * 440 * t)).astype(np.int16)
        f = AudioFrame.from_ndarray(pcm.reshape(1, -1), format="s16", layout="mono")
        f.sample_rate, f.pts, f.time_base = 48000, self.n * 960, fractions.Fraction(1, 48000)
        self.n += 1
        return f


def tool(name, args):
    body = json.dumps({"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": name, "arguments": args}}).encode()
    return json.load(u.urlopen(u.Request(f"{LINE}/mcp", data=body, headers={
        "Content-Type": "application/json", "Accept": "application/json, text/event-stream"})))["result"]


def events():
    r = socket.create_connection(("redis", 6379)).makefile("rwb")
    args = [b"XRANGE", b"webrtc_line_events", b"-", b"+"]
    r.write(b"*%d\r\n" % len(args) + b"".join(b"$%d\r\n%s\r\n" % (len(a), a) for a in args)); r.flush()

    def read():
        line = r.readline().rstrip(b"\r\n"); k, rest = line[:1], line[1:]
        if k == b"*": return [read() for _ in range(int(rest))]
        if k == b"$": return r.read(int(rest) + 2)[:-2].decode()
        return rest.decode()
    return [dict(zip(f[::2], f[1::2])) for _, f in read()]


def of(call_id, what):
    return [json.loads(e["data"]) for e in events() if e["ce_type"] == "webrtc_line.call." + what and e["ce_subject"] == call_id]


class Call:
    """One call: what the browser hears is kept, mono at 48 kHz."""

    async def dial(self, microphone):
        self.pc, self.heard = RTCPeerConnection(), []
        if microphone:
            self.pc.addTrack(microphone)
        else:
            self.pc.addTransceiver("audio", direction="recvonly")

        @self.pc.on("track")
        def on_track(track):
            async def keep():
                try:
                    while True:
                        f = await track.recv()
                        self.heard.append(f.to_ndarray().reshape(-1, len(f.layout.channels))[:, 0])
                except MediaStreamError:
                    pass
            asyncio.ensure_future(keep())

        await self.pc.setLocalDescription(await self.pc.createOffer())
        for _ in range(30):
            try:
                req = u.Request(f"{LINE}/offer", data=json.dumps({"sdp": self.pc.localDescription.sdp, "type": "offer"}).encode(),
                                headers={"Content-Type": "application/json", "X-Principal-Id": "showcase"})
                answer = json.load(u.urlopen(req)); break
            except OSError:
                await asyncio.sleep(1)
        await self.pc.setRemoteDescription(RTCSessionDescription(answer["sdp"], "answer"))
        self.id = answer["call_id"]
        while not (up := of(self.id, "connected")):
            await asyncio.sleep(0.1)
        host, port = up[0]["audio_in"].rsplit(":", 1)
        self.audio_in = (host, int(port))
        return self

    def level(self, hz, since=0):
        """The amplitude of hz in what was heard from the since-th frame on."""
        pcm = np.concatenate(self.heard[since:]).astype(float)
        return 2 * abs(np.mean(pcm * np.exp(-2j * math.pi * hz * np.arange(len(pcm)) / 48000)))


def packet(hz, ssrc, n):
    """20 ms of a tone: L16, network byte order, 48 kHz."""
    pcm = (8000 * np.sin(2 * math.pi * hz * (np.arange(960) + n * 960) / 48000)).astype(">i2").tobytes()
    return struct.pack("!BBHII", 0x80, 96, n, n * 960, ssrc) + pcm


async def main():
    call = await Call().dial(Tone())
    ear = socket.socket(socket.AF_INET, socket.SOCK_DGRAM); ear.bind(("0.0.0.0", 47000)); ear.setblocking(False)
    tool("listen", {"call_id": call.id, "to": f"{socket.gethostbyname(socket.gethostname())}:47000"})
    mouth = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    got, before = 0, len(call.heard) + 5
    for n in range(100):  # 2 s of two voices at once
        mouth.sendto(packet(220, 0x5EED, n), call.audio_in)
        mouth.sendto(packet(1000, 0xF00D, n), call.audio_in)
        await asyncio.sleep(0.02)
        while True:
            try:
                ear.recv(4096); got += 1
            except BlockingIOError:
                break
    low, high, none = (call.level(hz, before) for hz in (220, 1000, 600))
    check(got > 60, f"browser -> line -> listen: {got} RTP packets of the caller's tone in 2 s")
    check(low > 4000 and high > 4000 and none < 500,
          f"audio_in -> line -> browser: both voices in the one track, 220 Hz at {low:.0f} and 1000 Hz at {high:.0f} of 8000")
    tool("hangup", {"call_id": call.id})
    await call.pc.close()

    call = await Call().dial(None)
    check("a=sendonly" in call.pc.remoteDescription.sdp, "a call that only listens is answered: the line sends only")
    await asyncio.sleep(QUIET)
    check(not of(call.id, "ended"), f"{QUIET} s of a quiet room, past the unattended timeout, and the call is there")
    before = len(call.heard) + 5
    for n in range(50):
        mouth.sendto(packet(220, 0x5EED, n), call.audio_in)
        await asyncio.sleep(0.02)
    check(call.level(220, before) > 4000, "whoever speaks then is heard")
    await call.pc.close()
    for _ in range(100):
        if of(call.id, "ended"): break
        await asyncio.sleep(0.1)
    for e in events():
        print(f"{e['ce_type']:28} {e['data']}")
    print("PASS")


if __name__ == "__main__":
    asyncio.run(main())
