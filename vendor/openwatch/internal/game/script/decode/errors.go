// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package decode

import (
	"errors"
	"fmt"
)

// The kinds of read failure. Match them with errors.Is; errors.As gets the detail of each type.
var (
	// ErrUnreadable matches an *Error: a chunk that cannot be read.
	ErrUnreadable = errors.New("decode: unreadable chunk")
	// ErrClientCrash matches a *ClientCrash: a chunk the client would crash reading.
	ErrClientCrash = errors.New("decode: the client would crash")
	// ErrRefused matches a *FrameRefused: a chunk the client would refuse.
	ErrRefused = errors.New("decode: the client would refuse the frame")
)

// Error is a chunk that cannot be read. Err is the failure underneath, when there is one.
type Error struct {
	Msg string
	Err error
}

func (e *Error) Error() string { return e.Msg }

// Unwrap is the failure underneath.
func (e *Error) Unwrap() error { return e.Err }

// Is reports that an Error is an ErrUnreadable.
func (e *Error) Is(target error) bool { return target == ErrUnreadable }

// errf builds an Error; a %w in the format makes its operand the failure underneath.
func errf(format string, args ...any) error {
	wrapped := fmt.Errorf(format, args...)
	return &Error{Msg: wrapped.Error(), Err: errors.Unwrap(wrapped)}
}

// ClientCrash is a chunk the client would crash reading. Pos is the bit in the frame payload.
type ClientCrash struct {
	Pos   int
	Where string
	What  string
}

func (c *ClientCrash) Error() string {
	return fmt.Sprintf("the client crashes at payload bit %d (%s): %s", c.Pos, c.Where, c.What)
}

// Is reports that a ClientCrash is an ErrClientCrash.
func (c *ClientCrash) Is(target error) bool { return target == ErrClientCrash }

// FrameRefused is a chunk the client would refuse (it rolls it back and tries it again every tick).
type FrameRefused struct{ Msg string }

func (f *FrameRefused) Error() string { return f.Msg }

// Is reports that a FrameRefused is an ErrRefused.
func (f *FrameRefused) Is(target error) bool { return target == ErrRefused }

// IsDecodeError reports whether err is a read failure of any kind.
func IsDecodeError(err error) bool {
	return errors.Is(err, ErrUnreadable) || errors.Is(err, ErrClientCrash) || errors.Is(err, ErrRefused)
}
