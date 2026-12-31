"""The repository's content and source hygiene rules, checked on every tracked file and every commit message.

- No forbidden phrase or private identifier: rules_hashes.txt holds salted hashes of word-token sequences and exact
  identifiers that no tracked file, file name or commit message may contain; the machine's and the user's names are
  read from the environment and checked too.
- No pointer to a private work area: a local drive path, worktree folder, concepts folder, or session folder
  (PRIVATE_POINTER).
- Clean-room regression checks (CLEANROOM_RULES): no 64-bit client virtual addresses or local workstation drive paths
  (specific forbidden domains, private research paths, and purged symbols live as salted hashes in rules_hashes.txt).
- No authorship trailer and no link trailer in a commit message.
- No binary file and no file over the size limit, unless rules_allow.txt names it.
- No hero in generic code: a source (C, C++ or Go, no tests) in cmd/, internal/ or dll/ has no hero name, hero GUID or
  hero module import, unless rules_allow.txt lists it as `heroes` with
  the reason. The roster is data/game_heroes_174.json (a gate run without it fails), the same one the match reads. The
  game runs its own graphs, so per-hero behaviour belongs in the data (docs of package heroes, "Adding a hero"), never in
  code: no hero has code of its own. Evidence in comments and test code may name their subjects.
"""
import fnmatch
import hashlib
import json
import os
import pathlib
import re
import unicodedata

HERE = os.path.dirname(os.path.abspath(__file__))
SALT = "openwatch-rules-v1:"
SIZE_LIMIT = 1_000_000
TOKEN = re.compile(r"[0-9a-z]+")
RAW_IDENT = re.compile(r"[0-9a-z_-]+")
NOTE_LINK = re.compile(r"\[\[[a-z0-9]+(?:-[a-z0-9]+)+\]\]")
RUN_TAG = re.compile(r"\bo\d{2,5}\b")
# Structural private-workspace path/session patterns (specific private identifiers live as salted hashes in rules_hashes.txt).
PRIVATE_POINTER = re.compile(
    "|".join([
        r"[A-Za-z]:\\+De" + r"v\b",
        r"\bw" + r"t[\\/]",
        r"\bconc" + r"epts[\\/]",
        r"live-20\d\d-\d\d-\d\d",
        r"[a-z>]-t" + r"mp\b",
    ])
)
# Structural clean-room regression gates; specific forbidden domains, paths, and symbols live in rules_hashes.txt.
CLEANROOM_ALLOW = {"tools/rules.py", "tools/test_rules.py"}
CLEANROOM_RULES = [
    (
        "64-bit client virtual address",
        re.compile(r"(?i)\b0x(?:7ff[67][0-9a-f]{8}|14[0-3][0-9a-f]{6})\b"),
    ),
    (
        "local workstation drive path",
        re.compile(r"(?i)\b[c-y]:[\\/]+tmp[\\/]"),
    ),
]
HERO_SOURCE = re.compile(r"^(?:cmd|internal|dll)/.*\.(?:go|c|cc|cpp|h|hpp)$")
SOURCE_TOKENS = re.compile(
    r'(?P<raw>R"(?P<delimiter>[^ ()\\\t\r\n]{0,16})\(.*?\)(?P=delimiter)")'
    r'|(?P<quoted>"(?:\\.|[^"\\])*"|\'(?:\\.|[^\'\\])*\'|`[^`]*`)'
    r'|(?P<comment>//[^\n]*|/\*.*?\*/)', re.DOTALL)
HERO_ROSTER = os.path.join(HERE, "..", "data", "game_heroes_174.json")
# The tag alone, or with zeros only, is the id space's base and passes.
HERO_GUID = re.compile(r"(?i)0x02E0(?=0*[1-9a-f])[0-9a-f]+\b")
HERO_IMPORT = re.compile(r'"openwatch/internal/game/heroes/([^"]*)"')
# No hero module is left (the owner's rule: no hero has code of its own), so no file may import one.
HERO_IMPORT_OK = None
# Also normal words: a hit only when written with a capital, alone, inside a string.
HERO_ORDINARY = {"echo", "sigma", "mei", "ana", "tracer"}
HERO_SPELLINGS = ("dva", "mccree", "hammond", "wreckingball")  # the roster lacks these
CAMEL = re.compile(r"[A-Z]+(?![a-z])|[A-Z]?[a-z]+|[0-9]+")
WORD = re.compile(r"[A-Za-z0-9_]+")
TRAILER = re.compile(r"(?im)^([a-z]+(?:-[a-z]+)*-by)\s*:(.*)$|^([a-z]+(?:-[a-z]+)+)\s*:\s*https?://.*$")
# Hashed DCO / co-author trailer keys and extra automated-tool marker tokens so rules.py does not hold literal forbidden strings.
ALLOWED_TRAILER_HASHES = {"357d59f3f35acd53c26b5df0", "832cc5024803ba16a2b56c96"}
EXTRA_AI_HASHES = {
    "8f7e190cf37009755d76938e",
    "8e3ae8b7d1fafd180a218ae5",
    "b3234bbc0f49c9430af38aa7",
    "6c3c5c676ec23203ea2de1ff",
    "f2ef5e1a826bc0833498f195",
}


