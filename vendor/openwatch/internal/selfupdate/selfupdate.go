// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package selfupdate replaces the launcher's files with those of a newer release (#176). The downloads folder holds
// latest.json, which names the newest release's zip with its size and SHA-256 and is signed with the project's Ed25519 key.
// The launcher has the public key built in, so whoever can write to the downloads folder still cannot give players a program.
package selfupdate

import (
	"archive/zip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Where the updates are and the key that signs them (base64), stamped in by tools/build.py for a release. A program built
// without them never updates.
var (
	URL string
	Key string
)

// ManifestName is the file of the downloads folder that names the newest release.
const ManifestName = "latest.json"

// MaxServers is the maximum number of community servers accepted from a signed feed manifest.
const MaxServers = 64

const (
	maxManifest           = 64 << 10
	maxZip                = 512 << 20
	maxFiles              = 512 << 20 // of the unpacked files together
	maxFeedHops           = 3
	maxServerAddressLen   = 256
	maxServerLabelLen     = 128
	stageName             = ".update"
	oldSuffix             = ".old-update"
	feedFileName          = "update-feed.json"
	syncedServersFileName = "synced-servers.json"
)

// ServerEntry is one community server advertised by a signed feed manifest.
type ServerEntry struct {
	Address string `json:"address"`
	Label   string `json:"label,omitempty"`
}

// Release is what latest.json says of the newest release and/or synced server list. Zip is its path under the
// downloads folder (or an explicit http/https URL). FeedURL, when set in a signed manifest, redirects future
// checks to a new feed folder. Servers, when non-empty (or paired with ClearServers), updates the launcher's
// verified community server list. MinServerVersion optionally sets the recommended minimum server release version
// so launchers can warn players when a server is out of date.
type Release struct {
	Version          string        `json:"version,omitempty"`
	Zip              string        `json:"zip,omitempty"`
	Size             int64         `json:"size,omitempty"`
	SHA256           string        `json:"sha256,omitempty"`
	FeedURL          string        `json:"feed_url,omitempty"`
	MinServerVersion string        `json:"min_server_version,omitempty"`
	Servers          []ServerEntry `json:"servers,omitempty"`
	ClearServers     bool          `json:"clear_servers,omitempty"`
	sourceURL        string
}

// SyncResult is the verified outcome of polling the signed update and server-list feed.
type SyncResult struct {
	Release          *Release
	Servers          []ServerEntry
	HasServers       bool
	ClearServers     bool
	MinServerVersion string
	FeedURL          string
}

// Configured reports whether this binary was built with a signed update/server-list feed URL and public key.
func Configured() bool {
	return URL != "" && Key != ""
}

// savedFeed caches a verified signed feed redirect locally under stateDir, tied to the built-in Origin URL so a newly
// pushed launcher built with a fresh OW_UPDATE_URL takes precedence over an older redirect.
type savedFeed struct {
	Origin   string `json:"origin"`
	Envelope []byte `json:"envelope"`
}

// envelope is latest.json: the release as the bytes that were signed, and their signature.
type envelope struct {
	Release   []byte `json:"release"`
	Signature []byte `json:"signature"`
}

func validateServers(servers []ServerEntry) error {
	if len(servers) > MaxServers {
		return fmt.Errorf("too many servers in feed (%d, max %d)", len(servers), MaxServers)
	}
	for i, s := range servers {
		addr := strings.TrimSpace(s.Address)
		if addr == "" || len(addr) > maxServerAddressLen || addr != s.Address {
			return fmt.Errorf("server[%d] address is empty, padded, or too long", i)
		}
		for _, r := range addr {
			if unicode.IsControl(r) || unicode.IsSpace(r) {
				return fmt.Errorf("server[%d] address contains control or space characters", i)
			}
		}
		if len(s.Label) > maxServerLabelLen {
			return fmt.Errorf("server[%d] label is too long", i)
		}
		for _, r := range s.Label {
			if unicode.IsControl(r) {
				return fmt.Errorf("server[%d] label contains control characters", i)
			}
		}
	}
	return nil
}

// Sign makes the content of latest.json.
func Sign(key ed25519.PrivateKey, r Release) ([]byte, error) {
	if r.Version != "" || r.Zip != "" {
		if _, ok := parse(r.Version); !ok {
			return nil, fmt.Errorf("version %q is not vMAJOR.MINOR.PATCH", r.Version)
		}
	}
	if r.MinServerVersion != "" {
		if _, ok := parse(r.MinServerVersion); !ok {
			return nil, fmt.Errorf("min_server_version %q is not vMAJOR.MINOR.PATCH", r.MinServerVersion)
		}
	}
	if r.FeedURL != "" {
		if _, err := validTargetURL(r.FeedURL, ""); err != nil {
			return nil, fmt.Errorf("feed_url %q: %w", r.FeedURL, err)
		}
	}
	if err := validateServers(r.Servers); err != nil {
		return nil, err
	}
	if r.Zip == "" && r.FeedURL == "" && len(r.Servers) == 0 && !r.ClearServers && r.MinServerVersion == "" {
		return nil, errors.New("manifest must specify zip, feed_url, servers, or min_server_version")
	}
	if r.Zip != "" && (r.Size <= 0 || r.Size > maxZip) {
		return nil, fmt.Errorf("release size %d is out of range", r.Size)
	}
	if isAbsoluteHTTP(r.Zip) {
		if _, err := validTargetURL(r.Zip, ""); err != nil {
			return nil, fmt.Errorf("zip %q: %w", r.Zip, err)
		}
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	return json.Marshal(envelope{Release: raw, Signature: ed25519.Sign(key, raw)})
}

func verify(key ed25519.PublicKey, content []byte) (Release, error) {
	var e envelope
	var r Release
	if err := json.Unmarshal(content, &e); err != nil {
		return r, fmt.Errorf("the update list cannot be read: %w", err)
	}
	if !ed25519.Verify(key, e.Release, e.Signature) {
		return r, errors.New("the update list is not signed by OpenWatch")
	}
	if err := json.Unmarshal(e.Release, &r); err != nil {
		return r, fmt.Errorf("the update list cannot be read: %w", err)
	}
	if err := validateServers(r.Servers); err != nil {
		return r, fmt.Errorf("the update list is invalid: %w", err)
	}
	if r.MinServerVersion != "" {
		if _, ok := parse(r.MinServerVersion); !ok {
			return r, fmt.Errorf("the update list has an invalid minimum server version %q", r.MinServerVersion)
		}
	}
	if r.Zip != "" {
		if r.Size <= 0 || r.Size > maxZip {
			return r, fmt.Errorf("the update has an impossible size, %d bytes", r.Size)
		}
	} else if r.FeedURL == "" && len(r.Servers) == 0 && !r.ClearServers && r.MinServerVersion == "" {
		return r, errors.New("the update list has no download, redirect, or server list")
	}
	return r, nil
}

// parse reads vMAJOR.MINOR.PATCH. A pre-release is none: it neither updates nor is offered.
func parse(version string) (v [3]int, ok bool) {
	parts := strings.Split(strings.TrimPrefix(version, "v"), ".")
	if !strings.HasPrefix(version, "v") || len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || strconv.Itoa(n) != p {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// newer reports whether version a comes after b; false when either is no release.
func newer(a, b string) bool {
	va, ok := parse(a)
	vb, ok2 := parse(b)
	if !ok || !ok2 {
		return false
	}
	for i := range va {
		if va[i] != vb[i] {
			return va[i] > vb[i]
		}
	}
	return false
}

// Check asks the downloads folder for a release newer than current, this program's own. nil: there is none, or this program
// does not update (no URL or key, or current is no release).
func Check(ctx context.Context, current string) (*Release, error) {
	return CheckFrom(ctx, current, "")
}

// CheckFrom is Check with a writable stateDir where verified signed feed_url redirects are persisted across launches.
func CheckFrom(ctx context.Context, current, stateDir string) (*Release, error) {
	if _, release := parse(current); !release || URL == "" || Key == "" {
		return nil, nil
	}
	res, err := SyncFrom(ctx, current, stateDir)
	if err != nil || res == nil {
		return nil, err
	}
	return res.Release, nil
}

// SyncFrom polls the configured signed feed for both launcher updates (when current is a valid release version and
// a newer release is advertised) and signed community server lists. Verified feed_url redirects and server lists are
// persisted under stateDir, tied to the built-in Origin URL so a newly built launcher takes precedence.
func SyncFrom(ctx context.Context, current, stateDir string) (*SyncResult, error) {
	if URL == "" || Key == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(Key)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("the launcher's update key is broken")
	}
	base := URL
	if saved := loadSavedFeed(stateDir, URL, key); saved != "" {
		base = saved
	}
	seen := map[string]bool{}
	for hop := 0; hop < maxFeedHops; hop++ {
		if seen[base] {
			return nil, errors.New("the update feed redirect looped")
		}
		seen[base] = true
		body, err := getFrom(ctx, base, ManifestName)
		if err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(io.LimitReader(body, maxManifest))
		body.Close()
		if err != nil {
			return nil, err
		}
		r, err := verify(key, raw)
		if err != nil {
			return nil, err
		}
		if r.FeedURL != "" {
			next, err := validTargetURL(r.FeedURL, base)
			if err != nil {
				return nil, err
			}
			if next != base {
				saveEnvelope(stateDir, feedFileName, URL, raw)
				if r.Zip == "" || !newer(r.Version, current) {
					base = next
					continue
				}
			}
		}
		res := &SyncResult{FeedURL: base, MinServerVersion: r.MinServerVersion}
		if len(r.Servers) > 0 || r.ClearServers {
			res.HasServers = true
			res.ClearServers = r.ClearServers
			if len(r.Servers) > 0 {
				res.Servers = slices.Clone(r.Servers)
			}
			saveEnvelope(stateDir, syncedServersFileName, URL, raw)
		} else if r.MinServerVersion != "" {
			saveEnvelope(stateDir, syncedServersFileName, URL, raw)
		}
		if r.Zip != "" && newer(r.Version, current) {
			r.sourceURL = base
			rel := r
			res.Release = &rel
		}
		return res, nil
	}
	return nil, errors.New("too many update feed redirects")
}

// LoadCachedMinServerVersion returns the last verified min_server_version cached in stateDir for the current URL and Key.
func LoadCachedMinServerVersion(stateDir string) string {
	if stateDir == "" || URL == "" || Key == "" {
		return ""
	}
	key, err := base64.StdEncoding.DecodeString(Key)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(stateDir, syncedServersFileName))
	if err != nil {
		return ""
	}
	var sf savedFeed
	if err := json.Unmarshal(raw, &sf); err != nil || sf.Origin != URL {
		return ""
	}
	r, err := verify(key, sf.Envelope)
	if err != nil {
		return ""
	}
	return r.MinServerVersion
}

// LoadCachedServers loads the last verified server list cached in stateDir for the current built-in URL and Key.
// Returns (nil, false) when unconfigured, missing, tampered, or belonging to a different built-in Origin URL.
func LoadCachedServers(stateDir string) ([]ServerEntry, bool) {
	if stateDir == "" || URL == "" || Key == "" {
		return nil, false
	}
	key, err := base64.StdEncoding.DecodeString(Key)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, false
	}
	raw, err := os.ReadFile(filepath.Join(stateDir, syncedServersFileName))
	if err != nil {
		return nil, false
	}
	var sf savedFeed
	if err := json.Unmarshal(raw, &sf); err != nil || sf.Origin != URL {
		return nil, false
	}
	r, err := verify(key, sf.Envelope)
	if err != nil || (len(r.Servers) == 0 && !r.ClearServers) {
		return nil, false
	}
	if len(r.Servers) == 0 {
		return nil, true
	}
	return slices.Clone(r.Servers), true
}

func isAbsoluteHTTP(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

func validTargetURL(raw, base string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil {
		return "", errors.New("the launcher's update address is broken")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errors.New("the launcher's update address is broken")
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(base)), "https://") && scheme != "https" {
		return "", errors.New("refusing HTTPS downgrade redirect")
	}
	return u.String(), nil
}

func loadSavedFeed(stateDir, origin string, key ed25519.PublicKey) string {
	if stateDir == "" || origin == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(stateDir, feedFileName))
	if err != nil {
		return ""
	}
	var sf savedFeed
	if err := json.Unmarshal(raw, &sf); err != nil || sf.Origin != origin {
		return ""
	}
	r, err := verify(key, sf.Envelope)
	if err != nil || r.FeedURL == "" {
		return ""
	}
	next, err := validTargetURL(r.FeedURL, origin)
	if err != nil {
		return ""
	}
	return next
}

