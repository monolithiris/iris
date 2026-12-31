// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package selfupdate

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const pack = "windows-gui"

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, content := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// serve is a downloads folder with a release of this version and zip, signed by key; the package trusts trusted.
func serve(t *testing.T, version string, content []byte, key ed25519.PrivateKey, trusted ed25519.PublicKey) *Release {
	t.Helper()
	sum := sha256.Sum256(content)
	r := Release{Version: version, Zip: version + "/l.zip", Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:])}
	list, err := Sign(key, r)
	if err != nil {
		t.Fatal(err)
	}
	zipPath := "/" + r.Zip // a case may change r after this
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/" + ManifestName:
			w.Write(list)
		case zipPath:
			w.Write(content)
		default:
			http.NotFound(w, q)
		}
	}))
	oldURL, oldKey := URL, Key
	URL, Key = s.URL+"/", base64.StdEncoding.EncodeToString(trusted)
	t.Cleanup(func() { s.Close(); URL, Key = oldURL, oldKey })
	return &r
}

func newKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return public, private
}

// Catches: an update to an older or the same release (a list kept from before would take a fix back), to or from a build that
// is no release, and versions compared as text.
func TestOnlyANewerReleaseIsOffered(t *testing.T) {
	public, private := newKey(t)
	for _, c := range []struct {
		have, offered string
		want          bool
	}{
		{"v0.0.13", "v0.0.14", true}, {"v0.0.9", "v0.0.10", true}, {"v0.9.9", "v1.0.0", true},
		{"v0.0.14", "v0.0.14", false}, {"v0.0.14", "v0.0.13", false}, {"v0.1.0", "v0.0.99", false},
		{"", "v0.0.14", false}, {"v0.0.14-alpha.1", "v0.0.14", false},
	} {
		serve(t, c.offered, []byte("zip"), private, public)
		r, err := Check(context.Background(), c.have)
		if err != nil || (r != nil) != c.want {
			t.Errorf("have %q, offered %q: %v, %v; want an update: %v", c.have, c.offered, r, err, c.want)
		}
	}
	if _, err := Sign(private, Release{Version: "v0.0.14-alpha.1"}); err == nil {
		t.Error("a pre-release was signed as an update")
	}
}

// Catches: a list that someone with write access to the downloads folder made or changed.
func TestAListOfAnotherKeyOrAChangedOneIsRefused(t *testing.T) {
	public, private := newKey(t)
	_, other := newKey(t)
	serve(t, "v0.0.14", []byte("zip"), other, public)
	if r, err := Check(context.Background(), "v0.0.13"); err == nil || r != nil {
		t.Errorf("a list of another key was taken: %v", r)
	}
	list, _ := Sign(private, Release{Version: "v0.0.14", Zip: "a", Size: 1})
	var changed []byte
	for i := range list { // each changed byte breaks the JSON, the base64 or the signature
		changed = append(changed[:0], list...)
		changed[i] ^= 1
		if r, err := verify(public, changed); err == nil && (r.Version != "v0.0.14" || r.Zip != "a" || r.Size != 1) {
			t.Fatalf("byte %d changed: %+v was taken", i, r)
		}
	}
}

// Catches: a program with no update address asking for one, and an error that shows the address (it may hold a share's token).
func TestNoAddressNoUpdateAndNoTokenInErrors(t *testing.T) {
	if r, err := Check(context.Background(), "v0.0.13"); r != nil || err != nil {
		t.Errorf("a build without an address: %v, %v", r, err)
	}
	public, private := newKey(t)
	serve(t, "v0.0.14", []byte("zip"), private, public)
	for _, url := range []string{"http://secret@127.0.0.1:1", "http://secret@[broken", URL + "nothing/secret"} {
		URL = url
		if _, err := Check(context.Background(), "v0.0.13"); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", url, err)
		}
	}
}

func folder(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func holds(t *testing.T, dir string, want map[string]string) {
	t.Helper()
	got := map[string]string{}
	filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			raw, _ := os.ReadFile(path)
			name, _ := filepath.Rel(dir, path)
			got[filepath.ToSlash(name)] = string(raw)
		}
		return err
	})
	for name, content := range want {
		if got[name] != content {
			t.Errorf("%s holds %q, want %q", name, got[name], content)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("%s was left there", name)
		}
	}
}

