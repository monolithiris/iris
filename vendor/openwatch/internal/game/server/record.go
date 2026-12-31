// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"openwatch/internal/game/link"
	"openwatch/internal/gamehost"
)

// The recording of a session: the input of one match in the order the server took it, so that a later build can play it again offline and
// name the first datagram that comes out otherwise. Of what the server sent only a hash is kept. A datagram dropped before its connection
// is known is in no recording.
//
// A recording is a folder, <root>/<date and time>-<label>: match.replay.jsonl, and player-<account>-<connection>.replay.jsonl for each
// link. A line is one JSON object (recordLine), which other tools read too. The files hold session keys and players' names: they belong in
// the logs folder and never in a repository.

// EnvSessionRecord is the switch that has the matches made while it is on recorded.
const EnvSessionRecord = "OW174_SESSION_RECORD"

// recording is a match's open recording.
type recording struct {
	dir     string
	first   int64 // the match time of the first line, in ns
	file    *recordFile
	players map[uint64]*recordFile // by connection
}

type recordFile struct {
	f   *os.File
	buf *bufio.Writer
}

// recordLine is a line: its number, its time and one of the others.
type recordLine struct {
	N  int64   `json:"n"`  // the server's running number over all files: the order of the events
	NS int64   `json:"ns"` // the match time
	T  float64 `json:"t"`  // seconds since the first line

	Init    any           `json:"init,omitempty"`    // a file's first line: RecordedMatch or RecordedLink
	Handoff *RecordedLink `json:"handoff,omitempty"` // a link the match gave out (match file)
	Tick    *recordTick   `json:"tick,omitempty"`    // (match file)
	Call    *RecordedCall `json:"call,omitempty"`    // a call of the lobby (match file)
	Hex     string        `json:"hex,omitempty"`     // a client's datagram, still sealed (player file)
	Peer    string        `json:"peer,omitempty"`    // where it came from
	Sent    *recordSent   `json:"sent,omitempty"`    // a datagram sent (player file)
	End     string        `json:"end,omitempty"`     // why the recording is over (match file)
}

// RecordedMatch is the first line of a match's file: what the match was made with.
type RecordedMatch struct {
	Match    gamehost.MatchID      `json:"match"`
	Label    string                `json:"label"`
	Spec     gamehost.MapSpec      `json:"map"`
	Card     uint64                `json:"card"`
	Players  []gamehost.PlayerSpec `json:"players"`
	Tick     int                   `json:"tick"`
	Switches map[string]string     `json:"switches"`
	Steering bool                  `json:"clock_steering"`
	Every    int                   `json:"send_every"`
}

// RecordedLink is a player's link, with the keys that open its datagrams.
type RecordedLink struct {
	Conn    uint64           `json:"conn"`
	Account uint64           `json:"account"`
	Name    string           `json:"name"`
	KeyIn   gamehost.Key     `json:"key_in"`
	KeyOut  gamehost.Key     `json:"key_out"`
	Match   gamehost.MatchID `json:"match"`
}

// recordTick is a tick that ran: its number and match time.
type recordTick struct {
	Number int     `json:"number"`
	Now    float64 `json:"now"`
	Every  int     `json:"every,omitempty"` // the ticks between datagrams from this tick on, when not 1 (EnvSendEvery)
}

// RecordedCall is a call of the lobby that alters a match: its name and those of its arguments the call has.
type RecordedCall struct {
	Name       string                `json:"name"`
	Account    uint64                `json:"account,omitempty"`
	Match      *gamehost.MatchID     `json:"match,omitempty"`
	Hero       uint64                `json:"hero,omitempty"`
	Difficulty gamehost.Difficulty   `json:"difficulty,omitempty"`
	Bot        *gamehost.BotOptions  `json:"bot,omitempty"`
	Share      float64               `json:"share,omitempty"`
	Seconds    float64               `json:"seconds,omitempty"`
	Skin       *gamehost.Skin        `json:"skin,omitempty"`
	Reason     string                `json:"reason,omitempty"`
	Conn       uint64                `json:"conn,omitempty"`
	Side       gamehost.Side         `json:"side,omitempty"`
	Team       *int                  `json:"team,omitempty"`
	Players    []gamehost.PlayerSpec `json:"players,omitempty"`
}

