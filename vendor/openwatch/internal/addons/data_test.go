// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package addons

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func withData(m Manifest, mode string) Manifest {
	m.Data = hook("data", mode, "{game}", "{out}")
	return m
}

func (b *bench) build(want ...string) map[string]DataResult {
	b.Helper()
	results, err := b.new().BuildData()
	b.must(err)
	out := map[string]DataResult{}
	var names []string
	for _, r := range results {
		if time.Since(r.Made) > time.Minute {
			b.Errorf("%s was made %v", r.Name, r.Made)
		}
		out[r.Name] = r
		names = append(names, r.Name)
	}
	if strings.Join(names, " ") != strings.Join(want, " ") {
		b.Fatalf("results of %q, want %q", names, want)
	}
	return out
}

func TestAddonsFillTheDataPack(t *testing.T) {
	b := newBench(t)
	pack := filepath.Join(b.TempDir(), "pack", "addons")
	if _, err := b.new().BuildData(); err == nil {
		t.Fatal("built into no folder")
	}
	b.cfg.PackAddons = pack
	b.install("good", withData(ordinary("stubborn"), "good"))
	b.install("bad", withData(ordinary("stubborn"), "fail"))
	b.install("plain", ordinary("stubborn"))
	b.install("theirs", withData(ordinary("stubborn"), "good"))
	b.install("off", withData(ordinary("stubborn"), "good"))
	for _, name := range []string{"gone", "bad", "plain", "theirs", "good"} {
		b.must(b.new().setEnabled(name, true))
	}
	for _, name := range []string{"off", "listed", "good"} { // of the last build; "listed" is from before the marks
		b.must(put(pack, name+"/old.txt", "x"))
	}
	b.must(put(pack, PackMarkerPrefix+"off", ""))
	b.must(put(pack, PackMarkerPrefix+"good", ""))
	b.cfg.PackMade = []string{"listed"}
	b.must(put(pack, "theirs/mine.txt", "mine"))
	b.must(put(pack, "Not An Addon/mine.txt", "mine"))

	got := b.build("bad", "theirs", "good")
	if got["good"].Error != "" || !strings.Contains(got["theirs"].Error, "left as it is") {
		t.Errorf("%+v", got)
	}
	if text := got["bad"].Error; !strings.Contains(text, "\n...") || !strings.HasSuffix(text, "the reason\nstand-in: told to fail") {
		t.Errorf("the failure is %q", text)
	}
	files := save(t, pack)
	want := tree{"good": {dir: true}, "good/made.txt": {content: buildInfo("a", "1.74.0.0.104319")},
		PackMarkerPrefix + "good": files[PackMarkerPrefix+"good"], "theirs": {dir: true}, "theirs/mine.txt": {content: "mine"},
		"Not An Addon": {dir: true}, "Not An Addon/mine.txt": {content: "mine"}}
	if d := want.diff(files); len(d) != 0 {
		t.Errorf("the pack: %q", d)
	}

	// Without a game, and with a list that cannot be read.
	b.cfg.Install = ""
	if got := b.build("bad", "theirs", "good"); !strings.Contains(got["good"].Error, "--game") {
		t.Errorf("%+v", got)
	}
	b.cfg.Install = b.root
	b.build("bad", "theirs", "good")
	b.must(os.WriteFile(b.cfg.File, []byte("{"), 0o644))
	if _, err := b.new().BuildData(); err == nil {
		t.Error("built with a list that cannot be read")
	}
	if d := want.diff(save(t, pack)); len(d) != 0 {
		t.Errorf("the pack after that: %q", d)
	}
	b.must(os.Remove(b.cfg.File))
	link := filepath.Join(b.TempDir(), "link")
	linkFolder(t, pack, link)
	b.cfg.PackAddons = link
	if _, err := b.new().BuildData(); err == nil {
		t.Error("built through a link")
	}
}

func TestWhereAnAddonReadsTheGame(t *testing.T) {
	b := newBench(t)
	b.cfg.PackAddons = filepath.Join(b.TempDir(), "addons")
	for _, name := range []string{"data", "nofolder", "nohook"} {
		m := ordinary("stubborn")
		if name != "nohook" {
			m = withData(m, "good")
		}
		b.install(name, m)
	}
	b.must(put(b.cfg.PackAddons, "data/x", ""))
	b.must(put(b.cfg.PackAddons, "nohook/x", ""))
	folder := filepath.Join(b.cfg.PackAddons, "data")
	known := b.cfg.Values
	for _, c := range []struct {
		install, alone bool
		want           map[string]string
	}{
		{true, false, map[string]string{"data": b.root, "nofolder": b.root, "nohook": b.root}},
		{true, true, map[string]string{"data": folder, "nofolder": b.root, "nohook": b.root}},
		{false, false, map[string]string{"data": folder, "nofolder": "", "nohook": ""}},
		{false, true, map[string]string{"data": folder, "nofolder": "", "nohook": ""}},
	} {
		b.cfg.PackAlone, b.cfg.Values = c.alone, known
		if !c.install {
			b.cfg.Values = map[string]string{"data": known["data"]}
		}
		for name, want := range c.want {
			a, err := b.new().accept(name)
			b.must(err)
			if got := b.new().gameData(a); got != want {
				t.Errorf("%+v: %s reads %q, want %q", c, name, got, want)
			}
		}
		if _, set := b.cfg.Values["gamedata"]; set != c.install {
			t.Error("the configured values changed")
		}
	}
}