// Catches: files of the other folders of the zip, the player's own files touched, and leftovers after the next start.
func TestAnUpdateReplacesTheLaunchersFiles(t *testing.T) {
	public, private := newKey(t)
	r := serve(t, "v0.0.14", zipOf(t, map[string]string{"README.txt": "x", "other/a.exe": "x", pack + "/a.exe": "new", pack + "/data/s.json": "new", pack + "/data/more.json": "new"}), private, public)
	dir := folder(t, map[string]string{"a.exe": "old", "data/s.json": "old", "mine.txt": "mine"})
	last := 0.0
	if err := Install(context.Background(), *r, pack, dir, func(share float64) { last = share }); err != nil {
		t.Fatal(err)
	}
	if last != 1 {
		t.Errorf("the progress ended at %v", last)
	}
	CleanUp(dir)
	holds(t, dir, map[string]string{"a.exe": "new", "data/s.json": "new", "data/more.json": "new", "mine.txt": "mine"})
}

// Catches: a launcher left broken by an update that fails: a damaged download, one of the wrong size, a zip that reaches
// outside its folder, or has nothing for this launcher.
func TestAFailedUpdateLeavesTheLauncherAsItWas(t *testing.T) {
	public, private := newKey(t)
	before := map[string]string{"a.exe": "old", "z/keep.txt": "old"}
	good := zipOf(t, map[string]string{pack + "/a.exe": "new"})
	for name, c := range map[string]struct {
		content []byte
		change  func(*Release)
	}{
		"damaged":     {good, func(r *Release) { r.SHA256 = strings.Repeat("0", 64) }},
		"too long":    {good, func(r *Release) { r.Size-- }},
		"too short":   {good, func(r *Release) { r.Size++ }},
		"missing":     {good, func(r *Release) { r.Zip = "none.zip" }},
		"no zip":      {[]byte("not a zip"), nil},
		"outside":     {zipOf(t, map[string]string{pack + "/a.exe": "new", pack + "/../../b.exe": "new"}), nil},
		"other files": {zipOf(t, map[string]string{"linux/a": "new"}), nil},
	} {
		t.Run(name, func(t *testing.T) {
			r := serve(t, "v0.0.14", c.content, private, public)
			if c.change != nil {
				c.change(r)
			}
			dir := folder(t, before)
			err := Install(context.Background(), *r, pack, dir, nil)
			if err == nil {
				t.Fatal("it was installed")
			}
			holds(t, dir, before)
		})
	}
}

// Catches: an update that undoes itself wrongly when a later file cannot be moved.
func TestASwapThatBreaksOffPutsBackWhatItMoved(t *testing.T) {
	dir, from := folder(t, map[string]string{"a": "old", "b": "old"}), folder(t, map[string]string{"a": "new", "new": "new"})
	if err := swap([]string{"a", "new", "b"}, from, dir); err == nil { // from has no b
		t.Fatal("a missing file was swapped in")
	}
	holds(t, dir, map[string]string{"a": "old", "b": "old"})
}

