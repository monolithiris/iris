#!/usr/bin/env python3
"""Apply the random-bot-skin patch to an OpenWatch source tree (idempotent).

Default target: <iris>/vendor/openwatch (derived from this script's path).
Usage:
    python apply_bot_random_skin.py [--root PATH_TO_OPENWATCH] [--dry-run]

The same change is in bot_random_skin.patch; this script is a fallback for
environments without `git apply`/`patch`. It reports changed lines and refuses
to touch a file whose content matches neither the original nor the patched text.
"""
from __future__ import annotations

import argparse
import difflib
import sys
from pathlib import Path

DEFAULT_ROOT = Path(__file__).resolve().parents[2] / "vendor" / "openwatch"

# file (relative to the OpenWatch root) -> list of (old, new) replacements.
# Each old block must occur exactly once in the original file.
EDITS: dict[str, list[tuple[str, str]]] = {
    "internal/game/match/deps.go": [
        (
            '\t"openwatch/internal/game/stu/stuname"\n'
            '\t"openwatch/internal/logx"\n',
            '\t"openwatch/internal/game/stu/stuname"\n'
            '\t"openwatch/internal/gamehost"\n'
            '\t"openwatch/internal/logx"\n',
        ),
        (
            "\t// Spawnable is Heroes and, after them, every NPC body of the install's hero records (graph.Body.NPC): what a bot can be.\n"
            "\t// The hero select and a player's own hero are Heroes alone.\n"
            "\tSpawnable *catalog.GameHeroes\n",
            "\t// Spawnable is Heroes and, after them, every NPC body of the install's hero records (graph.Body.NPC): what a bot can be.\n"
            "\t// The hero select and a player's own hero are Heroes alone.\n"
            "\tSpawnable *catalog.GameHeroes\n"
            "\t// BotSkins are the skins a hero bot may wear by hero GUID: the item table's Skin unlocks (data/lobby_items_174.json),\n"
            "\t// one entry per skin. A hero that is missing has none (an NPC) and its bots keep the hero's own look.\n"
            "\tBotSkins map[uint64][]gamehost.Skin\n",
        ),
    ],
    "internal/game/match/load.go": [
        (
            '\t"openwatch/internal/game/stats"\n'
            '\t"openwatch/internal/logx"\n',
            '\t"openwatch/internal/game/stats"\n'
            '\t"openwatch/internal/gamehost"\n'
            '\t"openwatch/internal/logx"\n',
        ),
        (
            "\tachievements, err := catalog.LoadAchievements(p.Data)\n"
            "\tif err != nil {\n"
            "\t\treturn nil, err\n"
            "\t}\n",
            "\tachievements, err := catalog.LoadAchievements(p.Data)\n"
            "\tif err != nil {\n"
            "\t\treturn nil, err\n"
            "\t}\n"
            "\titems, err := catalog.LoadItems(p.Data)\n"
            "\tif err != nil {\n"
            '\t\treturn nil, fmt.Errorf("lobby items: %w", err)\n'
            "\t}\n"
            "\tbotSkins := map[uint64][]gamehost.Skin{}\n"
            "\tfor _, u := range items.All() {\n"
            '\t\tif u.Type != "Skin" || u.SkinTheme == 0 || u.Hero == "" {\n'
            "\t\t\tcontinue\n"
            "\t\t}\n"
            "\t\thero, ok := items.HeroByName(u.Hero)\n"
            "\t\tif !ok {\n"
            "\t\t\tcontinue\n"
            "\t\t}\n"
            "\t\tbotSkins[hero] = append(botSkins[hero], gamehost.Skin{Theme: int(u.SkinTheme)})\n"
            "\t}\n",
        ),
        (
            "\tdeps := &Deps{\n"
            "\t\tEncounter: encounter, Heroes: heroTable, Spawnable: spawnableHeroes(heroTable, graphs), Maps: maps,",
            "\tdeps := &Deps{\n"
            "\t\tBotSkins: botSkins, Encounter: encounter, Heroes: heroTable, Spawnable: spawnableHeroes(heroTable, graphs), Maps: maps,",
        ),
    ],
    "internal/game/match/herobot.go": [
        (
            'import (\n\t"fmt"\n\t"math"\n\t"slices"\n',
            'import (\n\t"fmt"\n\t"math"\n\t"math/rand"\n\t"slices"\n',
        ),
        (
            "\tp.bot, p.difficulties = &kind, map[uint64]gamehost.Difficulty{hero.GUID: kind.difficulty}\n",
            "\tp.bot, p.difficulties = &kind, map[uint64]gamehost.Difficulty{hero.GUID: kind.difficulty}\n"
            "\tm.assignBotSkin(p, hero.GUID)\n",
        ),
        (
            "// botCard is a bot's card: its owner's (the icon, the frame and the level) with the bot's id and name.\n",
            "// assignBotSkin gives a bot the skin it wears for a hero: a random skin of the hero's from the item table\n"
            "// (Deps.BotSkins), one no other bot of the match wears for that hero while one is left, kept for the bot's lifetime and\n"
            "// the same on every body of that hero (a respawn, a filler's new body). A hero with no skin in the table (an NPC) keeps\n"
            "// its own look. Now and then the skin comes with the hero's golden weapon, where the graph data has it.\n"
            "func (m *Match) assignBotSkin(p *Player, hero uint64) gamehost.Skin {\n"
            "\tif skin, ok := p.skins[hero]; ok && skin.Theme != 0 {\n"
            "\t\treturn skin\n"
            "\t}\n"
            "\tlist := m.deps.BotSkins[hero]\n"
            "\tif len(list) == 0 {\n"
            "\t\treturn gamehost.Skin{}\n"
            "\t}\n"
            "\tused := map[int]bool{}\n"
            "\tfor _, b := range m.players {\n"
            "\t\tif b == p || b.bot == nil || b.hero.GUID != hero {\n"
            "\t\t\tcontinue\n"
            "\t\t}\n"
            "\t\tif skin, ok := b.skins[hero]; ok && skin.Theme != 0 {\n"
            "\t\t\tused[skin.Theme] = true\n"
            "\t\t}\n"
            "\t}\n"
            "\tpool := make([]gamehost.Skin, 0, len(list))\n"
            "\tfor _, skin := range list {\n"
            "\t\tif !used[skin.Theme] {\n"
            "\t\t\tpool = append(pool, skin)\n"
            "\t\t}\n"
            "\t}\n"
            "\tif len(pool) == 0 {\n"
            "\t\tpool = list\n"
            "\t}\n"
            "\tseed := uint64(m.seed) ^ uint64(p.account)*0x9E3779B97F4A7C15 ^ hero*0xBF58476D1CE4E5B9\n"
            "\trng := rand.New(rand.NewSource(int64(seed)))\n"
            "\tskin := pool[rng.Intn(len(pool))]\n"
            "\tif rng.Intn(8) == 0 && m.deps.Graphs.SkinWeapon(uint64(skin.Theme), true) != 0 {\n"
            "\t\tskin.Golden = true\n"
            "\t}\n"
            "\tif p.skins == nil {\n"
            "\t\tp.skins = map[uint64]gamehost.Skin{}\n"
            "\t}\n"
            "\tp.skins[hero] = skin\n"
            "\treturn skin\n"
            "}\n"
            "\n"
            "// botCard is a bot's card: its owner's (the icon, the frame and the level) with the bot's id and name.\n",
        ),
    ],
    "internal/game/match/select.go": [
        (
            "\tp.skin = p.skinFor(hero.GUID)\n"
            "\tp.hasBody = true\n",
            "\tif p.bot != nil {\n"
            "\t\tm.assignBotSkin(p, hero.GUID)\n"
            "\t}\n"
            "\tp.skin = p.skinFor(hero.GUID)\n"
            "\tp.hasBody = true\n",
        ),
    ],
}

