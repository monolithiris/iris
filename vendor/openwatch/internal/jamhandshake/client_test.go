// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package jamhandshake

import (
	"bytes"
	"crypto/rand"
	"errors"
	"net"
	"net/netip"
	"testing"

	"openwatch/internal/jamframe"
)

func testReferralKeys() Keys {
	var k Keys
	for i := range k {
		for j := range k[i] {
			k[i][j] = byte(i*64 + j + 7)
		}
	}
	return k
}

func testBlobKey() []byte {
	key := make([]byte, StateBlobKeySize)
	for i := range key {
		key[i] = byte(0xA5 ^ i)
	}
	return key
}

func TestClientServerHandshakeRoundTripAndEncryptedFrames(t *testing.T) {
	keys := testReferralKeys()
	blobKey := testBlobKey()
	const cid = uint64(0x1122334455667788)

	cConn, sConn := net.Pipe()
	defer cConn.Close()
	defer sConn.Close()

	srvH := New()
	srvH.Address = netip.MustParseAddrPort("127.0.0.1:13724")
	srvH.BlobKey = blobKey
	cliH := New()
	cliH.BlobKey = blobKey

	type srvRes struct {
		ch  *Channel
		err error
	}
	done := make(chan srvRes, 1)
	go func() {
		ch, err := srvH.Server(sConn, 42, func(got uint64) (Keys, error) {
			if got != cid {
				return Keys{}, errors.New("unknown cid")
			}
			return keys, nil
		})
		done <- srvRes{ch, err}
	}()

	cliCh, err := cliH.Client(cConn, cid, keys)
	if err != nil {
		t.Fatalf("Client handshake: %v", err)
	}
	sr := <-done
	if sr.err != nil {
		t.Fatalf("Server handshake: %v", sr.err)
	}
	if cliCh.CID != cid || cliCh.Seq != sr.ch.Seq {
		t.Fatalf("channel mismatch: client=(cid=%x seq=%x) server=(cid=%x seq=%x)", cliCh.CID, cliCh.Seq, sr.ch.CID, sr.ch.Seq)
	}

	// Verify bidirectional encrypted JAM frame lockstep after the handshake.
	wantC2S := []byte{0x00, 0x03}
	encC2S, err := jamframe.Encode(cliCh.Tx, wantC2S)
	if err != nil {
		t.Fatal(err)
	}
	srvReader := jamframe.NewReader(sr.ch.Rx)
	if frames := srvReader.Feed(encC2S); len(frames) != 1 || !bytes.Equal(frames[0], wantC2S) {
		t.Fatalf("server decoded %v, want %x", frames, wantC2S)
	}

	wantS2C := []byte{0x00, 0x02}
	encS2C, err := jamframe.Encode(sr.ch.Tx, wantS2C)
	if err != nil {
		t.Fatal(err)
	}
	cliReader := jamframe.NewReader(cliCh.Rx)
	if frames := cliReader.Feed(encS2C); len(frames) != 1 || !bytes.Equal(frames[0], wantS2C) {
		t.Fatalf("client decoded %v, want %x", frames, wantS2C)
	}
}

func TestClientRejectsWeakKeysAndTamperedServerProof(t *testing.T) {
	cliH := New()
	cliH.BlobKey = testBlobKey()

	var zero Keys
	if _, err := cliH.Client(&bytes.Buffer{}, 1, zero); err == nil {
		t.Fatal("expected zero referral keys to be rejected")
	}

	// Tampered ServerProof must be rejected.
	keys := testReferralKeys()
	cConn, sConn := net.Pipe()
	defer cConn.Close()
	defer sConn.Close()

	go func() {
		buf := make([]byte, len(helloClient))
		_, _ = sConn.Read(buf)
		_, _ = sConn.Write(helloServer)
		msg := make([]byte, clientMessageSize)
		_, _ = sConn.Read(msg)
		challenge := make([]byte, 2*nonceSize+1)
		_, _ = rand.Read(challenge)
		challenge[nonceSize] = 0
		_, _ = sConn.Write(challenge)
		_, _ = sConn.Read(msg)
		badReply := make([]byte, 32+StateBlobSize) // zero server proof
		_, _ = sConn.Write(badReply)
	}()

	if _, err := cliH.Client(cConn, 99, keys); !errors.Is(err, ErrBadServerProof) {
		t.Fatalf("expected ErrBadServerProof, got %v", err)
	}
}