// Catches: a program that cannot replace itself while it runs. The test program is copied, run, and told to update its folder.
func TestAProgramReplacesItselfWhileItRuns(t *testing.T) {
	const childDir = "SELFUPDATE_TEST_DIR"
	if dir := os.Getenv(childDir); dir != "" {
		from := filepath.Join(dir, "from")
		if err := swap([]string{filepath.Base(os.Args[0])}, from, dir); err != nil {
			t.Fatal(err)
		}
		return
	}
	self, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	name := "program"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	dir := folder(t, map[string]string{"from/" + name: "new"})
	program := filepath.Join(dir, name)
	if err := os.WriteFile(program, self, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(program, "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), childDir+"="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	CleanUp(dir)
	os.Remove(filepath.Join(dir, "from"))
	holds(t, dir, map[string]string{name: "new"})
}

func TestUpdateRedirectSchemesAndLimit(t *testing.T) {
	secure, _ := http.NewRequest("GET", "https://updates.example/release", nil)
	plain, _ := http.NewRequest("GET", "http://updates.example/release", nil)
	check := updateHTTPClient.CheckRedirect
	if check(secure, []*http.Request{secure}) != nil {
		t.Fatal("HTTPS redirect rejected")
	}
	if check(plain, []*http.Request{secure}) == nil {
		t.Fatal("HTTPS downgrade accepted")
	}
	if check(plain, []*http.Request{plain, secure}) == nil {
		t.Fatal("downgrade after upgrade accepted")
	}
	if check(secure, make([]*http.Request, 10)) == nil {
		t.Fatal("redirect limit ignored")
	}
}

func TestCleanUpStopsBeforeThirdSubdirectory(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{"a/b", "a/b/c"} {
		dir := filepath.Join(root, rel)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "client"+oldSuffix), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	CleanUp(root)
	if _, err := os.Stat(filepath.Join(root, "a/b/client"+oldSuffix)); !os.IsNotExist(err) {
		t.Fatal("stale file at depth two remains")
	}
	if _, err := os.Stat(filepath.Join(root, "a/b/c/client"+oldSuffix)); err != nil {
		t.Fatal(err)
	}
}

func TestSignedFeedRedirectPersistsAndFollowsAfterOldHostCloses(t *testing.T) {
	public, private := newKey(t)
	zipContent := zipOf(t, map[string]string{pack + "/a.exe": "from-new-host"})
	sum := sha256.Sum256(zipContent)
	newManifest, err := Sign(private, Release{
		Version: "v0.2.0",
		Zip:     "v0.2.0/l.zip",
		Size:    int64(len(zipContent)),
		SHA256:  hex.EncodeToString(sum[:]),
	})
	if err != nil {
		t.Fatal(err)
	}
	newSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/" + ManifestName:
			w.Write(newManifest)
		case "/v0.2.0/l.zip":
			w.Write(zipContent)
		default:
			http.NotFound(w, q)
		}
	}))
	defer newSrv.Close()

	redirectManifest, err := Sign(private, Release{Version: "v0.1.0", FeedURL: newSrv.URL})
	if err != nil {
		t.Fatal(err)
	}
	oldSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/"+ManifestName {
			w.Write(redirectManifest)
			return
		}
		http.NotFound(w, q)
	}))
	oldURL, oldKey := URL, Key
	URL, Key = oldSrv.URL, base64.StdEncoding.EncodeToString(public)
	t.Cleanup(func() { oldSrv.Close(); URL, Key = oldURL, oldKey })

	stateDir := t.TempDir()
	r, err := CheckFrom(context.Background(), "v0.1.0", stateDir)
	if err != nil || r == nil || r.Version != "v0.2.0" {
		t.Fatalf("first CheckFrom across redirect: %+v, %v", r, err)
	}
	dir := folder(t, map[string]string{"a.exe": "old"})
	if err := Install(context.Background(), *r, pack, dir, nil); err != nil {
		t.Fatalf("Install from redirected feed: %v", err)
	}
	CleanUp(dir)
	holds(t, dir, map[string]string{"a.exe": "from-new-host"})

	// Shut down the old VPS completely; the next check must go straight to newSrv via update-feed.json.
	oldSrv.Close()
	r2, err := CheckFrom(context.Background(), "v0.1.0", stateDir)
	if err != nil || r2 == nil || r2.Version != "v0.2.0" {
		t.Fatalf("CheckFrom after old host closed: %+v, %v", r2, err)
	}

	// Tampered update-feed.json is ignored (falls back to built-in URL, which is now closed -> error).
	feedPath := filepath.Join(stateDir, feedFileName)
	raw, _ := os.ReadFile(feedPath)
	raw[len(raw)-3] ^= 1
	_ = os.WriteFile(feedPath, raw, 0o600)
	if r3, err := CheckFrom(context.Background(), "v0.1.0", stateDir); err == nil || r3 != nil {
		t.Fatalf("tampered update-feed.json was accepted: %+v, %v", r3, err)
	}
}