func saveEnvelope(stateDir, fileName, origin string, envBytes []byte) {
	if stateDir == "" || origin == "" {
		return
	}
	raw, err := json.Marshal(savedFeed{Origin: origin, Envelope: envBytes})
	if err != nil {
		return
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return
	}
	tmp, err := os.CreateTemp(stateDir, "."+fileName+"-*.tmp")
	if err != nil {
		return
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return
	}
	if err := tmp.Chmod(0o600); err != nil {
		// Windows ignores Unix chmod; best-effort on POSIX.
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return
	}
	dest := filepath.Join(stateDir, fileName)
	_ = os.Remove(dest)
	if err := os.Rename(tmpPath, dest); err != nil {
		os.Remove(tmpPath)
	}
}

var updateHTTPClient = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		if len(via) > 0 && strings.EqualFold(via[len(via)-1].URL.Scheme, "https") && !strings.EqualFold(req.URL.Scheme, "https") {
			return errors.New("refusing HTTPS downgrade redirect")
		}
		return nil
	},
}

// getFrom opens a file relative to base (or an absolute http/https target). An error never shows the URL, which may hold a share's token.
func getFrom(ctx context.Context, base, name string) (io.ReadCloser, error) {
	target := strings.TrimSuffix(base, "/") + "/" + strings.TrimPrefix(name, "/")
	if isAbsoluteHTTP(name) {
		checked, err := validTargetURL(name, base)
		if err != nil {
			return nil, err
		}
		target = checked
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, errors.New("the launcher's update address is broken")
	}
	resp, err := updateHTTPClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, errors.New("the update server did not answer in time")
		}
		return nil, errors.New("the update server cannot be reached")
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("the update server answered %s", resp.Status)
	}
	return resp.Body, nil
}

