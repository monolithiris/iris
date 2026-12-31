// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package admin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"path/filepath"
	"time"

	"openwatch/internal/fileutil"
)

// checkOwner is fileutil.CheckOwner; the tests replace it.
var checkOwner = fileutil.CheckOwner

const (
	dialTimeout = 5 * time.Second
	callTimeout = 60 * time.Second // for the whole call; an act such as making an account may take a while
)

// Call sends one request to the server whose address file is in dir and returns the Result of a successful reply. It
// returns ErrNoServer when the file does not exist or its address does not answer, and an error holding the reply's
// Error otherwise. A request over 64 KiB, or to an address file that another account owns, is refused without being
// sent.
func Call(dir, act string, args map[string]string) (json.RawMessage, error) {
	return call(dir, act, args, callTimeout)
}

func call(dir, act string, args map[string]string, timeout time.Duration) (json.RawMessage, error) {
	deadline := time.Now().Add(timeout)
	file, err := readAddressFile(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoServer
	}
	if err != nil {
		return nil, err
	}
	// A file another account could have written is not trusted with the token or a request.
	if err := checkOwner(filepath.Join(dir, AddressFile)); err != nil {
		return nil, fmt.Errorf("admin: %w", err)
	}
	// The token goes only to a loopback address, whatever the file says.
	if !loopbackAddress(file.Address) {
		return nil, errNotLoopback
	}
	body, err := json.Marshal(Request{Token: file.Token, Act: act, Args: args})
	if err != nil {
		return nil, fmt.Errorf("admin: encoding the request: %w", err)
	}
	if len(body) > maxRequest {
		return nil, fmt.Errorf("admin: the request is longer than %d KiB", maxRequest>>10)
	}
	dialer := net.Dialer{Timeout: dialTimeout, Deadline: deadline}
	conn, err := dialer.Dial("tcp", file.Address)
	if err != nil {
		return nil, ErrNoServer
	}
	defer conn.Close()
	_ = conn.SetDeadline(deadline)
	if _, err := conn.Write(append(body, '\n')); err != nil {
		return nil, fmt.Errorf("admin: sending the request: %w", err)
	}
	var reply Reply
	if err := json.NewDecoder(&limited{r: conn, n: maxReply}).Decode(&reply); err != nil {
		switch {
		case errors.Is(err, errLimit):
			return nil, fmt.Errorf("admin: the reply is longer than %d MiB", maxReply>>20)
		case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
			return nil, errors.New("admin: the server closed the connection without a reply")
		}
		return nil, fmt.Errorf("admin: reading the reply: %w", err)
	}
	if !reply.OK {
		if reply.Error == "" {
			return nil, errors.New("admin: the request failed")
		}
		return nil, errors.New(reply.Error)
	}
	return reply.Result, nil
}