func TestAbsoluteZipURLAndHTTPSDowngradeRefusal(t *testing.T) {
	public, private := newKey(t)
	zipContent := zipOf(t, map[string]string{pack + "/a.exe": "mirror"})
	sum := sha256.Sum256(zipContent)
	mirrorSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/dl/release.zip" {
			w.Write(zipContent)
			return
		}
		http.NotFound(w, q)
	}))
	defer mirrorSrv.Close()

	manifest, err := Sign(private, Release{
		Version: "v0.2.0",
		Zip:     mirrorSrv.URL + "/dl/release.zip",
		Size:    int64(len(zipContent)),
		SHA256:  hex.EncodeToString(sum[:]),
	})
	if err != nil {
		t.Fatal(err)
	}
	feedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/"+ManifestName {
			w.Write(manifest)
			return
		}
		http.NotFound(w, q)
	}))
	defer feedSrv.Close()

	oldURL, oldKey := URL, Key
	URL, Key = feedSrv.URL, base64.StdEncoding.EncodeToString(public)
	t.Cleanup(func() { URL, Key = oldURL, oldKey })

	r, err := CheckFrom(context.Background(), "v0.1.0", t.TempDir())
	if err != nil || r == nil {
		t.Fatalf("CheckFrom with absolute zip URL: %+v, %v", r, err)
	}
	dir := folder(t, map[string]string{"a.exe": "old"})
	if err := Install(context.Background(), *r, pack, dir, nil); err != nil {
		t.Fatalf("Install from absolute zip URL: %v", err)
	}
	CleanUp(dir)
	holds(t, dir, map[string]string{"a.exe": "mirror"})

	if _, err := validTargetURL("http://downgrade.example/a", "https://secure.example/"); err == nil {
		t.Fatal("HTTPS->HTTP downgrade allowed in validTargetURL")
	}
	if _, err := validTargetURL("https://upgrade.example/a", "http://plain.example/"); err != nil {
		t.Fatalf("HTTP->HTTPS upgrade rejected: %v", err)
	}
}

