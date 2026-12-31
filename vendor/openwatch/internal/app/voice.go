// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"net/netip"
	"openwatch/internal/content"
	"os"
	"sync"

	"openwatch/internal/lobby"
	"openwatch/internal/logx"
	"openwatch/internal/paths"
	"openwatch/internal/signon"
	"openwatch/internal/tasks"
	"openwatch/internal/voice"
	"openwatch/internal/voiceserver"
)

// startVoice reads local/voice.json and returns lobby signing and the welcome voice block (nil without the file).
// Built-in: listen on bind; joiners reach public_host, else the host each dialed for sign-in (loopback for none).
func startVoice(cfg Config, p paths.Paths, log logx.Logger) (lobby.Voice, *voiceserver.Server, *signon.VoiceWelcome, error) {
	vc, err := voice.Load(p.Voice, os.Getenv)
	if err != nil || vc == nil {
		return nil, nil, nil, err
	}
	if !vc.Builtin() {
		log.Infof("[voice] Voice chat on: external voice provider issuer %s, server %s", vc.Issuer, vc.Server)
		// the names, the API server's host first (Config.Names), and the ranges; never the key
		welcome := &signon.VoiceWelcome{Provider: vc.Provider, Names: vc.Names(), Networks: vc.AllowNetworks}
		return voice.NewSigner(*vc, nil), nil, welcome, nil
	}
	host := Loopback
	if cfg.Hosting {
		host = vc.Host(Loopback)
		vc.Dialed = vc.PublicHost == ""
	} else if vc.PublicHost != "" {
		log.Warnf("[voice] public_host %s is for a hosted server; this one is for this PC and is reached on loopback", vc.PublicHost)
	}
	vc.PublicHost = host
	vc.UseHost(host)
	if ip, err := netip.ParseAddr(host); err == nil && ip.IsLoopback() && (!cfg.Hosting || vc.DefaultMediaPorts) {
		// a game reaches this PC's own addresses port by port (cmd/openwatch withVoice): the host's own game, dialed too.
		// A hosted server with no media_ports of its own keeps to the ports its host was told to forward (CONNECT.md)
		if last := vc.MediaPorts[0] + voiceserver.LoopbackMediaPorts - 1; vc.MediaPorts[1] > last {
			vc.MediaPorts[1] = last
			if cfg.Hosting {
				log.Infof("[voice] Voice takes %d calls at once, on UDP %d-%d: for more, set media_ports in local\\voice.json and forward the same UDP range",
					voiceserver.LoopbackMediaPorts, vc.MediaPorts[0], vc.MediaPorts[1])
			} else {
				log.Infof("[voice] A voice server on loopback uses %d ports of media_ports, UDP %d-%d", voiceserver.LoopbackMediaPorts,
					vc.MediaPorts[0], vc.MediaPorts[1])
			}
		}
	}
	srv, err := voiceserver.Start(voiceserver.Config{
		Bind: cfg.Bind, PublicHost: host, XMPPPort: vc.XMPPPort, HTTPPort: vc.HTTPPort, MediaPorts: vc.MediaPorts,
		Dialed: vc.Dialed, Issuer: vc.Issuer, Domain: vc.Domain, Key: []byte(vc.Key),
		CallsPerAddress: vc.CallsPerAddress, TokenSeconds: vc.TokenSeconds, Log: log,
	})
	if err != nil {
		return nil, nil, nil, err
	}
	reached := host
	if vc.Dialed {
		reached = "the host each player dialed"
	}
	log.Infof("[voice] Voice chat on: the built-in server on %s, reached at %s: XMPP TCP %d, HTTP TCP %d, media UDP %d-%d",
		cfg.Bind, reached, vc.XMPPPort, vc.HTTPPort, vc.MediaPorts[0], vc.MediaPorts[1])
	welcome := &signon.VoiceWelcome{Provider: vc.Provider, Host: host, XMPPPort: vc.XMPPPort, HTTPPort: vc.HTTPPort,
		MediaPorts: vc.MediaPorts}
	if vc.Dialed {
		welcome.Host = "" // each joining game's own: the host it dialed (Server.joinWelcome)
	}
	return voice.NewSigner(*vc, nil), srv, welcome, nil
}

// roomLeaver is what voiceRooms needs of the built-in server (voiceserver.Server).
type roomLeaver interface {
	Leave(user, channel string) int
}

// voiceRooms takes accounts out of the built-in server's rooms for the lobby (lobby.VoiceRooms): the room of a party or
// team chat channel an account left, by the names the lobby signs its joins with (the account's voice user, the channel
// named after the chat channel). The leaves run on a goroutine of their own, off the lobby's lock, as a leave writes to
// the room's members' connections and may wait on one. None is ever dropped: the ones not run yet wait in a set, one
// entry per account and room however often it came, run in the order they first came.
type voiceRooms struct {
	srv  roomLeaver
	log  tasks.Warner
	mu   sync.Mutex // guards the fields below
	open bool
	wait map[[2]string]bool
	todo [][2]string // wait's entries, in order
	wake chan struct{}
	done chan struct{}
}

func newVoiceRooms(srv roomLeaver, log tasks.Warner) *voiceRooms {
	r := &voiceRooms{srv: srv, log: log, open: true, wait: map[[2]string]bool{}, wake: make(chan struct{}, 1), done: make(chan struct{})}
	go r.run()
	return r
}

// run takes the leaves that wait, until close and none is left.
func (r *voiceRooms) run() {
	defer close(r.done)
	for {
		r.mu.Lock()
		todo, open := r.todo, r.open
		r.todo, r.wait = nil, map[[2]string]bool{}
		r.mu.Unlock()
		for _, leave := range todo {
			tasks.Contain(r.log, "a leave of a voice room", func() { r.srv.Leave(leave[0], leave[1]) })
		}
		if len(todo) > 0 {
			continue
		}
		if !open {
			return
		}
		<-r.wake
	}
}

// Leave takes the account out of the voice room of chat.
func (r *voiceRooms) Leave(accountLo uint64, chat content.Message) {
	leave := [2]string{voice.UserName(accountLo), voice.ChannelName(voice.ChatChannelName(chat))}
	r.mu.Lock()
	if r.open && !r.wait[leave] {
		r.wait[leave] = true
		r.todo = append(r.todo, leave)
	}
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// close runs the leaves that wait and stops taking new ones.
func (r *voiceRooms) close() {
	r.mu.Lock()
	r.open = false
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
	<-r.done
}