NEW_TEST_FILE = "internal/game/match/bot_skin_test.go"
NEW_TEST_CONTENT = '''// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
\t"testing"

\t"openwatch/internal/gamehost"
)

func TestABotKeepsARandomSkinOfItsHero(t *testing.T) {
\tconst hero = uint64(0x02E0000000000003)
\tlist := []gamehost.Skin{{Theme: 0x0A500000000016F7}, {Theme: 0x0A50000000001C96}, {Theme: 0x0A50000000001D0A}}
\tm := &Match{deps: &Deps{BotSkins: map[uint64][]gamehost.Skin{hero: list}}, seed: 42}
\ta := &Player{account: 1}
\ta.bot = &heroBot{}
\tfirst := m.assignBotSkin(a, hero)
\tif first.Theme == 0 {
\t\tt.Fatal("a bot of a hero with skins got none")
\t}
\tinList := false
\tfor _, s := range list {
\t\tif s.Theme == first.Theme {
\t\t\tinList = true
\t\t}
\t}
\tif !inList {
\t\tt.Fatalf("skin %+v is not one of the hero's %v", first, list)
\t}
\tif again := m.assignBotSkin(a, hero); again != first {
\t\tt.Fatalf("respawn changed the skin from %+v to %+v", first, again)
\t}
\tb := &Player{account: 2}
\tb.bot = &heroBot{}
\tif second := m.assignBotSkin(b, hero); second.Theme == first.Theme {
\t\tt.Fatalf("two bots of the hero got the same skin %+v while three were on offer", first)
\t}
\tif none := m.assignBotSkin(&Player{account: 3, bot: &heroBot{}}, 0x02E00000000000FF); none.Theme != 0 {
\t\tt.Fatalf("a hero with no skins got %+v", none)
\t}
}
'''


