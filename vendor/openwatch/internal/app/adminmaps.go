// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"

	"openwatch/internal/admin"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/mapinfo"
	"openwatch/internal/gamehost"
	"openwatch/internal/guid"
)

// The acts that let an add-on draw a map and what moves on it. They only read. The first words of their errors are fixed,
// because the add-ons are in other repositories.

func (srv *Server) registerMapActs(a *admin.Server) {
	a.Handle("map.collision", srv.mapCollision)
	a.Handle("map.objects", mapAct(func(id uint64, mode *uint64) (any, error) { return srv.mapInfo().Objects(id, mode) }))
	a.Handle("map.volumes", mapAct(func(id uint64, mode *uint64) (any, error) { return srv.mapInfo().Volumes(id, mode) }))
	a.Handle("map.routes", mapAct(func(id uint64, _ *uint64) (any, error) { return srv.mapInfo().Routes(id) }))
	a.Handle("match.snapshot", func(args map[string]string) (any, error) {
		m, err := srv.runningMatch(args["match"])
		if err != nil {
			return nil, err
		}
		return snapshotOf(m, srv.connectedNames()), nil
	})
}

// mapAct is an act on the map, and the game mode when there is one, that its arguments name.
func mapAct(read func(id uint64, mode *uint64) (any, error)) admin.Act {
	return func(args map[string]string) (any, error) {
		id, err := mapArg(args)
		if err != nil {
			return nil, err
		}
		var mode *uint64
		if text := strings.TrimSpace(args["mode"]); text != "" {
			g, err := guid.Parse(text)
			if err != nil {
				return nil, fmt.Errorf("bad mode: %q is no GUID", text)
			}
			mode = &g
		}
		reply, err := read(id, mode)
		if errors.Is(err, mapinfo.ErrNoMap) {
			return nil, noMapData(id)
		}
		return reply, err
	}
}

func mapArg(args map[string]string) (uint64, error) {
	id, err := guid.Parse(strings.TrimSpace(args["map"]))
	if err != nil {
		return 0, fmt.Errorf("bad map: %q is no GUID", args["map"])
	}
	return id, nil
}

func noMapData(id uint64) error { return fmt.Errorf("no data for map %s", guid.Format(id)) }

func (srv *Server) mapInfo() mapinfo.Source {
	return mapinfo.Source{Graphs: srv.deps.Graphs, Table: srv.deps.Objects, Bots: srv.deps.Bots, Modes: srv.deps.Maps.Modes}
}

// cutParts keeps the collision parts of the last map that was asked for, because a client asks for one page after another. Its
// zero value is ready.
type cutParts struct {
	mu    sync.Mutex // also held while a map is built, so that nobody builds it a second time
	id    uint64
	parts []collision.Part
}

func (c *cutParts) of(id uint64, load func() (*collision.Cache, error)) ([]collision.Part, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.parts == nil || c.id != id {
		cache, err := load()
		if err != nil {
			return nil, err
		}
		c.id, c.parts = id, cache.Parts()
	}
	return c.parts, nil
}

// trianglesPerPage keeps a page, 48 bytes of base64 a triangle, well under the 16 MiB that a client reads.
const trianglesPerPage = 100_000

type collisionPart struct {
	Part      string `json:"part"`
	Title     string `json:"title"`
	Triangles int    `json:"triangles"`
}

type walkerReply struct {
	Height  float64 `json:"height"`
	Radius  float64 `json:"radius"`
	Eye     float64 `json:"eye"`
	Run     float64 `json:"run"`
	Jump    float64 `json:"jump"`
	Gravity float64 `json:"gravity"`
	Step    float64 `json:"step"`
	Source  string  `json:"source"`
}

type collisionReply struct {
	Map    string          `json:"map"`
	Parts  []collisionPart `json:"parts"`
	Walker walkerReply     `json:"walker"`
}

type collisionPage struct {
	Map       string `json:"map"`
	Part      string `json:"part"`
	Triangles int    `json:"triangles"`
	From      int    `json:"from"`
	Count     int    `json:"count"`
	Data      string `json:"data"`
}

func (srv *Server) mapCollision(args map[string]string) (any, error) {
	id, err := mapArg(args)
	if err != nil {
		return nil, err
	}
	name, _ := srv.deps.Maps.Name(id)
	parts, err := srv.cut.of(id, func() (*collision.Cache, error) { return srv.library.Cache(id, name) })
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, noMapData(id)
	case err != nil:
		return nil, fmt.Errorf("the collision of map %s: %w", guid.Format(id), err)
	}
	if part := strings.TrimSpace(args["part"]); part != "" {
		return pageOf(id, parts, part, args["from"])
	}
	reply := collisionReply{Map: guid.Format(id), Parts: []collisionPart{}, Walker: srv.walker()}
	for _, p := range parts {
		reply.Parts = append(reply.Parts, collisionPart{p.Name, p.Title, p.Triangles()})
	}
	return reply, nil
}

