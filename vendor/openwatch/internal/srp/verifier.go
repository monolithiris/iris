// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package srp

import (
	"bytes"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"math/big"
)

// Verifier is the record the server stores for an account; V is PAD(v) with v = g^x mod N. The account store writes
// its fields one by one; String, Format and LogValue show only their sizes, and MarshalJSON and GobEncode fail.
// Never log one, print one with %p or keep one in an unexported field: fmt prints its bytes raw there.
type Verifier struct {
	Salt       []byte
	V          []byte
	Iterations uint32
}

var errOneValue = errors.New("srp: a Verifier is stored field by field, never as one value")

// String says how big the parts of the record are, never the bytes.
func (v Verifier) String() string {
	return fmt.Sprintf("srp.Verifier{Salt: %d bytes, V: %d bytes, Iterations: %d}", len(v.Salt), len(v.V), v.Iterations)
}

// Format prints String whatever the verb.
func (v Verifier) Format(f fmt.State, _ rune) {
	_, _ = f.Write([]byte(v.String()))
}

// LogValue is String for a log/slog handler.
func (v Verifier) LogValue() slog.Value {
	return slog.StringValue(v.String())
}

// MarshalJSON fails: the account store writes the fields one by one.
func (Verifier) MarshalJSON() ([]byte, error) {
	return nil, errOneValue
}

// GobEncode fails, as MarshalJSON does.
func (Verifier) GobEncode() ([]byte, error) {
	return nil, errOneValue
}

// NewVerifier makes an account's record: a 16-byte salt read from rand, then v = g^x mod N for the stretched password.
func NewVerifier(rand io.Reader, identity string, password []byte, iterations uint32) (Verifier, error) {
	if err := checkIdentity(identity); err != nil {
		return Verifier{}, err
	}
	if err := checkPassword(password); err != nil {
		return Verifier{}, err
	}
	if !iterationsInRange(iterations, AbsoluteMinIterations) {
		return Verifier{}, ErrWeakParameters
	}
	salt, err := randomBytes(rand, saltLen)
	if err != nil {
		return Verifier{}, err
	}
	return makeVerifier(identity, password, salt, iterations)
}

// FakeVerifier is the record for an unknown identity, derived from secret so that it is stable per identity and
// costs no exponentiation. The secret must be private, random and kept across restarts; iterations is the count of
// the real accounts. The identity is not checked here: NewServer checks it.
func FakeVerifier(secret []byte, identity string, iterations uint32) (Verifier, error) {
	if len(secret) < minSecretLen {
		return Verifier{}, ErrBadSecret
	}
	if !iterationsInRange(iterations, AbsoluteMinIterations) {
		return Verifier{}, ErrWeakParameters
	}
	return Verifier{Salt: fakeSalt(secret, identity), V: pad(fakeV(secret, identity)), Iterations: iterations}, nil
}

// fakeSalt is HMAC-SHA256(secret, "salt" | I)[:16].
func fakeSalt(secret []byte, identity string) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("salt"))
	mac.Write([]byte(identity))
	return mac.Sum(nil)[:saltLen:saltLen]
}

// fakeV is int(T1 | ... | T13) mod N for Ti = HMAC-SHA256(secret, "v" | uint8(i) | I): 416 bytes, so the reduction
// is uniform to 2^-256.
func fakeV(secret []byte, identity string) *big.Int {
	mac := hmac.New(sha256.New, secret)
	blocks := make([]byte, 0, fakeBlocks*sha256.Size)
	for i := 1; i <= fakeBlocks; i++ {
		mac.Reset()
		mac.Write([]byte{'v', byte(i)})
		mac.Write([]byte(identity))
		blocks = mac.Sum(blocks)
	}
	return reduceFake(blocks)
}

// reduceFake is the number the blocks spell, mod N; 2 where that is 0, 1 or N-1, which no verifier is.
func reduceFake(blocks []byte) *big.Int {
	v := new(big.Int).SetBytes(blocks)
	v.Mod(v, groupN)
	if v.Cmp(one) <= 0 || v.Cmp(nMinusOne) >= 0 {
		v.SetInt64(2)
	}
	return v
}

func makeVerifier(identity string, password, salt []byte, iterations uint32) (Verifier, error) {
	x, err := deriveX(identity, password, salt, iterations)
	if err != nil {
		return Verifier{}, err
	}
	v := new(big.Int).Exp(groupG, x, groupN)
	return Verifier{Salt: salt, V: pad(v), Iterations: iterations}, nil
}

// stretch is the PBKDF2 call; a test replaces it to make the call fail.
var stretch = pbkdf2.Key[hash.Hash]

// deriveX is x = int(PBKDF2-HMAC-SHA256(password, salt', iterations, 32)) with
// salt' = "openwatch-srp-x-v1" | 0x00 | uint16(len(I)) | I | s.
func deriveX(identity string, password, salt []byte, iterations uint32) (*big.Int, error) {
	input := make([]byte, 0, len(xLabel)+3+len(identity)+len(salt))
	input = append(input, xLabel...)
	input = append(input, 0)
	input = binary.BigEndian.AppendUint16(input, uint16(len(identity)))
	input = append(input, identity...)
	input = append(input, salt...)
	key, err := stretch(sha256.New, string(password), input, int(iterations), sha256.Size)
	if err != nil {
		return nil, ErrStretch
	}
	return new(big.Int).SetBytes(key), nil
}

// checkVerifier refuses a record that no constructor here could have made, and returns v.
func checkVerifier(ver Verifier) (*big.Int, error) {
	if len(ver.V) != groupLen || !saltInRange(ver.Salt) || !iterationsInRange(ver.Iterations, AbsoluteMinIterations) {
		return nil, ErrBadVerifier
	}
	v := new(big.Int).SetBytes(ver.V)
	if v.Cmp(one) <= 0 || v.Cmp(nMinusOne) >= 0 {
		return nil, ErrBadVerifier
	}
	return v, nil
}

// randomBytes reads exactly n bytes from rand and refuses an all-zero result.
func randomBytes(rand io.Reader, n int) ([]byte, error) {
	if rand == nil {
		return nil, ErrRandom
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(rand, buf); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRandom, err)
	}
	if len(bytes.TrimLeft(buf, "\x00")) == 0 {
		return nil, ErrRandom
	}
	return buf, nil
}

// randomExponent is a (or b): 32 random bytes as an integer, never zero.
func randomExponent(rand io.Reader) (*big.Int, error) {
	buf, err := randomBytes(rand, exponentLen)
	if err != nil {
		return nil, err
	}
	return new(big.Int).SetBytes(buf), nil
}
