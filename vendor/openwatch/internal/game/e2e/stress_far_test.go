// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/gamehost"
)

// The crowd's games run in a process of their own (TestStressClients), as a server's players do on their own PCs: they then take no
// goroutine thread and no heap from the server, whose numbers are its own. The test's process asks that one for what it needs of a game
// over its stdin and stdout, a line of JSON each way. The lobby clients stay in the test's process.

const farLine = "FAR " // what starts a reply: the testing package writes to the same stdout

// farAsk is a question to the clients' process about a game.
type farAsk struct {
	ID       int
	Op       string
	Name     string
	Account  uint64
	Hero     uint64
	Index    int
	Human    int // the stressHuman it plays by, plus one (0: fightScript)
	Source   string
	Link     farLink
	Host     string
	Port     int
	Handoff  gamehost.Handoff
	On       bool
	Entities []uint32
}

type farLink struct {
	Ping, Jitter, SpikeFor time.Duration
	Loss, Spike            float64
}

// farReply is its answer.
type farReply struct {
	ID     int
	Err    string
	Status seatStatus
	Moved  []uint32
}

// seatStatus is what the test wants to know of a seat's game.
type seatStatus struct {
	Deaths  int
	ReadErr string
	Place   [3]float64
	Placed  bool
	Home    bool
}

// farGames is the test's end of the clients' process.
type farGames struct {
	cmd  *exec.Cmd
	in   io.WriteCloser
	done chan struct{}

	mu      sync.Mutex
	next    int
	waiting map[int]chan farReply
}

// startFarGames starts the clients' process from this same test binary.
func startFarGames(t *testing.T) *farGames {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run", "^TestStressClients$", "-test.timeout", "0")
	for _, kept := range os.Environ() {
		if !strings.HasPrefix(kept, "OPENWATCH_SERVER_LOG=") { // the server's log is the server's
			cmd.Env = append(cmd.Env, kept)
		}
	}
	cmd.Env = append(cmd.Env, "OPENWATCH_STRESS_CLIENT=1")
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	f := &farGames{cmd: cmd, in: in, done: make(chan struct{}), waiting: map[int]chan farReply{}}
	go f.read(out)
	t.Cleanup(func() {
		in.Close()
		select {
		case <-f.done:
		case <-time.After(30 * time.Second):
			cmd.Process.Kill()
			<-f.done
		}
		if err := cmd.Wait(); err != nil {
			t.Errorf("the clients' process: %v", err)
		}
		stressPrint("the clients' process took %v of CPU", (cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime()).Round(time.Second))
	})
	return f
}

func (f *farGames) read(out io.Reader) {
	defer close(f.done)
	lines := bufio.NewScanner(out)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		text, ok := strings.CutPrefix(lines.Text(), farLine)
		if !ok {
			fmt.Println("clients:", lines.Text())
			continue
		}
		var reply farReply
		if err := json.Unmarshal([]byte(text), &reply); err != nil {
			fmt.Println("clients:", err)
			continue
		}
		f.mu.Lock()
		if ch := f.waiting[reply.ID]; ch != nil {
			delete(f.waiting, reply.ID)
			ch <- reply
		}
		f.mu.Unlock()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, ch := range f.waiting {
		delete(f.waiting, id)
		close(ch)
	}
	f.waiting = nil
}

// ask sends the question and waits for its answer.
func (f *farGames) ask(a farAsk) (farReply, error) {
	ch := make(chan farReply, 1)
	f.mu.Lock()
	if f.waiting == nil {
		f.mu.Unlock()
		return farReply{}, errors.New("the clients' process has gone")
	}
	f.next++
	a.ID = f.next
	f.waiting[a.ID] = ch
	raw, err := json.Marshal(a)
	if err == nil {
		_, err = f.in.Write(append(raw, '\n')) // under the lock: a line at a time
	}
	f.mu.Unlock()
	if err != nil {
		return farReply{}, err
	}
	reply, ok := <-ch
	if !ok {
		return farReply{}, errors.New("the clients' process has gone")
	}
	if reply.Err != "" {
		return reply, errors.New(reply.Err)
	}
	return reply, nil
}

// farAsked is what asks of the seat's far game carry: the name.
func (seat *fullSeat) farAsked(t *testing.T, a farAsk) farReply {
	t.Helper()
	a.Name = seat.name
	reply, err := seat.far.ask(a)
	if err != nil {
		t.Errorf("%s's game, %s: %v", seat.name, a.Op, err)
	}
	return reply
}

// connect connects the seat's game with what its 20600 says, and has it answer the server's frames.
func (seat *fullSeat) connect(t *testing.T, host string, port int, handoff gamehost.Handoff) error {
	seat.left = false
	if seat.far != nil {
		_, err := seat.far.ask(farAsk{
			Op: "connect", Name: seat.name, Account: seat.account, Hero: seat.hero, Index: seat.index, Human: seat.human, Source: seat.source.String(), Host: host, Port: port, Handoff: handoff,
			Link: farLink{Ping: seat.link.ping, Jitter: seat.link.jitter, Loss: seat.link.loss, Spike: seat.link.spike, SpikeFor: seat.link.spikeFor},
		})
		return err
	}
	game, err := connectGame(t, seat, host, port, handoff)
	if err != nil {
		return err
	}
	seat.halt()
	seat.game = game
	seat.begin(t)
	return nil
}

