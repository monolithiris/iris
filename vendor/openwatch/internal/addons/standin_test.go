// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package addons

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/logx"
)

// The add-ons of these tests are copies of the test program: with the argument standIn it is one.
const standIn = "stand-in"

const buildInfoFile = ".build.info"

func TestMain(m *testing.M) {
	if at := slices.Index(os.Args, standIn); at > 0 {
		if err := actStandIn(os.Args[at+1:]); err != nil {
			fmt.Fprintln(os.Stderr, "stand-in:", err)
			os.Exit(3)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func actStandIn(args []string) error {
	switch args[0] {
	case "tell": // FILE: what this program was given; then it waits for its standard input to close
		dir, _ := os.Getwd()
		raw, _ := json.Marshal(told{Args: os.Args[1:], Env: os.Environ(), Dir: dir})
		if err := os.WriteFile(args[1]+".part", raw, 0o644); err != nil {
			return err
		}
		if err := os.Rename(args[1]+".part", args[1]); err != nil {
			return err
		}
		_, err := io.Copy(io.Discard, os.Stdin)
		return err
	case "stubborn": // [FILE]: ignores the request to end, and writes FILE once it does
		signal.Ignore(os.Interrupt) // how a program is asked to end where there are no job objects
		if len(args) > 1 {
			if err := os.WriteFile(args[1], nil, 0o644); err != nil {
				return err
			}
		}
		time.Sleep(time.Minute)
	case "fail":
		return fmt.Errorf("told to fail")
	case "family": // FILE: starts a child, writes both process ids, stays
		time.Sleep(500 * time.Millisecond) // until this process is in its job
		child := exec.Command(os.Args[0], standIn, "stubborn")
		if err := child.Start(); err != nil {
			return err
		}
		if err := os.WriteFile(args[1], fmt.Appendf(nil, "%d %d\n", os.Getpid(), child.Process.Pid), 0o644); err != nil {
			return err
		}
		time.Sleep(time.Minute)
	case "server": // DIR FILE: starts the add-ons, stays
		New(Config{Dir: args[1], File: args[2], AdminFile: "admin.json", Log: logx.New(io.Discard)}).Start()
		time.Sleep(time.Minute)
	case "print":
		fmt.Println("first")
		fmt.Print("\x1b[31mred\x07\tend\u009b1m\r\n\n   \n")
		fmt.Println(strings.Repeat("x", maxLogLine+10))
		fmt.Fprintln(os.Stderr, "from stderr")
		fmt.Print("last")
	case "data": // MODE GAME OUT
		return standInData(args[1], args[2], args[3])
	default:
		return fmt.Errorf("unknown act %q", args[0])
	}
	return nil
}

type told struct {
	Args, Env []string
	Dir       string
}

func standInData(mode, game, out string) error {
	raw, err := os.ReadFile(filepath.Join(game, buildInfoFile))
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "made.txt"), raw, 0o644); err != nil {
		return err
	}
	if mode == "fail" {
		fmt.Fprintln(os.Stderr, strings.Repeat("e", hookTailData)+" the reason")
		return fmt.Errorf("told to fail")
	}
	return nil
}

func buildInfo(key, version string) string {
	return "Active!DEC:1|Build Key!HEX:16|Version!STRING:0\n1|" + strings.Repeat(key, 32) + "|" + version + "\n"
}

func put(root, rel, content string) error {
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(content), 0o644)
}

type recorder struct {
	mu    sync.Mutex
	lines []string
	seen  func(line string)
}

func (r *recorder) add(mark, format string, args []any) {
	line := mark + fmt.Sprintf(format, args...)
	r.mu.Lock()
	r.lines = append(r.lines, line)
	seen := r.seen
	r.mu.Unlock()
	if seen != nil {
		seen(line)
	}
}

func (r *recorder) Infof(format string, args ...any) { r.add("", format, args) }
func (r *recorder) Warnf(format string, args ...any) { r.add("! ", format, args) }

func (r *recorder) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.lines)
}

