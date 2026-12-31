// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package admin is the server's local admin surface: a listener on a loopback address that answers one JSON request
// per connection from a holder of the per-run token, and the client the command line uses. The acts are registered
// by the caller. This package carries the requests, checks the token, runs the acts one at a time and has the ones
// that change something audited before they run.
//
// A request is one JSON object of at most 64 KiB; the reply is one JSON line, after which the server closes the
// connection.
package admin

import (
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"path/filepath"

	"openwatch/internal/fileutil"
	"openwatch/internal/logx"
)

// AddressFile is the name of the file, in Config.Dir, that holds the running server's address and token.
const AddressFile = "admin.json"

const (
	maxRequest = 64 << 10 // bytes of a request
	maxReply   = 16 << 20 // bytes of a reply that Call reads
)

// ErrNoServer is the error of a Call when no server answers at the address file.
var ErrNoServer = errors.New("admin: no server is running")

var (
	errLimit       = errors.New("admin: over the size limit")
	errDamaged     = errors.New("admin: the address file is damaged")
	errNotLoopback = errors.New("admin: the address file does not hold a loopback address")
)

// Request is one act asked of the server.
type Request struct {
	Token string            `json:"token"`
	Act   string            `json:"act"`
	Args  map[string]string `json:"args,omitempty"`
}

// Reply is the server's answer: Result when OK, else Error, one line of text.
type Reply struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// Act runs one request's act; its result is marshalled as JSON into Reply.Result. An error's text is the reply's
// Error.
type Act func(args map[string]string) (any, error)

// Config is how a Server runs.
type Config struct {
	Dir  string      // the folder the address file goes in; it must exist
	Rand io.Reader   // for the token (nil: crypto/rand)
	Log  logx.Logger // nil: nothing is logged
	// Audit, when set, is called before an audited act runs, with who asked for it, the act's name and only the args named
	// when the act was registered; an error refuses the act, which then does not run.
	Audit func(actor, act string, args map[string]string) error
}

type addressFile struct {
	Address string `json:"address"`
	Token   string `json:"token"`
}

func readAddressFile(dir string) (addressFile, error) {
	var file addressFile
	raw, err := fileutil.ReadShared(filepath.Join(dir, AddressFile))
	if err != nil {
		return file, err
	}
	// The decoder's own message is left out: it may quote a part of the file, which holds the token.
	if json.Unmarshal(raw, &file) != nil {
		return file, errDamaged
	}
	return file, nil
}

// loopbackAddress reports whether address is an IP address and port on the loopback.
func loopbackAddress(address string) bool {
	ap, err := netip.ParseAddrPort(address)
	return err == nil && ap.Addr().Unmap().IsLoopback()
}

// limited reads at most n bytes from r and then fails with errLimit.
type limited struct {
	r io.Reader
	n int
}

func (l *limited) Read(p []byte) (int, error) {
	if l.n <= 0 {
		return 0, errLimit
	}
	if len(p) > l.n {
		p = p[:l.n]
	}
	n, err := l.r.Read(p)
	l.n -= n
	return n, err
}
