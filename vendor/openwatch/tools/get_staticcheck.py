"""Build the pinned static checker into .toolchain/bin from its module source: python tools/get_staticcheck.py

The gate runs staticcheck on every commit. The checker is built here from module source fetched through the Go
module proxy and verified against the Go checksum database (go.sum semantics); no prebuilt program is downloaded.
Prints the modules the build resolved, with their checksums, so the fetch is on record.

staticcheck reads export data with the decoder of golang.org/x/tools. Go 1.27.2 writes format 5; the x/tools of the
pinned staticcheck stops at 4 ("export data version 5 is greater than maximum supported version 4"). So it is built in a
temporary module that also asks for a newer x/tools (issue 24). When a staticcheck release brings one itself, X_TOOLS
can go and a plain go install does.
"""
import os
import subprocess
import sys
import tempfile

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import go  # noqa: E402

VERSION = "v0.8.1"
PACKAGE = "honnef.co/go/tools/cmd/staticcheck"
X_TOOLS = "v0.51.0"


def binary():
    return os.path.join(go.TOOLCHAIN, "bin", "staticcheck.exe")


def main():
    env = go.go_env()
    os.makedirs(os.path.dirname(binary()), exist_ok=True)
    with tempfile.TemporaryDirectory() as tmp:
        with open(os.path.join(tmp, "go.mod"), "w", encoding="ascii", newline="\n") as fh:
            fh.write("module staticcheckbuild\n")
        for args in (["get", PACKAGE + "@" + VERSION, "golang.org/x/tools@" + X_TOOLS],
                     ["build", "-trimpath", "-o", binary(), PACKAGE]):
            r = subprocess.run([go.tool("go")] + args, cwd=tmp, env=env)
            if r.returncode != 0:
                return r.returncode
    out = subprocess.run([go.tool("go"), "version", "-m", binary()], env=go.go_env(), capture_output=True, text=True)
    print(out.stdout)
    return 0


if __name__ == "__main__":
    sys.exit(main())
