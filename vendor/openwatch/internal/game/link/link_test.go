// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package link

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type vectors struct {
	Window []struct {
		Seq      uint32 `json:"seq"`
		IsNew    bool   `json:"is_new"`
		Accepted bool   `json:"accepted"`
		Expected uint32 `json:"expected"`
		Bits     uint64 `json:"bits"`
	} `json:"window"`
	Deliveries []struct {
		Seq    uint32 `json:"seq"`
		Ack    uint32 `json:"ack"`
		Bits   uint64 `json:"bits"`
		Result *bool  `json:"result"`
	} `json:"deliveries"`
}

func loadJSON(t *testing.T, name string, v any) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatal(err)
	}
}

func samePacket(a, b Packet) bool {
	return a.Conn == b.Conn && a.Kind == b.Kind && a.Seq == b.Seq && a.Ack == b.Ack && a.AckBits == b.AckBits &&
		a.Flags == b.Flags && bytes.Equal(a.Payload, b.Payload)
}

// sealHex seals p and gives the datagram in hex.
func sealHex(t *testing.T, c *Cipher, p Packet) string {
	t.Helper()
	sealed, err := c.Seal(p)
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(sealed)
}

// Catches: a reliable message that is lost or arrives twice.
// Oracle: the window and delivery steps of gamelink.json, by ow-private-server@0ce61e97d6 (base).
func TestTheReceiveWindowAndDeliveryMatchTheVectors(t *testing.T) {
	var v vectors
	loadJSON(t, "gamelink", &v)
	var w ReceiveWindow
	for i, s := range v.Window {
		if w.IsNew(s.Seq) != s.IsNew {
			t.Errorf("step %d: IsNew differs", i)
		}
		if w.Accept(s.Seq) != s.Accepted || w.Expected != s.Expected || w.Bits != s.Bits {
			t.Errorf("step %d: expected %d bits %b, the vectors %d %b", i, w.Expected, w.Bits, s.Expected, s.Bits)
		}
	}
	for i, d := range v.Deliveries {
		arrived, known := Delivery(d.Seq, d.Ack, d.Bits)
		if known != (d.Result != nil) || (known && arrived != *d.Result) {
			t.Errorf("delivery %d: %v %v, the vectors %v", i, arrived, known, d.Result)
		}
	}
}

// Datagrams with salts, which two other implementations of the link seal alike, byte for byte.
// Catches: a salted datagram of the server that the client cannot open.
// Oracle: Gamayun and Gibraltar, which seal these inputs to the same bytes (commit 2c53b1c6 names them).
func TestSaltedDatagramsAreSealedAndOpenedLikeTheVectors(t *testing.T) {
	var v struct {
		Sealed []struct {
			KeyIn      string `json:"key_in"`
			KeyOut     string `json:"key_out"`
			SaltIn     uint64 `json:"salt_in"`
			SaltOut    uint64 `json:"salt_out"`
			Conn       uint32 `json:"conn"`
			Kind       uint8  `json:"kind"`
			Seq        uint32 `json:"seq"`
			Ack        uint32 `json:"ack"`
			AckBits    uint64 `json:"ack_bits"`
			Flags      uint8  `json:"flags"`
			Payload    string `json:"payload"`
			FromServer string `json:"from_server"`
			FromClient string `json:"from_client"`
		} `json:"sealed"`
	}
	loadJSON(t, "saltedlink", &v)
	if len(v.Sealed) == 0 {
		t.Fatal("no vectors")
	}
	for i, s := range v.Sealed {
		in, _ := hex.DecodeString(s.KeyIn)
		out, _ := hex.DecodeString(s.KeyOut)
		server, err := NewSaltedCipher(in, out, s.SaltIn, s.SaltOut)
		if err != nil {
			t.Fatal(err)
		}
		client, err := NewSaltedCipher(out, in, s.SaltOut, s.SaltIn)
		if err != nil {
			t.Fatal(err)
		}
		payload, _ := hex.DecodeString(s.Payload)
		p := Packet{s.Conn, s.Kind, s.Seq, s.Ack, s.AckBits, s.Flags, payload}
		if got := sealHex(t, server, p); got != s.FromServer {
			t.Errorf("%d: the server seals %s", i, got)
		}
		if got := sealHex(t, client, p); got != s.FromClient {
			t.Errorf("%d: the client seals %s", i, got)
		}
		fromClient, _ := hex.DecodeString(s.FromClient)
		fromServer, _ := hex.DecodeString(s.FromServer)
		if opened, ok := server.Open(fromClient); !ok || !samePacket(opened, p) {
			t.Errorf("%d: the server opened %+v, %v", i, opened, ok)
		}
		if opened, ok := client.Open(fromServer); !ok || !samePacket(opened, p) {
			t.Errorf("%d: the client opened %+v, %v", i, opened, ok)
		}
		unsalted, _ := NewCipher(in, out)
		if _, ok := unsalted.Open(fromClient); ok {
			t.Errorf("%d: opened without its salt", i)
		}
	}
}

