#!/bin/sh
# A call, played by the demo: the far end (a line's listen, PCMU 8 kHz) says
# 440 Hz for a second, the near end (speaking through a body's mouth, L16
# 48 kHz) 1000 Hz for a second, half a second later. The far leg is relayed on
# to the demo, standing where hearing would. Then the recording is closed and
# what it wrote is read back from artifact_store and checked.
exec python3 -u /showcase/demo.py
