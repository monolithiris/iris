// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"sync"
	"testing"

	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/world"
)

const (
	entityID = 0xA0000101
	start    = 1000
)

var (
	fixtureOnce sync.Once
	fixtureData *fixture
	fixtureErr  error
)

// fixture is the data the body tests share.
type fixture struct {
	store   *graph.Store
	codecs  *codecs.Table
	encoder *statescript.Encoder
	decoder *decode.Decoder
}

func loadFixture(t testing.TB) *fixture {
	t.Helper()
	store := scripttest.Graphs(t)
	fixtureOnce.Do(func() {
		var table *codecs.Table
		table, fixtureErr = codecs.Load(scripttest.FindData(t))
		fixtureData = &fixture{
			store: store, codecs: table, encoder: &statescript.Encoder{Codecs: table},
			decoder: &decode.Decoder{Codecs: table, Graphs: store},
		}
	})
	if fixtureErr != nil {
		t.Fatal(fixtureErr)
	}
	return fixtureData
}

// body is a body script of a hero; mods change its config first.
func (f *fixture) body(t testing.TB, hero uint64, entity uint32, frame int, mods ...func(*driver.Config)) *driver.BodyScript {
	t.Helper()
	cfg := driver.Config{Names: scripttest.Names(),
		Hero: hero, Entity: entity, StartFrame: frame, Health: 200,
		Graphs: f.store, Encoder: f.encoder, Registry: nodes.New(),
	}
	for _, mod := range mods {
		mod(&cfg)
	}
	b, err := driver.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// client is what the client has of the body after applying the frames in order: the instances it built itself, then what
// the chunks make; each chunk is read by the codec table, as the client reads it.
type client struct {
	*decode.ClientBody
	t testing.TB
}

func (f *fixture) client(t testing.TB, hero uint64) *client {
	t.Helper()
	body, err := f.decoder.BodyForHero(hero)
	if err != nil {
		t.Fatal(err)
	}
	return &client{body, t}
}

func chunkOf(u *world.EntityUpdate) ([]byte, int) {
	raw, err := u.Chunk.Bytes()
	if err != nil {
		panic(err)
	}
	return raw, u.Chunk.Len()
}

func (c *client) apply(u *world.EntityUpdate) *decode.Frame {
	c.t.Helper()
	frame, err := c.tryApply(u)
	if err != nil {
		c.t.Fatalf("the client cannot read the chunk: %v", err)
	}
	return frame
}

func (c *client) tryApply(u *world.EntityUpdate) (*decode.Frame, error) {
	raw, n := chunkOf(u)
	return c.Apply(raw, n)
}

// emptyRegistry is the nodes registry with one state class made a plain state, as an older class was.
func plainRegistry(class string) *runtime.Registry {
	r := nodes.New()
	r.Replace(func(s *runtime.State) runtime.Hooks { return runtime.Base{State: s} }, class)
	return r
}

// withoutPayloads is the encoder as it was before these classes got their payload writers: it sends them with none.
func (f *fixture) withoutPayloads(classes ...string) *statescript.Encoder {
	return &statescript.Encoder{Codecs: f.codecs, FamilyOf: func(class string) string {
		for _, c := range classes {
			if c == class {
				return "none"
			}
		}
		return (&statescript.Encoder{Codecs: f.codecs}).Family(class)
	}}
}

func command(b *driver.BodyScript, frame, buttons int) {
	b.Run(driver.Command{Frame: frame, Buttons: buttons})
}

// oldFill charges the ultimate as the server did when the live frames the crash tests make again were sent: the whole
// cost in 60 s, a step after each command frame ran (the charge is now its own graph's, 0x0B8B).
func oldFill(b *driver.BodyScript) {
	cost, charge := b.UltCost(), expr.Float(entityVar(b, 342))
	if cost > 0 && charge < cost {
		b.SetUltCharge(min(cost, expr.F32(charge+expr.F32(cost*float64(b.FrameMS)/60000))))
	}
}

func frames(t *testing.T, b *driver.BodyScript) []*world.EntityUpdate {
	t.Helper()
	updates, err := b.Frames()
	if err != nil {
		t.Fatal(err)
	}
	return updates
}

func entityVar(b *driver.BodyScript, number int) expr.Value {
	if v := b.Comp.EntityVar(number, false); v != nil {
		return v.Value()
	}
	return nil
}