// Two SYNs the client sent, recorded from its own sends in a run: sealed with the key of the 20600 it sends with
// and the salt 1 that 20600 held at +0x18. They pin the nonce of what the client sends, the salt's eight bytes then
// the seq as a u32, little-endian (with the salt 1 a u64 salt and a u32 one followed by four zero bytes look the
// same), the header as additional data and the tag's place. The run used one key both ways and the SYNs carry no
// payload, so they say nothing of which key is which, of the payload's encryption, or of the server's direction.
// Catches: a server for which a client's very first datagrams stay shut.
// Oracle: two SYNs of the real client, out of a test of Gibraltar's (its MIT notice is in commit 2c53b1c6).
func TestTwoSYNsTheClientSent(t *testing.T) {
	key, _ := hex.DecodeString("546e32a8f53834a071b15ea2750b7eecac885ae093fec4faa5cc16c9a3767457")
	server, err := NewSaltedCipher(key, key, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewSaltedCipher(key, key, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	unsalted, err := NewCipher(key, make([]byte, 32)) // opens with the key under the salt 0
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range []string{
		"b67b32c28d10d1ffdc6f5725005634120000000000000000000000000000000001ad",
		"e2caafb420a3ae803369d14c005634120100000000000000000000000000000001ad",
	} {
		raw, _ := hex.DecodeString(s)
		want := Packet{Conn: 0x1234560, Kind: KindControl, Seq: uint32(i), Flags: SYN}
		opened, ok := server.Open(raw)
		if !ok || !samePacket(opened, want) {
			t.Errorf("SYN %d: opened %+v, %v", i+1, opened, ok)
		}
		if got, err := client.Seal(want); err != nil || !bytes.Equal(got, raw) {
			t.Errorf("SYN %d: sealed %x, %v", i+1, got, err)
		}
		if _, ok := unsalted.Open(raw); ok {
			t.Errorf("SYN %d opened under the salt 0", i+1)
		}
	}
}

// A datagram sealed over a used one, longer or shorter, is the one Seal makes, and the other side opens it.
func TestADatagramSealedInUsedRoomIsSealsOwn(t *testing.T) {
	pair := func() (*Cipher, *Cipher) {
		a, b := bytes.Repeat([]byte{7}, 32), bytes.Repeat([]byte{8}, 32)
		out, err := NewCipher(a, b)
		if err != nil {
			t.Fatal(err)
		}
		in, err := NewCipher(b, a)
		if err != nil {
			t.Fatal(err)
		}
		return out, in
	}
	plain, _ := pair()
	reused, in := pair()
	var room []byte
	for i, size := range []int{900, 3, 0, 1200, 1199, 40} {
		p := Packet{Conn: 5, Kind: KindFrame, Seq: uint32(i + 1), Payload: bytes.Repeat([]byte{byte(i + 1)}, size)}
		want, err := plain.Seal(p)
		if err != nil {
			t.Fatal(err)
		}
		if room, err = reused.SealInto(room, p); err != nil || !bytes.Equal(room, want) {
			t.Fatalf("%d bytes sealed in used room differ from Seal's (%v)", size, err)
		}
		if got, ok := in.Open(room); !ok || !samePacket(got, p) {
			t.Fatalf("%d bytes opened as %+v", size, got)
		}
	}
}
