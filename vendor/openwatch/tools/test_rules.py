import unittest
from unittest import mock

import rules


class HeroRuleTests(unittest.TestCase):
    def setUp(self):
        self.rule = rules.Rules()
        self.rule.hero_words = {"valkyrie"}

    def test_comment_examples_do_not_restrict_generic_code(self):
        source = '// Valkyrie graph evidence\nvar id = 1 // Valkyrie input\n/* Valkyrie\n   Valkyrie */\n'
        self.assertEqual(self.rule.hero_problems("internal/game/example.go", source), [])

    def test_code_and_strings_remain_checked(self):
        for source in ['var valkyrieMode = 1', 'var x = "https://example.org/Valkyrie"',
                       'var x = `Valkyrie // still a string`', 'auto x = R"tag(Valkyrie /* literal */)tag";']:
            with self.subTest(source=source):
                self.assertTrue(self.rule.hero_problems("internal/game/example.go", source))

    def test_native_tests_can_name_test_subjects(self):
        self.assertEqual(self.rule.hero_problems("dll/tests/test_example.cpp", 'const char *x = "Valkyrie";'), [])

    def test_roster_loads_from_data_file(self):
        words = rules._hero_words()
        self.assertGreaterEqual(len(words), 30)


class HashedRuleEngineTests(unittest.TestCase):
    def setUp(self):
        self.rule = rules.Rules()
        self.rule.local = set()
        self.rule.hashes = {k: set(v) for k, v in self.rule.hashes.items()}
        self.rule.id_hashes = set(self.rule.id_hashes)
        self.rule.hashes.setdefault(1, set()).add(rules._hash24("synthcdn"))
        self.rule.hashes.setdefault(2, set()).add(rules._hash24("synthetic invalid"))
        self.rule.hashes.setdefault(3, set()).add(rules._hash24("synthetic private path"))
        self.rule.id_hashes.add(rules._hash24("id:synthetic_bad_sym"))
        self.rule.id_hashes.add(rules._hash24("id:_synth_suffix"))
        self.rule.id_hashes.add(rules._hash24("id:synthetic-private-docs"))

    def test_rules_hashes_file_loads_phrase_and_identifier_sets(self):
        by_len, id_hashes = rules._load_hashes()
        self.assertTrue(by_len)
        self.assertTrue(id_hashes)

    def test_hashed_phrases_and_identifiers_are_blocked_in_files(self):
        bad = [
            "https://synthcdn.example/config",
            "host=api.synthetic.invalid:13726",
            "see synthetic/private/path/notes.md",
            "const v = synthetic_bad_sym",
            "if os.Getenv(\"SYNTHETIC_BAD_SYM\") != \"\" {}",
            "prefix_synth_suffix = 1",
            "docs in synthetic-private-docs/readme.md",
        ]
        for text in bad:
            with self.subTest(text=text):
                probs = self.rule.check_file("docs/example.md", text.encode("utf-8"))
                self.assertTrue(
                    any("forbidden phrase" in p for p in probs),
                    "expected hashed violation for %r, got %r" % (text, probs),
                )

    def test_hashed_identifier_is_blocked_in_file_name(self):
        probs = self.rule.check_file("docs/synthetic_bad_sym.md", b"clean body\n")
        self.assertTrue(any("file name holds a forbidden phrase" in p for p in probs), probs)

    def test_hashed_phrase_is_blocked_in_commit_message(self):
        probs = self.rule.check_message("chore: point to synthetic.invalid\n")
        self.assertTrue(any("forbidden phrase" in p for p in probs), probs)

    def test_plain_english_passes(self):
        clean = [
            "OpenWatch issues four random keys per sign-in.",
            "Keep private data outside the repository.",
            "Use registry.example/openwatch/openwatch:latest for deployments.",
        ]
        for text in clean:
            with self.subTest(text=text):
                self.assertEqual(
                    self.rule.check_file("docs/example.md", text.encode("utf-8")),
                    [],
                )


class CleanRoomGateTests(unittest.TestCase):
    def setUp(self):
        self.rule = rules.Rules()
        self.rule.local = set()

    def test_blocks_client_virtual_addresses(self):
        for va in [
            "base = 0x7FF686D50000",
            "fn = 0x7ff712345678",
            "addr = 0x140123456",
            "addr = 0x143abcdef",
        ]:
            with self.subTest(va=va):
                probs = self.rule.check_file("internal/game/example.go", va.encode("utf-8"))
                self.assertTrue(any("64-bit client virtual address" in p for p in probs), probs)

    def test_blocks_local_workstation_drive_paths(self):
        for sample in [
            "go run ./cmd/example > F:/Tmp/kb/nodes.txt",
            "out = C:\\tmp\\scratch.log",
        ]:
            with self.subTest(sample=sample):
                probs = self.rule.check_file("cmd/example/main.go", sample.encode("utf-8"))
                self.assertTrue(any("local workstation drive path" in p for p in probs), probs)

    def test_allows_wine_z_tmp_path(self):
        self.assertEqual(
            self.rule.check_file("docs/example.md", b"Wine maps Linux temp to Z:\\tmp\\example\n"),
            [],
        )

    def test_blocks_cleanroom_violations_in_commit_message(self):
        msg = "chore: note 0x7FF686D50000 offset\n"
        probs = self.rule.check_message(msg)
        self.assertTrue(any("source hygiene rule" in p for p in probs), probs)

    def test_allows_clean_text_and_valid_hex_constants(self):
        clean = "\n".join([
            "package example",
            "// GUIDs and small hex values are allowed:",
            "const assetGUID = 0x0580000000001234",
            "const mask = 0x1400",
            "const reg = \"registry.example/openwatch/openwatch:latest\"",
            "const endpoint = \"192.0.2.1:13726\"",
        ])
        self.assertEqual(self.rule.check_file("internal/game/clean.go", clean.encode("utf-8")), [])
        self.assertEqual(self.rule.check_message("chore: scrub deployment defaults\n"), [])

    def test_rules_files_pass_self_check(self):
        for rel in ("tools/rules.py", "tools/test_rules.py"):
            with open(rules.os.path.join(rules.HERE, "..", rel), "rb") as fh:
                self.assertEqual(self.rule.check_file(rel, fh.read()), [])


class CommitMessageRuleTests(unittest.TestCase):
    def setUp(self):
        self.rule = rules.Rules()
        self.rule.local = set()

    def test_allows_dco_and_configured_human_trailers(self):
        allowed = set(rules.ALLOWED_TRAILER_HASHES) | {rules._hash24("synthetic by")}
        msg = (
            "fix: sample commit\n\n"
            "Synthetic-by: Bob <bob@example.com>\n"
            "Signed-off-by: Alice <alice@example.com>\n"
        )
        with mock.patch.object(rules, "ALLOWED_TRAILER_HASHES", allowed):
            self.assertEqual(self.rule.check_message(msg), [])

    def test_rejects_automated_tool_and_arbitrary_trailers(self):
        extra_ai = set(rules.EXTRA_AI_HASHES) | {rules._hash24("synthbot")}
        with mock.patch.object(rules, "EXTRA_AI_HASHES", extra_ai):
            self.assertTrue(self.rule.check_message("feat: x\n\nSigned-off-by: synthbot <x@example.com>\n"))
        self.assertTrue(self.rule.check_message("feat: x\n\nSigned-off-by: helper[bot] <x@example.com>\n"))
        self.assertTrue(self.rule.check_message("feat: x\n\nReviewed-by: Eve <eve@example.com>\n"))


if __name__ == "__main__":
    unittest.main()