// recordSent is a datagram the server sent: its sequence number, its length and its SHA-256.
type recordSent struct {
	Seq uint32 `json:"seq"`
	Len int    `json:"len"`
	SHA string `json:"sha"`
}

// startRecording begins the recording of a match that was just made, when the server records (Config.Record).
func (r *runner) startRecording(m Match, spec gamehost.MapSpec, players []gamehost.PlayerSpec, card uint64, handoffs []gamehost.Handoff) {
	if r.server.cfg.Record == nil {
		return
	}
	root := r.server.cfg.Record()
	if root == "" {
		return
	}
	label := strings.ReplaceAll(m.Label(), " ", "-")
	dir := filepath.Join(root, time.Now().Format("2006-01-02_150405")+"-"+label)
	file, err := openRecordFile(filepath.Join(dir, "match.replay.jsonl"))
	if err != nil {
		r.server.cfg.Log.Warnf("[game] %s is not recorded: %v", m.Label(), err)
		return
	}
	at := r.server.clock.atNS(r.now())
	rec := &recording{dir: dir, first: at, file: file, players: map[uint64]*recordFile{}}
	if r.recordings == nil {
		r.recordings = map[Match]*recording{}
	}
	r.recordings[m] = rec
	var switches map[string]string
	if r.server.cfg.Switches != nil {
		switches = r.server.cfg.Switches()
	}
	r.recordLine(rec, rec.file, at, recordLine{Init: RecordedMatch{
		Match: m.ID(), Label: m.Label(), Spec: spec, Card: card, Players: players, Tick: r.tick, Switches: switches,
		Steering: r.server.cfg.ClockSteering, Every: r.server.cfg.SendEvery,
	}})
	r.recordHandoffs(m, players, handoffs)
	r.server.cfg.Log.Infof("[game] %s is recorded in %s", m.Label(), dir)
}

// recordHandoffs writes the links a match gave out and begins their files.
func (r *runner) recordHandoffs(m Match, players []gamehost.PlayerSpec, handoffs []gamehost.Handoff) {
	rec := r.recordings[m]
	if rec == nil {
		return
	}
	at := r.server.clock.atNS(r.now())
	for i, h := range handoffs {
		l := RecordedLink{Conn: h.Conn, KeyIn: h.KeyIn, KeyOut: h.KeyOut, Match: h.Match}
		if i < len(players) {
			l.Account, l.Name = players[i].Account, players[i].Name
		}
		r.recordLine(rec, rec.file, at, recordLine{Handoff: &l})
		f, err := openRecordFile(filepath.Join(rec.dir, fmt.Sprintf("player-%d-%d.replay.jsonl", l.Account, l.Conn)))
		if err != nil {
			r.server.cfg.Log.Warnf("[game] %s: the link %d is not recorded: %v", m.Label(), l.Conn, err)
			continue
		}
		rec.players[h.Conn] = f
		r.recordLine(rec, f, at, recordLine{Init: l})
	}
}

// recordCall writes a call of the lobby to the match's recording; to every recording with a nil match.
func (r *runner) recordCall(m Match, call RecordedCall) {
	at := r.server.clock.atNS(r.now())
	for match, rec := range r.recordings {
		if m == nil || match == m {
			c := call
			r.recordLine(rec, rec.file, at, recordLine{Call: &c})
		}
	}
}

// recordCallOf writes a call about an account to the recording of its match.
func (r *runner) recordCallOf(account uint64, call RecordedCall) {
	if len(r.recordings) == 0 {
		return
	}
	if r.match != nil {
		call.Account = account
		r.recordCall(r.match, call)
	}
}