def _hash24(phrase):
    return hashlib.sha256((SALT + phrase).encode()).hexdigest()[:24]


def _load_hashes():
    by_len = {}
    id_hashes = set()
    with open(os.path.join(HERE, "rules_hashes.txt"), encoding="utf-8") as fh:
        for line in fh:
            line = line.strip()
            if line and not line.startswith("#"):
                kind, h = line.split()
                if kind == "id":
                    id_hashes.add(h)
                else:
                    by_len.setdefault(int(kind), set()).add(h)
    return by_len, id_hashes


def _load_allow():
    allow = []
    path = os.path.join(HERE, "rules_allow.txt")
    if os.path.exists(path):
        with open(path, encoding="utf-8") as fh:
            for raw in fh:
                line = raw.split("--", 1)[0].strip()
                if line and not line.startswith("#"):
                    kind, glob = line.split(None, 1)
                    allow.append((kind, glob.strip()))
                    if kind == "heroes" and not raw.partition("--")[2].strip():
                        raise ValueError("rules_allow.txt: a heroes entry without a reason: %s" % glob.strip())
    return allow


def _ascii(text):
    return unicodedata.normalize("NFKD", text).encode("ascii", "ignore").decode()


def _hero_words():
    """The lower-case words that name a hero."""
    heroes = json.loads(pathlib.Path(HERO_ROSTER).read_text(encoding="utf-8"))
    if len(heroes) < 30:
        raise RuntimeError("%s is damaged: %d heroes" % (HERO_ROSTER, len(heroes)))
    names = [_ascii(entry["name"]).lower().replace("d.va", "dva") for entry in heroes.values()]
    whole = {re.sub(r"[. ]", "", name.partition(":")[0]) for name in names}
    parts = set(re.findall(r"[a-z]{3,}", "\n".join(names))) - {"wrecking", "ball"}  # common words by themselves
    return whole | parts | set(HERO_SPELLINGS)


def in_string(line, word):
    """Whether word stands alone between two quote signs."""
    return re.search(r'["`][^"`]*\b%s\b[^"`]*["`]' % re.escape(word), line) is not None


def without_comments(text):
    """Remove source comments without changing line numbers or string literals."""
    def replace(match):
        if match.lastgroup != "comment":
            return match.group()
        return "".join("\n" if char == "\n" else " " for char in match.group())
    return SOURCE_TOKENS.sub(replace, text)


def _local_names():
    seqs = set()
    for var in ("COMPUTERNAME", "USERNAME", "USERDOMAIN"):
        toks = TOKEN.findall(os.environ.get(var, "").lower())
        if toks and len("".join(toks)) >= 3:
            seqs.add(tuple(toks))
    return seqs


