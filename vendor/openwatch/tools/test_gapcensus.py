"""Tests of tools/gapcensus.py on real server log lines: python tools/test_gapcensus.py"""
import os
import shutil
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import gapcensus  # noqa: E402

# real server log lines (the player renamed)
LIVE = """16:51:36.359 [lobby #1 Player1] [<<<] 3C7E3468/21809 (wire 25) len=3, not handled
16:51:45.493 [game] match 6F46 on Tutorial (Tutorial): Player1 (Soldier: 76, team 2)
16:51:45.496 [game] match 6F46: mode graph: [script] config var STUConfigVarGetDynamicConfigValue is not computed on the server: null (1 so far)
16:51:45.496 [game] match 6F46: mode graph: [script] a graph reads STUConfigVarGetDynamicConfigValue: the server has no answer (null) (at entity D0000010, graph 0CBB) (1 so far)
16:51:45.503 [game] match 6F46: map object graphs 0E8E 0F4C: [script] a graph reads STUConfigVarAIFindPathableRoot: the server has no answer (null) (at entity 80000079, graph 0E8E)
16:51:47.549 [game] match 6F46: engine order STUStatescriptActionInstanceEvent from D0000010 (kept; no engine acts on it)
16:52:09.436 [game] match 6F46: mode graph: [script] node class STUStatescriptActionTeleportTo has no model in this world: it only follows m_outPlug (1 so far)
16:52:10.000 [game] match 6F46: mode graph: [script] a graph reads STUConfigVarGetDynamicConfigValue: the server has no answer (null) (at entity D0000010, graph 0CBB) (100 so far)
16:52:42.922 ! [game 127.0.0.1:55795 Player1] [<<<] input record refused (x1): commands: bad input record: the record says 2751463426 bits, 159 are left
"""


class GapCensusTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp()
        self.path = os.path.join(self.dir, "live999.err")
        with open(self.path, "w", encoding="utf-8") as f:
            f.write(LIVE)

    def tearDown(self):
        shutil.rmtree(self.dir, ignore_errors=True)

    def test_kinds_and_dedupe(self):
        rows = gapcensus.census([self.path])
        na = rows[("no-answer", "STUConfigVarGetDynamicConfigValue")]
        self.assertEqual(na.count, 100)  # largest "(N so far)", not 1+100 and not 2 lines
        self.assertEqual(na.modes, {"Tutorial"})
        self.assertEqual(na.heroes, {"Soldier: 76"})
        self.assertEqual(na.graphs, {"0CBB"})
        self.assertEqual(na.who, {"mode graph"})
        self.assertEqual(rows[("no-answer", "STUConfigVarAIFindPathableRoot")].count, 1)
        self.assertEqual(rows[("no-answer", "STUConfigVarAIFindPathableRoot")].who, {"map object graphs 0E8E 0F4C"})
        self.assertEqual(rows[("not-computed", "STUConfigVarGetDynamicConfigValue")].count, 1)
        self.assertEqual(rows[("no-model", "STUStatescriptActionTeleportTo")].count, 1)
        self.assertEqual(rows[("engine-order", "STUStatescriptActionInstanceEvent")].entities, {"D0000010"})
        self.assertIn(("not-handled", "3C7E3468/21809"), rows)
        refusals = [k for k in rows if k[0] == "refusal"]
        self.assertEqual(len(refusals), 1)
        self.assertNotIn("2751463426", refusals[0][1])  # numbers folded into the key

    def test_counts_sum_over_logs(self):
        rows = gapcensus.census([self.path, self.path])
        self.assertEqual(rows[("no-answer", "STUConfigVarGetDynamicConfigValue")].count, 200)
        self.assertEqual(len(rows[("no-answer", "STUConfigVarGetDynamicConfigValue")].matches), 1)  # same file+match: one match

    def test_write_and_hooks(self):
        hooks = os.path.join(self.dir, "hooks.csv")
        with open(hooks, "w", encoding="utf-8") as f:
            f.write("kind,hook,asked_for,world,sites\n"
                    "hook-unimplemented,nodes.BodyDriver,runtime.World,internal/game/modescript.World,nodes/move.go:1\n")
        rows = gapcensus.census([self.path])
        gapcensus.add_hooks(rows, hooks)
        ranked = gapcensus.write(rows, self.dir)
        self.assertEqual(ranked[0].key, "STUConfigVarGetDynamicConfigValue")
        self.assertEqual(rows[("hook-unimplemented", "nodes.BodyDriver")].entities, {"internal/game/modescript.World"})
        self.assertTrue(os.path.exists(os.path.join(self.dir, "census_top.md")))


if __name__ == "__main__":
    unittest.main()
