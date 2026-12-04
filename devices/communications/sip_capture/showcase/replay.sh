#!/bin/sh
# The stored capture is a bench case: a resident far end loads it by the URL
# capture_events gave, and the probe calls it as the recorded caller (the
# phone) did. The far end must answer as the captured far end did, within
# 200 ms, its audio the captured audio.
set -eu
url=$(cat /out/url)
echo "== far_end load -url $url"
far_end load -mcp http://far-end-replay:8080/ -url "$url"
echo "== far_end probe: the captured call, replayed"
far_end probe -record /out/capture.pcap -to far-end-replay:5060
echo "OK: the captured call replays as its recorded leg"