func TestClientFailsClosedWithoutBlobKeyAndRejectsMalformedStateBlobOrDifficulty(t *testing.T) {
	keys := testReferralKeys()
	blobKey := testBlobKey()

	// 1. Missing BlobKey (and no default key) must fail closed with ErrNoStateBlobKey.
	{
		cConn, sConn := net.Pipe()
		defer cConn.Close()
		defer sConn.Close()
		srvH := New()
		srvH.Address = netip.MustParseAddrPort("127.0.0.1:13724")
		srvH.BlobKey = blobKey
		go func() {
			_, _ = srvH.Server(sConn, 7, func(uint64) (Keys, error) { return keys, nil })
		}()
		cliH := New()
		cliH.BlobKey = nil // explicitly unset; default is also nil unless env is set
		if len(DefaultStateBlobKey()) == 0 {
			if _, err := cliH.Client(cConn, 10, keys); !errors.Is(err, ErrNoStateBlobKey) {
				t.Fatalf("missing BlobKey: got %v, want ErrNoStateBlobKey", err)
			}
		}
	}

	// 2. Bad state blob HMAC must return ErrBadStateBlob.
	{
		cConn, sConn := net.Pipe()
		defer cConn.Close()
		defer sConn.Close()
		srvH := New()
		srvH.Address = netip.MustParseAddrPort("127.0.0.1:13724")
		wrongKey := append([]byte(nil), blobKey...)
		wrongKey[0] ^= 0xFF
		srvH.BlobKey = wrongKey
		go func() {
			_, _ = srvH.Server(sConn, 7, func(uint64) (Keys, error) { return keys, nil })
		}()
		cliH := New()
		cliH.BlobKey = blobKey
		if _, err := cliH.Client(cConn, 11, keys); !errors.Is(err, ErrBadStateBlob) {
			t.Fatalf("wrong BlobKey HMAC: got %v, want ErrBadStateBlob", err)
		}
	}

	// 3. Non-zero challenge difficulty must return ErrBadChallenge.
	{
		cConn, sConn := net.Pipe()
		defer cConn.Close()
		defer sConn.Close()
		go func() {
			buf := make([]byte, len(helloClient))
			_, _ = sConn.Read(buf)
			_, _ = sConn.Write(helloServer)
			msg := make([]byte, clientMessageSize)
			_, _ = sConn.Read(msg)
			challenge := make([]byte, 2*nonceSize+1)
			_, _ = rand.Read(challenge)
			challenge[nonceSize] = 1 // non-zero difficulty
			_, _ = sConn.Write(challenge)
		}()
		cliH := New()
		cliH.BlobKey = blobKey
		if _, err := cliH.Client(cConn, 12, keys); !errors.Is(err, ErrBadChallenge) {
			t.Fatalf("non-zero difficulty: got %v, want ErrBadChallenge", err)
		}
	}
}

func TestServerWithSeqNeverCallsSeqForOnBadProof(t *testing.T) {
	keys := testReferralKeys()
	cConn, sConn := net.Pipe()
	defer cConn.Close()
	defer sConn.Close()

	srvH := New()
	srvH.Address = netip.MustParseAddrPort("127.0.0.1:13724")
	srvH.BlobKey = testBlobKey()

	seqCalled := false
	done := make(chan error, 1)
	go func() {
		_, err := srvH.ServerWithSeq(sConn, func(uint64) (Keys, error) { return keys, nil }, func(uint64, Keys) (uint32, error) {
			seqCalled = true
			return 1, nil
		})
		done <- err
	}()

	// Client sends valid hello + cid, reads challenge, then sends a bogus proof.
	_, _ = cConn.Write(helloClient)
	_, _ = cConn.Read(make([]byte, len(helloServer)))
	hello := make([]byte, clientMessageSize)
	hello[0] = 1
	_, _ = cConn.Write(hello)
	_, _ = cConn.Read(make([]byte, 2*nonceSize+1))
	badProof := make([]byte, clientMessageSize)
	_, _ = cConn.Write(badProof)

	if err := <-done; !errors.Is(err, ErrBadProof) {
		t.Fatalf("expected ErrBadProof, got %v", err)
	}
	if seqCalled {
		t.Fatal("ServerWithSeq invoked seqFor before verifying client proof")
	}
}
