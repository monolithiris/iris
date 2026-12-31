// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package srp is the password proof between the launcher and the server: SRP-6a over a 3072-bit safe-prime group
// with SHA-256 and a PBKDF2-HMAC-SHA256 stretch. The password never leaves the player's PC; the server stores only a
// salt and a verifier.
//
// The client sends its identity and A, the server answers with the salt, the iteration count and B, the client sends
// M1 and the server answers with M2. Both sides then hold a Session: Key keys the secure channel and Transcript binds
// it to this exchange. A Client or Server is used once. For an unknown identity the server uses the record FakeVerifier
// makes, so the exchange has the same shape and cost and fails only at M1.
//
// The password is the bytes typed, as UTF-8, without normalization: both ends must agree on them exactly.
//
// Rules for the caller, the sign-in service:
// - Compute FakeVerifier on every first reply, for known accounts too. A known account then uses its record, an
// unknown one the fake: the two paths cost the same. A banned account uses its record and is refused at the game's
// logon (D46).
// - Give fakes the iteration count the real accounts have. When DefaultIterations changes, older accounts keep
// theirs until their password is set again.
// - Log an identity a peer sent only with %q.
// - Cap exchange starts per account and per source address, not only failed proofs: each costs the server an
// exponentiation.
//
// Limits: math/big is not constant-time. The client's exponents are derived from the password on the player's own
// PC, and the server's b is fresh for every run. No attempt is made to zero memory.
package srp

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"math/big"
	"unicode"
	"unicode/utf8"
)

const (
	// DefaultIterations is the password stretch for new verifiers.
	DefaultIterations = 600000
	// AbsoluteMinIterations is the fewest iterations any verifier, or any client floor, may have.
	AbsoluteMinIterations = 1000
	// MaxIterations is the most iterations a verifier may have or a client accepts from a server.
	MaxIterations = 10000000
)

const (
	generator            = 5
	groupLen             = 384 // L, the length of N in bytes
	exponentLen          = 32  // bytes of a and b
	saltLen              = 16  // bytes of a new salt
	minSaltLen           = 8
	maxSaltLen           = 64
	minSecretLen         = 32
	fakeBlocks           = 13 // HMAC blocks that spell a fake v
	maxIdentityLen       = 255
	maxPasswordLen       = 1024
	defaultMinIterations = 100000
	maxServerTries       = 8
	xLabel               = "openwatch-srp-x-v1"
)

// Exchange states. A failed step leaves the exchange in stateUsed for good.
const (
	stateNew int32 = iota
	stateUsed
	stateProved // client only: Finish succeeded, Verify is next
	stateDone
)

func stateName(state int32) string {
	return [...]string{"new", "used", "proved", "done"}[state]
}

var (
	// ErrBadIdentity means the identity is not 1 to 255 bytes of UTF-8 in printable characters that show, with no
	// combining mark first.
	ErrBadIdentity = errors.New("srp: identity must be 1 to 255 bytes of UTF-8, shown, with no combining mark first")
	// ErrBadPassword means the password is not 1 to 1024 bytes of UTF-8 without a NUL byte.
	ErrBadPassword = errors.New("srp: password must be 1 to 1024 bytes of UTF-8 without NUL")
	// ErrBadSecret means the secret of FakeVerifier is shorter than 32 bytes.
	ErrBadSecret = errors.New("srp: secret must be at least 32 bytes")
	// ErrBadVerifier means a record could not have come from NewVerifier or FakeVerifier.
	ErrBadVerifier = errors.New("srp: malformed verifier record")
	// ErrStretch means the password stretch failed: the standard library refused the call.
	ErrStretch = errors.New("srp: password stretch failed")
	// ErrWeakParameters means an iteration count or a salt is outside the accepted range.
	ErrWeakParameters = errors.New("srp: iteration count or salt outside the accepted range")
	// ErrBadPublicValue means A or B is not exactly 384 bytes, is 0 or is not below N, or led to a degenerate secret.
	ErrBadPublicValue = errors.New("srp: invalid public value")
	// ErrBadProof means M1 or M2 does not match.
	ErrBadProof = errors.New("srp: proof does not match")
	// ErrRandom means the random source failed, ran short or gave all zero bytes.
	ErrRandom = errors.New("srp: random source failed or gave a degenerate value")
	// ErrState means the Client or Server was already used, or Verify came before a successful Finish.
	ErrState = errors.New("srp: exchange already used or out of order")
)

