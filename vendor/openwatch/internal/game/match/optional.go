// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

// optional is a value that may not be there yet: a timer that has not been armed, a hero not yet named. The zero value
// is unset, and a cleared optional equals an unset one, so two optionals compare with ==.
type optional[T comparable] struct {
	value T
	set   bool
}

// Set makes the value present.
func (o *optional[T]) Set(v T) { o.value, o.set = v, true }

// Clear makes the value absent again.
func (o *optional[T]) Clear() { *o = optional[T]{} }

// IsSet reports whether there is a value.
func (o optional[T]) IsSet() bool { return o.set }

// Get is the value, or T's zero value when there is none.
func (o optional[T]) Get() T { return o.value }
