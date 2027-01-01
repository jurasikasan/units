"""start.sh against a stand-in for the router that prints what it was given."""

import os
import re
import stat
import subprocess
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))


def start(**env):
    with tempfile.TemporaryDirectory() as d:
        fake = os.path.join(d, "text-embeddings-router")
        with open(fake, "w") as f:
            f.write('#!/bin/sh\necho "threads $RAYON_NUM_THREADS $OMP_NUM_THREADS $MKL_NUM_THREADS"\n'
                    'for a in "$@"; do echo "<$a>"; done\n')
        os.chmod(fake, os.stat(fake).st_mode | stat.S_IXUSR)
        return subprocess.run(["sh", os.path.join(HERE, "start.sh")], capture_output=True, text=True,
                              env={"PATH": d + ":" + os.environ["PATH"], **env})


class Start(unittest.TestCase):
    def test_defaults(self):
        out = start(TEXT_MODEL_NAME="m@1").stdout
        self.assertIn("threads 2 2 2", out)
        self.assertIn("<--served-model-name>\n<m@1>", out)
        self.assertIn("<--auto-truncate>\n<false>", out)
        self.assertNotIn("--default-prompt", out)

    def test_a_prefix_keeps_its_space(self):
        out = start(TEXT_MODEL_NAME="m@1", TEXT_PREFIX="query: ").stdout
        self.assertIn("<--default-prompt>\n<query: >", out)
        self.assertIn("<m@1+query: >", out)

    def test_bounds(self):
        out = start(TEXT_MODEL_NAME="m@1", TEXT_THREADS="4", TEXT_MAX_BATCH="8", TEXT_BATCH_TOKENS="1024").stdout
        self.assertIn("threads 4 4 4", out)
        self.assertIn("<--max-client-batch-size>\n<8>", out)
        self.assertIn("<--max-batch-tokens>\n<1024>", out)

    def test_the_baked_model_is_named_as_the_dockerfile_pins_it(self):
        name = re.search(r"<--served-model-name>\n<(.+)@(.+)>", start().stdout)
        with open(os.path.join(HERE, "Dockerfile"), encoding="utf-8") as f:
            self.assertRegex(f.read(), f"/{name[1]}/resolve/{name[2]}")

    def test_another_model_has_to_be_named(self):
        r = start(TEXT_MODEL_DIR="/mine")
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("TEXT_MODEL_NAME", r.stderr)


if __name__ == "__main__":
    unittest.main()