// N = 2^3072 - 2^3008 - 1 + 2^64 * (floor(2^2942 * pi) + 1690314), a safe prime. g = 5 is a non-residue and so a
// primitive root; g = 2 is a residue, and with it every B would rule out half of a password list offline.
const nHex = "FFFFFFFFFFFFFFFFC90FDAA22168C234C4C6628B80DC1CD129024E088A67CC74" +
	"020BBEA63B139B22514A08798E3404DDEF9519B3CD3A431B302B0A6DF25F1437" +
	"4FE1356D6D51C245E485B576625E7EC6F44C42E9A637ED6B0BFF5CB6F406B7ED" +
	"EE386BFB5A899FA5AE9F24117C4B1FE649286651ECE45B3DC2007CB8A163BF05" +
	"98DA48361C55D39A69163FA8FD24CF5F83655D23DCA3AD961C62F356208552BB" +
	"9ED529077096966D670C354E4ABC9804F1746C08CA18217C32905E462E36CE3B" +
	"E39E772C180E86039B2783A2EC07A28FB5C55DF06F4C52C9DE2BCBF695581718" +
	"3995497CEA956AE515D2261898FA051015728E5A8AAAC42DAD33170D04507A33" +
	"A85521ABDF1CBA64ECFB850458DBEF0A8AEA71575D060C7DB3970F85A6E1E4C7" +
	"ABF5AE8CDB0933D71E8C94E04A25619DCEE3D2261AD2EE6BF12FFA06D98A0864" +
	"D87602733EC86A64521F2B18177B200CBBE117577A615D6C770988C0BAD946E2" +
	"08E24FA074E5AB3143DB5BFCE0FD108E4B82D120A93AD2CAFFFFFFFFFFFFFFFF"

var (
	groupN      = mustHex(nHex)
	groupG      = big.NewInt(generator)
	one         = big.NewInt(1)
	nMinusOne   = new(big.Int).Sub(groupN, one)
	nBytes      = pad(groupN)
	multK       = new(big.Int).SetBytes(digest(nBytes, pad(groupG)))
	proofPrefix = xor(digest(nBytes), digest([]byte{generator})) // H(Nb) xor H(gb), gb being the single byte g
)

func mustHex(s string) *big.Int {
	n, ok := new(big.Int).SetString(s, 16)
	if !ok {
		panic("srp: bad group constant")
	}
	return n
}

func digest(parts ...[]byte) []byte {
	h := sha256.New()
	for _, p := range parts {
		h.Write(p)
	}
	return h.Sum(nil)
}

func xor(a, b []byte) []byte {
	out := make([]byte, len(a))
	for i := range out {
		out[i] = a[i] ^ b[i]
	}
	return out
}

// pad is PAD(x): x as exactly groupLen big-endian bytes. It panics if x does not fit.
func pad(x *big.Int) []byte {
	return x.FillBytes(make([]byte, groupLen))
}

// parsePublic reads A or B off the wire: exactly groupLen bytes, with 0 < value < N.
func parsePublic(b []byte) (*big.Int, error) {
	if len(b) != groupLen {
		return nil, ErrBadPublicValue
	}
	v := new(big.Int).SetBytes(b)
	if v.Sign() == 0 || v.Cmp(groupN) >= 0 {
		return nil, ErrBadPublicValue
	}
	return v, nil
}