// Install downloads the release and puts the files of the zip's folder in dir, in place of those there. progress is told the
// share downloaded. Nothing in dir changes before every file is checked and unpacked, and a failure puts back what was there.
// A program that runs from dir goes on running from its renamed file, which CleanUp deletes at the next start.
func Install(ctx context.Context, r Release, folder, dir string, progress func(share float64)) error {
	stage := filepath.Join(dir, stageName)
	if err := os.RemoveAll(stage); err != nil {
		return err
	}
	if err := os.Mkdir(stage, 0o755); err != nil {
		return fmt.Errorf("the launcher's folder cannot be written: %w", err)
	}
	defer os.RemoveAll(stage)
	zipPath := filepath.Join(stage, "release.zip")
	if err := download(ctx, r, zipPath, progress); err != nil {
		return err
	}
	files, err := unpack(zipPath, folder, filepath.Join(stage, "files"))
	if err != nil {
		return err
	}
	return swap(files, filepath.Join(stage, "files"), dir)
}

func download(ctx context.Context, r Release, path string, progress func(float64)) error {
	base := r.sourceURL
	if base == "" {
		base = URL
	}
	body, err := getFrom(ctx, base, r.Zip)
	if err != nil {
		return err
	}
	defer body.Close()
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, sum, &meter{total: r.Size, tell: progress}), io.LimitReader(body, r.Size+1))
	if err != nil {
		return fmt.Errorf("the update's download broke off: %w", err)
	}
	if n != r.Size || hex.EncodeToString(sum.Sum(nil)) != r.SHA256 {
		return errors.New("the downloaded update is damaged")
	}
	return f.Close()
}

