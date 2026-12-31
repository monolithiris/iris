// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"openwatch/internal/bits"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/link"
	"openwatch/internal/game/messages"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

type friendBotGame struct {
	conn   net.Conn
	cipher *link.Cipher
	window link.ReceiveWindow
	id     uint32
	seq    uint32
}

func startFriendBotGame(ctx context.Context, handoff jamcodec.Message, codec *messages.Codec, hero uint64) (context.CancelFunc, error) {
	if jamcodec.BoolAt(handoff, "+0x78") {
		return nil, errors.New("friend-bot only supports a plain game handoff")
	}
	entry := jamcodec.MessageAt(handoff, "+0x80")
	var in, out gamehost.Key
	var host [64]byte
	if !friendBotBytes(host[:], jamcodec.ListAt(entry, "+0x2E")) ||
		!friendBotBytes(in[:], jamcodec.ListAt(entry, "+0xAE")) ||
		!friendBotBytes(out[:], jamcodec.ListAt(entry, "+0xCE")) {
		return nil, errors.New("invalid friend-bot game handoff")
	}
	ip, _, _ := bytes.Cut(host[:], []byte{0})
	addr := net.JoinHostPort(string(ip), strconv.FormatUint(jamcodec.UintAt(entry, "+0x2C"), 10))
	cipher, err := link.NewCipher(out[:], in[:])
	if err != nil {
		return nil, err
	}
	initial, err := friendBotGameSetup(codec, hero)
	if err != nil {
		return nil, err
	}
	dial := net.Dialer{Timeout: 2 * time.Second}
	conn, err := dial.DialContext(ctx, "udp4", addr)
	if err != nil {
		return nil, err
	}
	game := friendBotGame{conn: conn, cipher: cipher, id: uint32(jamcodec.UintAt(entry, "+0x28"))}
	var bufr [65536]byte
	connected := false
	for range 4 {
		if err = game.send(link.SYN, link.KindControl, nil); err != nil {
			break
		}
		packet, ok := game.read(bufr[:], 500*time.Millisecond)
		if ok && packet.Flags&(link.SYN|link.ACK) == link.SYN|link.ACK {
			connected = true
			break
		}
	}
	if !connected {
		conn.Close()
		if err == nil {
			err = fmt.Errorf("no game handshake from %s", addr)
		}
		return nil, err
	}
	if err := game.send(link.ACK, link.KindFrame, initial); err != nil {
		conn.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer conn.Close()
		defer game.send(link.FIN|link.ACK, link.KindControl, nil)
		game.keepOpen(ctx, initial)
	}()
	return func() {
		cancel()
		<-done
	}, nil
}

func friendBotBytes(dst []byte, src []any) bool {
	if len(src) != len(dst) {
		return false
	}
	for i, raw := range src {
		n, ok := jamcodec.Uint(raw)
		if !ok || n > 255 {
			return false
		}
		dst[i] = byte(n)
	}
	return true
}

func friendBotGameSetup(codec *messages.Codec, hero uint64) ([]byte, error) {
	loaded, err := codec.Encode(messages.MapLoadedID, jamcodec.Message{})
	if err != nil {
		return nil, err
	}
	pick, err := codec.Encode(messages.GameMessageID, jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": uint32(0)}, "+0x80": heroselect.PickBag(hero),
		"+0xA8": uint64(guidname.MessagePickHero), "+0xB0": 0,
	})
	if err != nil {
		return nil, err
	}
	w := &bits.Writer{}
	if err := messages.WriteChannel(w, []messages.Reliable{{Seq: 0, Message: loaded}, {Seq: 1, Message: pick}}, nil); err != nil {
		return nil, err
	}
	data, _ := w.Bytes()
	return data, nil
}

func (g *friendBotGame) send(flags, kind uint8, data []byte) error {
	packet, err := g.cipher.Seal(link.Packet{
		Conn: g.id, Seq: g.seq, Ack: g.window.Expected, AckBits: g.window.Bits,
		Flags: flags, Kind: kind, Payload: data,
	})
	if err != nil {
		return err
	}
	g.seq++
	if err := g.conn.SetWriteDeadline(time.Now().Add(250 * time.Millisecond)); err != nil {
		return err
	}
	_, err = g.conn.Write(packet)
	return err
}

func (g *friendBotGame) read(buf []byte, wait time.Duration) (link.Packet, bool) {
	if g.conn.SetReadDeadline(time.Now().Add(wait)) != nil {
		return link.Packet{}, false
	}
	n, err := g.conn.Read(buf)
	if err != nil {
		return link.Packet{}, false
	}
	p, ok := g.cipher.Open(buf[:n])
	return p, ok && p.Conn == g.id && g.window.Accept(p.Seq)
}

func (g *friendBotGame) keepOpen(ctx context.Context, initial []byte) {
	var buf [65536]byte
	seq := g.seq - 1
	next := time.Now().Add(200 * time.Millisecond)
	for ctx.Err() == nil {
		if p, ok := g.read(buf[:], max(time.Until(next), 0)); ok {
			if p.Flags&link.FIN != 0 {
				return
			}
			if delivered, _ := link.Delivery(seq, p.Ack, p.AckBits); delivered {
				initial = nil
			}
		}
		if time.Now().Before(next) {
			continue
		}
		kind := uint8(link.KindControl)
		if len(initial) > 0 {
			kind, seq = link.KindFrame, g.seq
		}
		if err := g.send(link.ACK, kind, initial); err != nil {
			return
		}
		next = time.Now().Add(200 * time.Millisecond)
	}
}