// recordTicks writes a tick to every recording.
func (r *runner) recordTicks(at time.Time, now float64, every int) {
	if len(r.recordings) == 0 {
		return
	}
	ns := r.server.clock.atNS(at)
	for _, rec := range r.recordings {
		tick := &recordTick{Number: r.tick, Now: now}
		if every != 1 {
			tick.Every = every
		}
		r.recordLine(rec, rec.file, ns, recordLine{Tick: tick})
	}
}

// recordIn writes a client's datagram as it came, sealed.
func (r *runner) recordIn(m Match, conn uint64, data []byte, from *net.UDPAddr, at time.Time) {
	rec := r.recordings[m]
	if rec == nil || rec.players[conn] == nil {
		return
	}
	peer := ""
	if from != nil {
		peer = from.String()
	}
	r.recordLine(rec, rec.players[conn], r.server.clock.atNS(at), recordLine{Hex: hex.EncodeToString(data), Peer: peer})
}

// recordOut writes the hash of a datagram sent.
func (r *runner) recordOut(c *Client, p link.Packet, datagram []byte) {
	rec := r.recordings[c.match]
	if rec == nil || rec.players[c.conn] == nil {
		return
	}
	sum := sha256.Sum256(datagram)
	r.recordLine(rec, rec.players[c.conn], r.server.clock.atNS(r.now()), recordLine{Sent: &recordSent{p.Seq, len(datagram), hex.EncodeToString(sum[:])}})
}

// flushRecordings, once a tick, writes out what the recordings hold and ends those of the matches that are over.
func (r *runner) flushRecordings() {
	for m, rec := range r.recordings {
		ended := false
		r.safely("recording", func() { ended = m.Ended() })
		if ended {
			r.endRecording(m, rec, "the match ended")
			continue
		}
		rec.flush(r.server.cfg.Log)
	}
}

// endRecordings ends every recording, with the reason for its last line.
func (r *runner) endRecordings(why string) {
	for m, rec := range r.recordings {
		r.endRecording(m, rec, why)
	}
}

func (r *runner) endRecording(m Match, rec *recording, why string) {
	r.recordLine(rec, rec.file, r.server.clock.atNS(r.now()), recordLine{End: why})
	rec.flush(r.server.cfg.Log)
	for _, f := range append([]*recordFile{rec.file}, mapValues(rec.players)...) {
		if err := f.f.Close(); err != nil {
			r.server.cfg.Log.Warnf("[game] the recording %s: %v", rec.dir, err)
		}
	}
	delete(r.recordings, m)
}

// mapValues are a map's values, in any order.
func mapValues(files map[uint64]*recordFile) []*recordFile {
	out := make([]*recordFile, 0, len(files))
	for _, f := range files {
		out = append(out, f)
	}
	return out
}

// flush writes out what the recording's files hold.
func (rec *recording) flush(log interface{ Warnf(string, ...any) }) {
	for _, f := range append([]*recordFile{rec.file}, mapValues(rec.players)...) {
		if err := f.buf.Flush(); err != nil {
			log.Warnf("[game] the recording %s: %v", rec.dir, err)
		}
	}
}

func (r *runner) recordLine(rec *recording, f *recordFile, ns int64, line recordLine) {
	line.N, line.NS, line.T = r.server.recordCount.Add(1), ns, float64(ns-rec.first)/1e9
	b, err := json.Marshal(line)
	if err != nil {
		r.server.cfg.Log.Warnf("[game] the recording %s: %v", rec.dir, err)
		return
	}
	f.buf.Write(append(b, '\n')) // an error stays in the buffer until the flush
}

// openRecordFile makes a file of a recording, and its folders.
func openRecordFile(path string) (*recordFile, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	return &recordFile{f: f, buf: bufio.NewWriterSize(f, 64<<10)}, nil
}