type meter struct {
	done, total int64
	tell        func(float64)
}

func (m *meter) Write(p []byte) (int, error) {
	m.done += int64(len(p))
	if m.tell != nil {
		m.tell(min(1, float64(m.done)/float64(m.total)))
	}
	return len(p), nil
}

// unpack writes the files of the zip's folder under to and returns their paths there.
func unpack(zipPath, folder, to string) ([]string, error) {
	z, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("the update cannot be unpacked: %w", err)
	}
	defer z.Close()
	var files []string
	left := int64(maxFiles)
	for _, f := range z.File {
		name, in := strings.CutPrefix(f.Name, folder+"/")
		if !in || name == "" || strings.HasSuffix(name, "/") {
			continue
		}
		local, err := filepath.Localize(name)
		if err != nil {
			return nil, fmt.Errorf("the update names a file outside its folder: %q", f.Name)
		}
		n, err := unpackFile(f, filepath.Join(to, local), left)
		if err != nil {
			return nil, err
		}
		left -= n
		files = append(files, local)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("the update has no files for this launcher (%s)", folder)
	}
	return files, nil
}

func unpackFile(f *zip.File, path string, most int64) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, err
	}
	in, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	n, err := io.Copy(out, io.LimitReader(in, most+1))
	if err == nil && n > most {
		err = errors.New("the update is too large")
	}
	if err != nil {
		return n, err
	}
	return n, out.Close()
}