func TestSignedServerListSyncCacheRedirectAndValidation(t *testing.T) {
	public, private := newKey(t)
	_, other := newKey(t)

	// Server-list-only manifest works with empty Version and even when launcher is an untagged dev build.
	serversA := []ServerEntry{
		{Address: "na-east.example:13726", Label: "NA East"},
		{Address: "eu-central.example:13726", Label: "EU Central"},
	}
	listA, err := Sign(private, Release{Servers: serversA})
	if err != nil {
		t.Fatalf("Sign server-list-only: %v", err)
	}
	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/"+ManifestName {
			w.Write(listA)
			return
		}
		http.NotFound(w, q)
	}))
	defer srvA.Close()

	oldURL, oldKey := URL, Key
	URL, Key = srvA.URL, base64.StdEncoding.EncodeToString(public)
	t.Cleanup(func() { URL, Key = oldURL, oldKey })

	stateDir := t.TempDir()
	res, err := SyncFrom(context.Background(), "", stateDir)
	if err != nil || res == nil {
		t.Fatalf("SyncFrom untagged build: %+v, %v", res, err)
	}
	if res.Release != nil || !res.HasServers || len(res.Servers) != 2 || res.Servers[0].Address != "na-east.example:13726" {
		t.Fatalf("unexpected SyncResult: %+v", res)
	}

	// Offline verified cache returns the same servers.
	cached, ok := LoadCachedServers(stateDir)
	if !ok || len(cached) != 2 || cached[1].Label != "EU Central" {
		t.Fatalf("LoadCachedServers: %+v, ok=%v", cached, ok)
	}

	// Tampering with synced-servers.json causes LoadCachedServers to reject it.
	cachePath := filepath.Join(stateDir, syncedServersFileName)
	raw, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-3] ^= 1
	if err := os.WriteFile(cachePath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if bad, ok := LoadCachedServers(stateDir); ok || bad != nil {
		t.Fatalf("tampered synced-servers.json accepted: %+v, ok=%v", bad, ok)
	}

	// Signed feed_url redirect migrates to srvB which serves both a newer release AND updated servers.
	zipContent := zipOf(t, map[string]string{pack + "/a.exe": "v2"})
	sum := sha256.Sum256(zipContent)
	listB, err := Sign(private, Release{
		Version: "v1.1.0",
		Zip:     "v1.1.0/l.zip",
		Size:    int64(len(zipContent)),
		SHA256:  hex.EncodeToString(sum[:]),
		Servers: []ServerEntry{{Address: "new-vps.example:13726", Label: "New Host"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/"+ManifestName {
			w.Write(listB)
			return
		}
		http.NotFound(w, q)
	}))
	defer srvB.Close()

	listA, err = Sign(private, Release{FeedURL: srvB.URL})
	if err != nil {
		t.Fatal(err)
	}
	res2, err := SyncFrom(context.Background(), "v1.0.0", stateDir)
	if err != nil || res2 == nil || res2.Release == nil || res2.Release.Version != "v1.1.0" {
		t.Fatalf("SyncFrom across redirect: %+v, %v", res2, err)
	}
	if !res2.HasServers || len(res2.Servers) != 1 || res2.Servers[0].Address != "new-vps.example:13726" {
		t.Fatalf("SyncFrom redirect servers: %+v", res2.Servers)
	}
	// ClearServers manifest clears cached servers cleanly.
	listB, err = Sign(private, Release{ClearServers: true})
	if err != nil {
		t.Fatal(err)
	}
	res3, err := SyncFrom(context.Background(), "v1.1.0", stateDir)
	if err != nil || !res3.HasServers || !res3.ClearServers || len(res3.Servers) != 0 {
		t.Fatalf("ClearServers sync: %+v, %v", res3, err)
	}
	if cleared, ok := LoadCachedServers(stateDir); !ok || len(cleared) != 0 {
		t.Fatalf("LoadCachedServers after clear: %+v, ok=%v", cleared, ok)
	}

	// Forged signature and invalid server entries are rejected.
	forged, err := Sign(other, Release{Servers: serversA})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verify(public, forged); err == nil {
		t.Fatal("forged server-list manifest accepted")
	}
	if _, err := Sign(private, Release{Servers: []ServerEntry{{Address: "bad host:13726"}}}); err == nil {
		t.Fatal("server address with space accepted")
	}
	if _, err := Sign(private, Release{Servers: []ServerEntry{{Address: "ok.example:13726", Label: "bad\nlabel"}}}); err == nil {
		t.Fatal("server label with newline accepted")
	}
	tooMany := make([]ServerEntry, MaxServers+1)
	for i := range tooMany {
		tooMany[i] = ServerEntry{Address: "s.example:13726"}
	}
	if _, err := Sign(private, Release{Servers: tooMany}); err == nil {
		t.Fatal("manifest exceeding MaxServers accepted")
	}
}

func TestSignedMinServerVersionSyncsAndCaches(t *testing.T) {
	public, private := newKey(t)
	if _, err := Sign(private, Release{MinServerVersion: "not-a-version"}); err == nil {
		t.Fatal("invalid min_server_version accepted by Sign")
	}
	manifest, err := Sign(private, Release{
		MinServerVersion: "v1.2.0",
		Servers:          []ServerEntry{{Address: "play.example:13726", Label: "Play"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/"+ManifestName {
			w.Write(manifest)
			return
		}
		http.NotFound(w, q)
	}))
	oldURL, oldKey := URL, Key
	URL, Key = srv.URL, base64.StdEncoding.EncodeToString(public)
	t.Cleanup(func() { srv.Close(); URL, Key = oldURL, oldKey })

	stateDir := t.TempDir()
	res, err := SyncFrom(context.Background(), "v1.0.0", stateDir)
	if err != nil || res == nil || res.MinServerVersion != "v1.2.0" {
		t.Fatalf("SyncFrom MinServerVersion: %+v, %v", res, err)
	}
	srv.Close()
	if got := LoadCachedMinServerVersion(stateDir); got != "v1.2.0" {
		t.Fatalf("LoadCachedMinServerVersion = %q, want v1.2.0", got)
	}
}