// checkIdentity wants 1 to 255 bytes of UTF-8, every character printable and none that shows as nothing, and no
// combining mark first: an identity is logged and shown, and line separators, bidi controls and invisible characters
// could forge or hide lines.
// Look-alike letters (Cyrillic, Greek, fullwidth) pass: only the server's own admin makes an account.
func checkIdentity(identity string) error {
	if len(identity) < 1 || len(identity) > maxIdentityLen || !utf8.ValidString(identity) {
		return ErrBadIdentity
	}
	for i, r := range identity {
		if !unicode.IsPrint(r) || blank(r) || i == 0 && unicode.Is(unicode.M, r) {
			return ErrBadIdentity
		}
	}
	return nil
}

// blank reports whether r is printable but shows as nothing: a default-ignorable code point (the four Hangul fillers
// and U+034F among them), a variation selector, the Braille blank or the Khitan filler.
func blank(r rune) bool {
	return r == 0x2800 || r == 0x16FE4 || unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) ||
		unicode.Is(unicode.Variation_Selector, r)
}

// checkPassword wants 1 to 1024 bytes of UTF-8 without NUL: HMAC pads its key with zeros, so a trailing NUL would
// leave the verifier unchanged.
func checkPassword(password []byte) error {
	if !utf8.Valid(password) || bytes.IndexByte(password, 0) >= 0 {
		return ErrBadPassword
	}
	return checkPasswordLength(password)
}

// checkPasswordLength is the length rule alone, for the reference vectors that use binary passwords.
func checkPasswordLength(password []byte) error {
	if len(password) < 1 || len(password) > maxPasswordLen {
		return ErrBadPassword
	}
	return nil
}

func saltInRange(salt []byte) bool {
	return len(salt) >= minSaltLen && len(salt) <= maxSaltLen
}

// iterationsInRange reports whether n is at least floor and at most MaxIterations.
func iterationsInRange(n, floor uint32) bool {
	return n >= floor && n <= MaxIterations
}

// computeU is u = int(H(PAD(A) | PAD(B))).
func computeU(A, B *big.Int) *big.Int {
	return new(big.Int).SetBytes(digest(pad(A), pad(B)))
}

// clientSecret is S = ((B - k*g^x) mod N)^(a + u*x) mod N; a zero base is refused.
func clientSecret(B, x, a, u *big.Int) (*big.Int, error) {
	base := new(big.Int).Exp(groupG, x, groupN)
	base.Mul(base, multK)
	base.Sub(B, base)
	base.Mod(base, groupN) // Mod, not Rem: the difference can be negative
	if base.Sign() == 0 {
		return nil, ErrBadPublicValue
	}
	exp := new(big.Int).Mul(u, x)
	exp.Add(exp, a)
	return new(big.Int).Exp(base, exp, groupN), nil
}

// serverSecret is S = ((A * v^u) mod N)^b mod N; a zero result is refused.
func serverSecret(A, v, u, b *big.Int) (*big.Int, error) {
	base := new(big.Int).Exp(v, u, groupN)
	base.Mul(base, A)
	base.Mod(base, groupN)
	s := new(big.Int).Exp(base, b, groupN)
	if s.Sign() == 0 {
		return nil, ErrBadPublicValue
	}
	return s, nil
}

// sessionKey is K = H(PAD(S)).
func sessionKey(s *big.Int) []byte {
	return digest(pad(s))
}

// clientProof is M1 = H((H(Nb) xor H(gb)) | H(I) | s | PAD(A) | PAD(B) | K).
func clientProof(identity string, salt []byte, A, B *big.Int, key []byte) []byte {
	return digest(proofPrefix, digest([]byte(identity)), salt, pad(A), pad(B), key)
}

// serverProof is M2 = H(PAD(A) | M1 | K).
func serverProof(A *big.Int, m1, key []byte) []byte {
	return digest(pad(A), m1, key)
}

// transcript is T = H(H(I) | s | PAD(A) | PAD(B)).
func transcript(identity string, salt []byte, A, B *big.Int) []byte {
	return digest(digest([]byte(identity)), salt, pad(A), pad(B))
}
