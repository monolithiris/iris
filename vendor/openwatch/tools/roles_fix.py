"""Make the role table agree with the schema: runs the role-table test and applies what it reports until it passes.

usage: python tools/roles_fix.py [TREE]   (default: this repository)

Runs go test ./internal/game/script/roles -count=1 (through tools/go.py, in TREE) and applies each reported mismatch to
TREE/data/statescript_roles_174.json, at most 30 rounds:
  "is inherited, the table says it is the class's own"  -> "inherited": true
  "is the class's own, the table says inherited"         -> the inherited key is dropped
  "is T, the table says U"                               -> "type": "T"
The edits are textual, so the file keeps its formatting. Prints each change; stops on a failure it does not know (with
the test output's tail) or a build error. Run it after adding or editing a role entry.
Needs: the Go toolchain and the graph data the roles test reads (an install or OPENWATCH_CACHE).
"""
import os
import re
import subprocess
import sys

TOOLS = os.path.dirname(os.path.abspath(__file__))
MSG = re.compile(r"role (\S+) \((STU_\w+)\): field (m_\w+) \((in\.\d+)\) is (.+?), the table says (.+?); candidates")


def main(argv):
    if argv[:1] in (["-h"], ["--help"]):
        print(__doc__)
        return 0
    tree = argv[0] if argv else os.path.dirname(TOOLS)
    path = os.path.join(tree, "data", "statescript_roles_174.json")
    for _ in range(30):
        r = subprocess.run([sys.executable, os.path.join(TOOLS, "go.py"), "-C", tree, "test", "./internal/game/script/roles", "-count=1"],
                           capture_output=True, text=True, encoding="utf-8", errors="replace")
        out = r.stdout + r.stderr
        if r.returncode == 0:
            print("roles: ok")
            return 0
        m = MSG.search(out)
        if not m:
            print(out[-1500:])
            return 1
        role, cls, field, slot, got, table = m.groups()
        s = open(path, encoding="utf-8").read()
        # locate this role's entry and the slot inside it, edit textually to keep the file's formatting
        i = s.find(f'"{role}"')
        j = s.find(f'"{slot}": {{', i) if i >= 0 else -1
        k = s.find("}", j)
        if i < 0 or j < 0:
            print("cannot find", role, slot)
            return 1
        block = s[j:k]
        ind = re.search(r'\n(\s+)"name"', block)
        if not ind:
            print("no name key in", role, slot)
            return 1
        ind = ind.group(1)
        if got == "inherited":
            if '"inherited"' not in block:
                block = block.replace(f'{ind}"name"', f'{ind}"inherited": true,\n{ind}"name"', 1)
        elif got == "the class's own":
            block = re.sub(r',\n\s+"inherited": true', "", block)
            block = re.sub(r'\n\s+"inherited": true,', "", block)
        else:
            block = re.sub(r'"type": "[^"]*"', f'"type": "{got}"', block)
        s = s[:j] + block + s[k:]
        open(path, "w", encoding="utf-8", newline="").write(s)
        print(f"{role} {field}: {table} -> {got}")
    print("roles: still failing after 30 rounds")
    return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