func (r *recorder) has(parts ...string) bool {
	return slices.ContainsFunc(r.all(), func(line string) bool {
		return !slices.ContainsFunc(parts, func(p string) bool { return !strings.Contains(line, p) })
	})
}

type bench struct {
	*testing.T
	cfg  Config
	log  *recorder
	root string
}

func newBench(t *testing.T) *bench {
	t.Helper()
	base := t.TempDir()
	b := &bench{T: t, log: &recorder{}, root: filepath.Join(base, "game")}
	b.must(put(b.root, buildInfoFile, buildInfo("a", "1.74.0.0.104319")))
	b.cfg = Config{
		Dir:       filepath.Join(base, "openwatch", "addons"),
		File:      filepath.Join(base, "openwatch", "addons.json"),
		AdminFile: filepath.Join(base, "openwatch", "local", "admin.json"),
		Values:    map[string]string{"game": b.root, "gamedata": b.root, "data": filepath.Join(base, "openwatch", "data")},
		Install:   b.root,
		Log:       b.log,
	}
	b.must(os.MkdirAll(b.cfg.Dir, 0o755))
	return b
}

func (b *bench) must(err error) {
	b.Helper()
	if err != nil {
		b.Fatal(err)
	}
}

func (b *bench) new() *Launcher { return New(b.cfg) }

const toolName = "tool.exe"

func (b *bench) install(name string, m Manifest) {
	b.Helper()
	dir := filepath.Join(b.cfg.Dir, name)
	b.must(os.MkdirAll(dir, 0o755))
	if m.Name == "" {
		m.Name = name
	}
	raw, err := json.Marshal(m)
	b.must(err)
	b.must(os.WriteFile(filepath.Join(dir, ManifestFile), raw, 0o644))
	b.copyTool(filepath.Join(dir, toolName))
}

func (b *bench) copyTool(to string) {
	b.Helper()
	if _, err := os.Stat(to); err == nil {
		return
	}
	self, err := os.Executable()
	b.must(err)
	in, err := os.Open(self)
	b.must(err)
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY, 0o755)
	b.must(err)
	_, err = io.Copy(out, in)
	b.must(err)
	b.must(out.Close())
}

func ordinary(args ...string) Manifest {
	return Manifest{Description: "a program", Command: toolName, Args: append([]string{standIn}, args...)}
}

func hook(args ...string) *Hook {
	return &Hook{Command: toolName, Args: append([]string{standIn}, args...), Timeout: "1m"}
}

func (b *bench) enabled() []string {
	b.Helper()
	list, err := b.new().readEnabled()
	b.must(err)
	var out []string
	for _, e := range list {
		out = append(out, e.Name)
	}
	return out
}

type saved struct {
	dir     bool
	content string
	mod     time.Time
}

type tree map[string]saved

func save(t *testing.T, root string) tree {
	t.Helper()
	out := tree{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		s := saved{dir: d.IsDir()}
		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			s.content = "a link"
		} else if !s.dir {
			raw, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			info, err := os.Stat(p)
			if err != nil {
				return err
			}
			s.content, s.mod = string(raw), info.ModTime()
		}
		out[filepath.ToSlash(rel)] = s
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (s tree) diff(other tree) []string {
	var out []string
	for rel, a := range s {
		if b, ok := other[rel]; !ok {
			out = append(out, "missing "+rel)
		} else if a.dir != b.dir || a.content != b.content {
			out = append(out, "different "+rel)
		}
	}
	for rel := range other {
		if _, ok := s[rel]; !ok {
			out = append(out, "new "+rel)
		}
	}
	slices.Sort(out)
	return out
}

func wantError(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want one with %q", parts)
	}
	for _, p := range parts {
		if !strings.Contains(err.Error(), p) {
			t.Fatalf("the error %q does not say %q", err, p)
		}
	}
}

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("waited too long for ", what)
		}
	}
}

func linkFolder(t *testing.T, target, link string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		return
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v %s", err, out)
	}
}