def read_text_preserving_newlines(path: Path) -> tuple[str, str]:
    raw = path.read_bytes()
    newline = "\r\n" if b"\r\n" in raw else "\n"
    text = raw.decode("utf-8").replace("\r\n", "\n")
    return text, newline


def write_text_with_newline(path: Path, text: str, newline: str) -> None:
    data = text.replace("\n", newline).encode("utf-8")
    path.write_bytes(data)


def apply_edits(root: Path, dry_run: bool) -> int:
    errors = 0
    total_changed = 0
    for rel, edits in EDITS.items():
        path = root / rel
        if not path.is_file():
            print(f"ERROR missing file: {path}")
            errors += 1
            continue
        text, newline = read_text_preserving_newlines(path)
        original = text
        for old, new in edits:
            if new in text:
                continue  # already applied
            count = text.count(old)
            if count == 0:
                print(f"ERROR {rel}: neither original nor patched text found for block starting {old.splitlines()[0]!r}")
                errors += 1
                break
            if count != 1:
                print(f"ERROR {rel}: block starting {old.splitlines()[0]!r} matches {count} times, expected 1")
                errors += 1
                break
            text = text.replace(old, new, 1)
        if text != original:
            added = removed = 0
            matcher = difflib.SequenceMatcher(None, original.splitlines(), text.splitlines())
            for tag, i1, i2, j1, j2 in matcher.get_opcodes():
                if tag != "equal":
                    removed += i2 - i1
                    added += j2 - j1
            if not dry_run:
                write_text_with_newline(path, text, newline)
            print(f"{'would patch' if dry_run else 'patched'} {rel}: +{added} -{removed} lines")
            total_changed += added + removed
        else:
            print(f"unchanged {rel}")
    test_path = root / NEW_TEST_FILE
    if test_path.exists():
        existing = test_path.read_text(encoding="utf-8", errors="replace").replace("\r\n", "\n")
        if existing == NEW_TEST_CONTENT:
            print(f"unchanged {NEW_TEST_FILE}")
        else:
            print(f"ERROR {NEW_TEST_FILE} exists with different content")
            errors += 1
    else:
        if not dry_run:
            test_path.parent.mkdir(parents=True, exist_ok=True)
            test_path.write_bytes(NEW_TEST_CONTENT.encode("utf-8"))
        new_lines = NEW_TEST_CONTENT.count("\n")
        print(f"{'would create' if dry_run else 'created'} {NEW_TEST_FILE}: +{new_lines} -0 lines")
        total_changed += new_lines
    print(f"{'dry-run: ' if dry_run else ''}{total_changed} changed lines, {errors} error(s)")
    return 1 if errors else 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=Path, default=DEFAULT_ROOT, help="OpenWatch source root (default: vendor/openwatch)")
    parser.add_argument("--dry-run", action="store_true", help="report changes without writing files")
    args = parser.parse_args()
    root = args.root.resolve()
    print(f"target: {root}")
    return apply_edits(root, args.dry_run)


if __name__ == "__main__":
    sys.exit(main())