// swap moves the files of from into dir. Each file it replaces is renamed first, which Windows allows for a program that runs.
func swap(files []string, from, dir string) (err error) {
	var undo []func() error
	defer func() {
		if err == nil {
			return
		}
		for i := len(undo) - 1; i >= 0; i-- {
			err = errors.Join(err, undo[i]())
		}
	}()
	for _, name := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		old := path + oldSuffix
		if err := os.Remove(old); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		switch err := os.Rename(path, old); {
		case err == nil:
			undo = append(undo, func() error { return os.Rename(old, path) })
		case !errors.Is(err, fs.ErrNotExist):
			return fmt.Errorf("%s cannot be replaced: %w", name, err)
		}
		if err := os.Rename(filepath.Join(from, name), path); err != nil {
			return fmt.Errorf("%s cannot be replaced: %w", name, err)
		}
		undo = append(undo, func() error { return os.Remove(path) })
	}
	return nil
}

// CleanUp deletes what an earlier update left in dir: the files it replaced and an update that broke off. A file that still
// runs stays for the next time. Traversal depth is capped so running from Downloads/Desktop cannot stall startup.
func CleanUp(dir string) {
	os.RemoveAll(filepath.Join(dir, stageName))
	cleanRoot := filepath.Clean(dir)
	const maxCleanDepth = 3
	_ = filepath.WalkDir(cleanRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != cleanRoot {
				rel, rerr := filepath.Rel(cleanRoot, path)
				if rerr != nil || strings.Count(rel, string(filepath.Separator))+1 >= maxCleanDepth {
					return fs.SkipDir
				}
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), oldSuffix) {
			_ = os.Remove(path)
		}
		return nil
	})
}