// setFight has the seat's game fire and use its abilities, or stop.
func (seat *fullSeat) setFight(t *testing.T, on bool) {
	if seat.far != nil {
		seat.farAsked(t, farAsk{Op: "fight", On: on})
		return
	}
	seat.fight.Store(on)
}

// pickSoon has the seat's game pick its hero again.
func (seat *fullSeat) pickSoon(t *testing.T) {
	if seat.far != nil {
		seat.farAsked(t, farAsk{Op: "again"})
		return
	}
	seat.again.Store(true)
}

// status is what the seat's game has been through.
func (seat *fullSeat) status(t *testing.T) seatStatus {
	if seat.far != nil {
		return seat.farAsked(t, farAsk{Op: "status"}).Status
	}
	g := seat.game
	home := g.sentHome()
	g.mu.Lock()
	defer g.mu.Unlock()
	s := seatStatus{Deaths: g.deaths, Place: g.place, Placed: g.placed, Home: home}
	if g.takeErr != nil {
		s.ReadErr = g.takeErr.Error()
	}
	return s
}

// moved is those of the entities whose movement records the seat's game has had.
func (seat *fullSeat) moved(t *testing.T, entities []uint32) []uint32 {
	if seat.far != nil {
		return seat.farAsked(t, farAsk{Op: "moved", Entities: entities}).Moved
	}
	g := seat.game
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []uint32
	for _, entity := range entities {
		if e := g.World[entity]; e != nil && e.Records > 0 {
			out = append(out, entity)
		}
	}
	return out
}

// leaveGame has the seat's game, already halted, say its FIN and closes it.
func (seat *fullSeat) leaveGame() error {
	if seat.far != nil {
		_, err := seat.far.ask(farAsk{Op: "leave", Name: seat.name})
		return err
	}
	defer seat.game.conn.Close()
	return seat.game.leave()
}

// dropGame closes the seat's game, already halted, with no goodbye.
func (seat *fullSeat) dropGame(t *testing.T) {
	if seat.far != nil {
		seat.farAsked(t, farAsk{Op: "drop"})
		return
	}
	seat.game.conn.Close()
}

// TestStressClients is the clients' process of TestStressCrowd: it holds the games and answers what farGames asks, until its stdin ends.
func TestStressClients(t *testing.T) {
	if os.Getenv("OPENWATCH_STRESS_CLIENT") == "" {
		t.Skip("TestStressCrowd starts it")
	}
	var mu sync.Mutex
	seats := map[string]*fullSeat{}
	send := func(reply farReply) {
		raw, err := json.Marshal(reply)
		if err != nil {
			t.Error(err)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprintf(os.Stdout, "%s%s\n", farLine, raw)
	}
	seatOf := func(a farAsk) *fullSeat {
		mu.Lock()
		defer mu.Unlock()
		seat := seats[a.Name]
		if seat == nil {
			seat = &fullSeat{name: a.Name, account: a.Account, hero: a.Hero, index: a.Index}
			if a.Human > 0 {
				seat.script = newStressHuman(a.Human - 1).play
			}
			seats[a.Name] = seat
		}
		return seat
	}
	answer := func(a farAsk) farReply {
		reply := farReply{ID: a.ID}
		seat := seatOf(a)
		var err error
		switch a.Op {
		case "connect":
			seat.source = net.ParseIP(a.Source)
			seat.link = loadOptions{ping: a.Link.Ping, jitter: a.Link.Jitter, loss: a.Link.Loss, spike: a.Link.Spike, spikeFor: a.Link.SpikeFor}
			err = seat.connect(t, a.Host, a.Port, a.Handoff)
		case "fight":
			seat.setFight(t, a.On)
		case "again":
			seat.pickSoon(t)
		case "halt":
			seat.halt()
		case "status":
			reply.Status = seat.status(t)
		case "moved":
			reply.Moved = seat.moved(t, a.Entities)
		case "leave":
			err = seat.leaveGame()
		case "drop":
			seat.dropGame(t)
		default:
			err = fmt.Errorf("no such question: %s", a.Op)
		}
		if err != nil {
			reply.Err = err.Error()
		}
		return reply
	}
	var asks sync.WaitGroup
	lines := bufio.NewScanner(os.Stdin)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var a farAsk
		if err := json.Unmarshal(lines.Bytes(), &a); err != nil {
			t.Error(err)
			continue
		}
		asks.Go(func() { send(answer(a)) })
	}
	asks.Wait()
	for _, seat := range seats {
		seat.halt()
	}
}