// walker is the server's standard body for moving players, that of a hero without data of its own.
func (srv *Server) walker() walkerReply {
	body := srv.deps.Movers.Default()
	return walkerReply{Height: body.StandHeight, Radius: body.StandRadius, Eye: body.Eye, Run: body.RunForward, Jump: body.JumpSpeed,
		Gravity: srv.deps.Movers.Gravity() * body.GravityScale, Step: body.StepDown, Source: "mover.Movers.Default"}
}

// pageOf is a page of a part's triangles, from a triangle on.
func pageOf(id uint64, parts []collision.Part, name, fromText string) (any, error) {
	var part collision.Part
	names := make([]string, len(parts))
	for i, p := range parts {
		if names[i] = p.Name; p.Name == name {
			part = p
		}
	}
	if part.Name == "" {
		return nil, fmt.Errorf("bad part: the map has no part %q, only %s", name, strings.Join(names, ", "))
	}
	from := 0
	if text := strings.TrimSpace(fromText); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 0 || n >= part.Triangles() {
			return nil, fmt.Errorf("bad from: %q is no triangle of the part %s, which has %d, counted from 0", text, name, part.Triangles())
		}
		from = n
	}
	count := min(trianglesPerPage, part.Triangles()-from)
	data := make([]byte, 0, count*9*4)
	for _, v := range part.Corners[from*9 : (from+count)*9] {
		data = binary.LittleEndian.AppendUint32(data, math.Float32bits(v))
	}
	return collisionPage{guid.Format(id), name, part.Triangles(), from, count, base64.StdEncoding.EncodeToString(data)}, nil
}

type snapshotReply struct {
	Match    string           `json:"match"`
	Map      string           `json:"map"`
	Mode     string           `json:"mode"`
	Tick     int              `json:"tick"`
	Entities []snapshotEntity `json:"entities"`
}

// snapshotEntity is a body with a place in the match. The order of the keys is fixed.
type snapshotEntity struct {
	ID       string     `json:"id"`
	Kind     string     `json:"kind"`
	Account  string     `json:"account,omitempty"`
	Team     *int       `json:"team,omitempty"`
	Hero     string     `json:"hero,omitempty"`
	Position [3]float64 `json:"position"`
	Yaw      float64    `json:"yaw"`
	Pitch    float64    `json:"pitch,omitempty"`
	Alive    bool       `json:"alive"`
	// Health is the body's pools now (autotest expecthp); none for a body with no pools.
	Health *float64 `json:"health,omitempty"`
	// Route and Ahead: a routed object's distance along its route (m) and the route's unit tangent there.
	Route *float64    `json:"route,omitempty"`
	Ahead *[3]float64 `json:"ahead,omitempty"`
}

func rounded(v, steps float64) float64 { return math.Round(v*steps)/steps + 0 } // + 0 makes a 0 of the -0 of a small negative v

func roundedPlace(p [3]float64) [3]float64 {
	return [3]float64{rounded(p[0], 1000), rounded(p[1], 1000), rounded(p[2], 1000)}
}

// snapshotOf writes out where the bodies of a match are; named has the names of the connected accounts by account number.
func snapshotOf(s gamehost.MatchSnapshot, named map[uint64]string) snapshotReply {
	reply := snapshotReply{matchText(s.Match), guid.Format(s.MapGUID), guid.Format(s.ModeGUID), s.Tick, []snapshotEntity{}}
	for _, b := range s.Bodies {
		e := snapshotEntity{ID: fmt.Sprintf("0x%08X", b.Entity), Kind: b.Kind, Account: b.Name, Position: roundedPlace(b.Position),
			Yaw: rounded(b.Yaw, 10), Pitch: rounded(b.Pitch, 10), Alive: b.Alive, Health: b.Health}
		if name := named[b.Account]; b.Kind == gamehost.BodyPlayer && name != "" {
			e.Account = name
		}
		if b.Team >= 0 {
			e.Team = &b.Team
		}
		if b.Hero != 0 {
			e.Hero = guid.Format(b.Hero)
		}
		if b.Routed {
			route, ahead := rounded(b.Route, 1000), roundedPlace(b.Ahead)
			e.Route, e.Ahead = &route, &ahead
		}
		reply.Entities = append(reply.Entities, e)
	}
	return reply
}