class Rules:
    def __init__(self):
        self.hashes, self.id_hashes = _load_hashes()
        self.allow = _load_allow()
        self.local = _local_names()
        self.hero_words = None

    def allowed(self, kind, path):
        return any(k == kind and fnmatch.fnmatch(path, g) for k, g in self.allow)

    def cleanroom_problems(self, path, text):
        """Return clean-room regression violations for text at path."""
        norm = path.replace("\\", "/")
        if norm in CLEANROOM_ALLOW:
            return []
        found = []
        for no, line in enumerate(text.splitlines(), 1):
            for label, pattern in CLEANROOM_RULES:
                m = pattern.search(line)
                if m:
                    found.append("%s:%d: source hygiene rule (%s): %s" % (path, no, label, m.group(0)))
        return found

    def hero_problems(self, path, text):
        """Hero names, GUIDs and module imports in a source that must stay generic (see the module
        docstring). Identifiers and strings are scanned as words split at case changes and underscores;
        evidence in comments and native tests can name the relevant subject."""
        if not HERO_SOURCE.match(path) or path.endswith("_test.go") or path.startswith("dll/tests/") or self.allowed("heroes", path):
            return []
        if self.hero_words is None:
            self.hero_words = _hero_words()
        problems = []
        for no, line in enumerate(without_comments(text).splitlines(), 1):
            where = "%s:%d" % (path, no)
            if HERO_GUID.search(line):
                problems.append(where + ": a hero GUID in generic code")
            for found in HERO_IMPORT.finditer(line):
                if (path, found.group(1)) != HERO_IMPORT_OK:
                    problems.append("%s: an import of the hero module %s" % (where, found.group(1)))
            plain = _ascii(line).replace("D.Va", "DVa").replace("d.va", "dva")
            hit = next(((part, word) for word in WORD.findall(plain) for part in CAMEL.findall(word)
                        if part.lower() in self.hero_words
                        and (part.lower() not in HERO_ORDINARY
                             or (word == part == part.capitalize() and in_string(plain, part)))), None)
            if hit:
                problems.append("%s: the hero name %s in %s, in generic code" % ((where,) + hit))
        return problems

    def phrases(self, text):
        """Yield (line number, matched words) for every forbidden phrase or hashed identifier in text."""
        for no, line in enumerate(text.splitlines(), 1):
            low = line.lower()
            toks = TOKEN.findall(low)
            for n, hs in self.hashes.items():
                for i in range(len(toks) - n + 1):
                    words = " ".join(toks[i:i + n])
                    if hashlib.sha256((SALT + words).encode()).hexdigest()[:24] in hs:
                        yield no, words
            if self.id_hashes:
                for raw in RAW_IDENT.findall(low):
                    if hashlib.sha256((SALT + "id:" + raw).encode()).hexdigest()[:24] in self.id_hashes:
                        yield no, raw
                        continue
                    idx = raw.find("_")
                    while idx != -1:
                        tail = raw[idx:]
                        if hashlib.sha256((SALT + "id:" + tail).encode()).hexdigest()[:24] in self.id_hashes:
                            yield no, tail
                            break
                        idx = raw.find("_", idx + 1)
            for seq in self.local:
                n = len(seq)
                for i in range(len(toks) - n + 1):
                    if tuple(toks[i:i + n]) == seq:
                        yield no, "(a local machine or user name)"
            if NOTE_LINK.search(line):
                yield no, "(a note link)"
            if RUN_TAG.search(line):
                yield no, "(a run tag)"

    def check_file(self, path, data):
        problems = []
        for _, words in self.phrases(path):
            problems.append("%s: the file name holds a forbidden phrase: %s" % (path, words))
        if b"\0" in data[:8000]:
            if not self.allowed("binary", path):
                problems.append("%s: binary file (not in rules_allow.txt)" % path)
            return problems
        if len(data) > SIZE_LIMIT and not self.allowed("large", path):
            problems.append("%s: %d bytes, over the %d limit (not in rules_allow.txt)" % (path, len(data), SIZE_LIMIT))
        text = data.decode("utf-8", errors="replace")
        for no, words in self.phrases(text):
            problems.append("%s:%d: forbidden phrase: %s" % (path, no, words))
        for no, line in enumerate(text.splitlines(), 1):
            found = PRIVATE_POINTER.search(line)
            if found:
                problems.append("%s:%d: a pointer to a private work area: %s; cite a source that others can check "
                                "(client, game data, public text), or the measurement and its method"
                                % (path, no, found.group(0)))
        problems += self.cleanroom_problems(path, text)
        return problems + self.hero_problems(path, text)

    def check_message(self, text):
        problems = []
        body_lines = []
        for no, line in enumerate(text.splitlines(), 1):
            if line.startswith("#"):
                continue
            body_lines.append(line)
            m = TRAILER.match(line)
            if m:
                key = (m.group(1) or m.group(3) or "").lower()
                val = m.group(2) or ""
                if _hash24(" ".join(TOKEN.findall(key))) in ALLOWED_TRAILER_HASHES:
                    for _, w in self.phrases(val):
                        problems.append("commit message line %d: AI or forbidden marker in %s trailer: %s" % (no, key, w))
                    if "[bot]" in val.lower() or any(_hash24(t) in EXTRA_AI_HASHES for t in TOKEN.findall(val.lower())):
                        problems.append("commit message line %d: automated/bot attribution not allowed in %s trailer" % (no, key))
                    continue
                problems.append("commit message: trailer not allowed: %r" % line.strip())
            for _, w in self.phrases(line):
                problems.append("commit message line %d: forbidden phrase: %s" % (no, w))
        for p in self.cleanroom_problems("commit-message", "\n".join(body_lines)):
            problems.append(p)
        return problems


def _main(argv):
    root = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
    skip_dirs = {".git", "scratch", "build", ".toolchain", "__pycache__", "dist"}
    r = Rules()
    problems = []
    checked = 0
    for dirpath, dirnames, filenames in os.walk(root):
        dirnames[:] = sorted(d for d in dirnames if d not in skip_dirs)
        for name in sorted(filenames):
            full = os.path.join(dirpath, name)
            rel = os.path.relpath(full, root).replace("\\", "/")
            if rel.startswith("data/launcherpayload/"):
                continue
            with open(full, "rb") as fh:
                problems.extend(r.check_file(rel, fh.read()))
            checked += 1
    if problems:
        print("rules: FAILED (%d violations across %d files)" % (len(problems), checked))
        for p in problems:
            print("  " + p)
        return 1
    print("rules: pass (%d files)" % checked)
    return 0


if __name__ == "__main__":
    import sys
    sys.exit(_main(sys.argv[1:]))
