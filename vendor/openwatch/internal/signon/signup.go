// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"net"
	"time"

	"openwatch/internal/srp"
)

// A sign-up makes an account from a joining launcher, while the server's host takes sign-ups: the launcher makes the
// account's verifier from the password on its own PC and sends only that, with a tag that proves the sign-up code the
// host gave out. Kind 3:
//
//	sign-up, launcher: identity length (1 byte, 1 to 255), identity, salt length (1), salt, iterations (4), V (384),
//	                   tag (32): HMAC-SHA256 under the code of the label and every field before it
//	sign-up, server: status (1 byte: 0 made, 1 refused, 2 the name is an account already, 3 the name is not allowed)
//
// A refusal says nothing more: sign-ups closed, a wrong code, the limits and a barred address (barred.go) look the same. Only a launcher that proved
// the code learns that a name is taken or not allowed. A launcher from before status 3 takes it for a refusal. The code guards who may sign up, not the verifier on its way: a party on the
// path that knows the code can change it, as it could any account a host makes in the clear.
const (
	kindSignUp  = 3
	statusTaken = 2
	statusName  = 3
)

// ErrSignUpRefused is every refused sign-up but a taken name: sign-ups closed, a wrong code, or the server's limits.
var ErrSignUpRefused = errors.New("signon: sign-up refused")

// ErrNameTaken is a sign-up of a name that is an account already, in any spelling; SignUps.Create returns it too.
var ErrNameTaken = errors.New("signon: the name is an account already")

// ErrNameNotAllowed is a sign-up of a name with a word the server does not allow in one; SignUps.Create returns it too.
var ErrNameNotAllowed = errors.New("signon: the name is not allowed")

// SignUps is how the server takes sign-ups. A Config without one takes none.
type SignUps interface {
	// Code is the sign-up code launchers must prove, "" while sign-ups are closed.
	Code() string
	// Create makes the account with its verifier: ErrNameTaken when the name is an account already, ErrNameNotAllowed when it holds a
	// word the server does not allow.
	Create(name string, v srp.Verifier) error
}

func signUpTag(code string, body []byte) []byte {
	m := hmac.New(sha256.New, []byte(code))
	m.Write([]byte("openwatch signon v3 signup\x00"))
	m.Write(body)
	return m.Sum(nil)
}

func signUpBody(identity string, v srp.Verifier) []byte {
	b := append([]byte{byte(len(identity))}, identity...)
	b = append(append(b, byte(len(v.Salt))), v.Salt...)
	return append(appendU32(b, v.Iterations), v.V...)
}

func (s *Server) signUp(conn net.Conn, accepted time.Time) {
	if err := conn.SetDeadline(accepted.Add(s.cfg.ExchangeTimeout)); err != nil {
		return
	}
	source := sourceOf(conn)
	n, err := readByte(conn)
	if err != nil || n == 0 {
		return
	}
	identity, err := readFull(conn, int(n))
	if err != nil {
		return
	}
	saltLen, err := readByte(conn)
	if err != nil || saltLen == 0 || saltLen > maxSalt {
		return
	}
	salt, err := readFull(conn, int(saltLen))
	if err != nil {
		return
	}
	rest, err := readFull(conn, 4+groupLen+proofLen)
	if err != nil {
		return
	}
	name := string(identity)
	v := srp.Verifier{Salt: salt, Iterations: binary.BigEndian.Uint32(rest), V: rest[4 : 4+groupLen]}
	tag := rest[4+groupLen:]
	answer := func(status byte) { _, _ = conn.Write([]byte{status}) }
	ok, why := s.limits.start(source, name)
	if !ok {
		s.limited("limit "+source+" "+why, "[signon] %s sign-up of %q refused: %s", source, name, why)
		answer(statusRefuse)
		return
	}
	defer s.limits.done(source)
	if s.barred(source, "") {
		s.limited("signup barred "+source, "[signon] %s sign-up of %q refused: a banned account used this address", source, name)
		answer(statusRefuse)
		return
	}
	code := ""
	if s.cfg.SignUps != nil {
		code = s.cfg.SignUps.Code()
	}
	if code == "" {
		s.limited("signup closed "+source, "[signon] %s sign-up of %q refused: sign-ups are closed", source, name)
		answer(statusRefuse)
		return
	}
	if !hmac.Equal(tag, signUpTag(code, signUpBody(name, v))) {
		failures := s.limits.failed(source, name)
		s.limited("signup code "+source, "[signon] %s sign-up of %q refused: the code is wrong", source, name)
		time.Sleep(failureDelay(failures)) // the exchange's deadline still holds
		answer(statusRefuse)
		return
	}
	switch err := s.cfg.SignUps.Create(name, v); {
	case errors.Is(err, ErrNameTaken):
		s.cfg.Log.Infof("[signon] %s sign-up of %q refused: the name is an account already", source, name)
		answer(statusTaken)
	case errors.Is(err, ErrNameNotAllowed):
		s.cfg.Log.Infof("[signon] %s sign-up of %q refused: the name is not allowed", source, name)
		answer(statusName)
	case err != nil:
		s.cfg.Log.Warnf("[signon] %s sign-up of %q refused: %v", source, name, err)
		answer(statusRefuse)
	default:
		s.cfg.Log.Infof("[signon] %s signed up as %q", source, name)
		answer(statusGo)
	}
}

// SignUp asks the sign-in service at addr to make the account identity with the verifier v, proving the host's sign-up
// code. It returns ErrNameTaken for a name that is an account already, ErrNameNotAllowed for one the server does not allow and
// ErrSignUpRefused for every other refusal; an
// error of the connection itself is returned as it is.
func SignUp(ctx context.Context, addr, identity string, v srp.Verifier, code string) error {
	if len(identity) < 1 || len(identity) > maxIdentity || len(v.Salt) < 1 || len(v.Salt) > maxSalt || len(v.V) != groupLen {
		return ErrSignUpRefused
	}
	dialer := net.Dialer{Timeout: DefaultDialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if err := conn.SetDeadline(time.Now().Add(DefaultSignInTimeout)); err != nil {
		return err
	}
	body := signUpBody(identity, v)
	hello := append(append([]byte(magic), kindSignUp), body...)
	if _, err := conn.Write(append(hello, signUpTag(code, body)...)); err != nil {
		return err
	}
	status, err := readByte(conn)
	switch {
	case err != nil && closedByPeer(err):
		return ErrSignUpRefused
	case err != nil:
		return err
	case status == statusGo:
		return nil
	case status == statusTaken:
		return ErrNameTaken
	case status == statusName:
		return ErrNameNotAllowed
	}
	return ErrSignUpRefused
}
