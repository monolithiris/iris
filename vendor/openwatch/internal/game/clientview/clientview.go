// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package clientview is a model of one client built from what the server sent it, for tests: every entity update a viewer
// was sent (its create's record, its movement record, its statescript chunk), applied in the order it went, into the
// entities the client keeps, each with the graph instances, states and variables its chunks give (decode.ClientBody), and
// the RM items the client ran. A test asks the model what that client has and computes, rather than asking the server what
// it holds: a server can hold a state its clients were never sent.
//
// What it does not model (each is the client's own work, which a test must give or leave out):
// - the client's own prediction: an owner's client runs its body's graphs itself; the model only holds what the chunks
// say, so a state the owner's client begins on its own and the server never sends is not on here;
// - a remote instance's nodes: another client runs none of them but the RM items, which Ran keeps;
// - client-only nodes, except the Stack states the client runs itself (STUStatescriptStateStack with client_only, or any
// Stack of a graph the client makes itself), whose m_value Eval computes when a variable they write is read and the
// frames carry none; whether such a state is on is not known (it is taken to be on), and other client-only classes
// (a client-only SetVar, a loop's variable, a UI presenter's own state) are given by the test through the locals;
// - a variable's bindings: Var is the base the last frame carried; a bound state's output is the client's own evaluation.
package clientview

import (
	"fmt"
	"maps"
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

// Sent is one entity update as it went to the client: the tick it went in, the update, and its create or update record's
// bytes as they were built then (nil when the update has none or it was not kept), with the bit of the payload the record
// began at (Origin: the record pads its components to the payload's bytes).
type Sent struct {
	Tick   int
	Update *world.EntityUpdate
	Record []byte
	Origin int
}

// Entity is an entity as the client keeps it.
type Entity struct {
	ID uint32
	// Created: the client was sent its create and no destroy since. An entity whose updates came without a create the model
	// saw (a view begun late) has a body but is not Created.
	Created bool
	// Placeable is the map placeable a placeable create named (0: not one); Definition the low 32 bits of the 003 GUID a
	// definition create named, the entity the client instantiates (its model, its graphs).
	Placeable  uint32
	Definition uint32
	Flags      int
	// Position is where the client has it: the create's transform, then each movement record's.
	Position [3]float64
	Movement *world.Movement
	Body     *decode.ClientBody
	// Pools are component 51's parts as the create and update records gave them (world.Pool: 20 bytes each, 16 per kind),
	// nil for a part no record set; health.go reads them.
	Pools [3 * world.PoolsPerKind][]byte
	// Applied are the chunks it was sent, each with the tick it went in.
	Applied []Applied
	// LeftOn are the states a chunk's Gone destroyed while they were on: the client destroys a gone instance before it reads
	// the chunk's states, so it never ends them, and the client-only effect states under them (STUStatescriptStateEffect,
	// stopped by its state's exit) play on. The model drops the instance; these are what the stock client keeps showing.
	LeftOn []LeftOn
	edges  map[[2]int][]Edge // (graph, state) -> its changes
}

// Applied is one chunk the client applied.
type Applied struct {
	Tick  int
	Frame *decode.Frame
}

// LeftOn is a state of an instance a chunk named gone while the state was on.
type LeftOn struct {
	Tick, Instance, Graph, State int
}

// Edge is a state's change on the client: on or off from the chunk of a tick.
type Edge struct {
	Tick int
	On   bool
}

// Run is an RM item the client ran: the action of a node of a graph, at the tick of the chunk that named it.
type Run struct {
	Tick   int
	Entity uint32
	Graph  int
	Node   *graph.Node
}

// Client is one client's model.
type Client struct {
	Decoder *decode.Decoder
	// Names are the version's tables the client's evaluator reads (expr.Names), from the composition root.
	Names *expr.Names
	// Pull, when set, gives the updates sent since its last call; every question calls it first, so the model is always up
	// to the last update sent.
	Pull func() []Sent
	// Fail reports an update the client cannot read (default: panic).
	Fail     func(format string, args ...any)
	entities map[uint32]*Entity
	ran      []Run
	pulling  bool
}

// New is a client that has been sent nothing.
func New(d *decode.Decoder) *Client {
	return &Client{Decoder: d, entities: map[uint32]*Entity{}}
}

func (c *Client) fail(format string, args ...any) {
	if c.Fail != nil {
		c.Fail(format, args...)
		return
	}
	panic(fmt.Sprintf(format, args...))
}

func (c *Client) sync() {
	if c.Pull == nil || c.pulling {
		return
	}
	c.pulling = true
	defer func() { c.pulling = false }()
	for _, s := range c.Pull() {
		if err := c.Take(s); err != nil {
			c.fail("tick %d: %v", s.Tick, err)
		}
	}
}

// Take applies one update as the client does: the create (or destroy) first, then the chunk, then the movement record.
func (c *Client) Take(s Sent) error {
	u := s.Update
	e := c.entities[u.Entity]
	switch u.Op {
	case world.OpDestroy:
		if e != nil {
			e.Created = false
			e.Body = nil
		}
		return nil
	case world.OpCreate:
		e = &Entity{ID: u.Entity, Created: true, edges: map[[2]int][]Edge{}}
		c.entities[u.Entity] = e
		if s.Record != nil {
			if err := e.readCreate(s.Record); err != nil {
				return fmt.Errorf("entity %X's create: %w", u.Entity, err)
			}
		}
		e.Body = c.Decoder.NewClientBody(c.initialGraphs(e.Definition))
	}
	if e == nil {
		e = &Entity{ID: u.Entity, edges: map[[2]int][]Edge{}}
		c.entities[u.Entity] = e
	}
	if u.Op == world.OpUpdate && s.Record != nil {
		if err := e.readUpdate(s.Record, s.Origin); err != nil {
			return fmt.Errorf("entity %X's update: %w", u.Entity, err)
		}
	}
	if u.Chunk != nil {
		if e.Body == nil {
			e.Body = c.Decoder.NewClientBody(nil)
		}
		raw, _ := u.Chunk.Bytes()
		before, graphs, applied := e.Body.On(), maps.Clone(e.Body.Instances), e.Body.Applied
		frame, err := e.Body.Apply(raw, u.Chunk.Len())
		if err != nil {
			return fmt.Errorf("the client cannot read entity %X's chunk: %w", u.Entity, err)
		}
		if frame.Refused {
			return nil
		}
		e.Applied = append(e.Applied, Applied{s.Tick, frame})
		for key := range before {
			if item := frame.Instances[key[0]]; item != nil && item.Gone {
				e.LeftOn = append(e.LeftOn, LeftOn{s.Tick, key[0], graphs[key[0]], key[1]})
			}
		}
		after := e.Body.On()
		maps.Copy(graphs, e.Body.Instances)
		for key := range before {
			if !after[key] {
				e.edge(graphs, key, Edge{s.Tick, false})
			}
		}
		for key := range after {
			if !before[key] {
				e.edge(graphs, key, Edge{s.Tick, true})
			}
		}
		// The items the client runs: a frame group's only while its frame is above the last chunk applied before this one,
		// the loose ones always.
		for _, item := range frame.Runs {
			if item.Frame != 0 && item.Frame <= applied {
				continue
			}
			index := graphs[item.Instance]
			var node *graph.Node
			if g := c.Decoder.Graphs.Graph(index); g != nil {
				node = g.ByRID(item.Node)
			}
			c.ran = append(c.ran, Run{s.Tick, u.Entity, index, node})
		}
	}
	if u.Movement != nil {
		e.Movement = u.Movement
		e.Position = u.Movement.Position
	}
	return nil
}

// edge notes a change of an instance's state under the instance's graph (graphs: the instances before and after the chunk).
func (e *Entity) edge(graphs map[int]int, key [2]int, change Edge) {
	k := [2]int{graphs[key[0]], key[1]}
	e.edges[k] = append(e.edges[k], change)
}

// initialGraphs are the graphs the client builds itself for a body definition's create (decode.InitialGraphs).
func (c *Client) initialGraphs(definition uint32) []int {
	if definition == 0 {
		return nil
	}
	for _, guid := range c.Decoder.Graphs.BodyGUIDs() {
		if uint32(guid) == definition {
			body := c.Decoder.Graphs.Bodies()[guid]
			out := make([]int, len(body.Graphs))
			for i, g := range body.Graphs {
				out[i] = g.Graph
			}
			return out
		}
	}
	return nil
}

// readCreate reads a create record as the client does (world.Create, world.CreatePlaceable, read by servertest.ReadCreate):
// the placeable or the definition, the flags, the transform, and component 51's parts. The client's create reader (CODE
// ) reads the create's components with the update's own reader, so a
// part a create sets is the client's as an update's is: a body made with its pools draws them before any update.
func (e *Entity) readCreate(record []byte) error {
	c, err := servertest.ReadCreate(record)
	if err != nil {
		return err
	}
	if c.Placeable {
		e.Placeable = c.Index
	} else {
		e.Definition, e.Flags = uint32(c.Definition), c.Flags
		e.Position = [3]float64{float64(c.Position[0]), float64(c.Position[1]), float64(c.Position[2])}
	}
	for k, v := range c.Components[healthComponent] {
		if part, ok := v.([]byte); ok && k < len(e.Pools) {
			e.Pools[k] = part
		}
	}
	return nil
}

// Entity is the entity the client has under the id (created or not), nil when it was sent nothing of it.
func (c *Client) Entity(id uint32) *Entity {
	c.sync()
	return c.entities[id]
}

// Exists reports whether the client has the entity: its create and no destroy since.
func (c *Client) Exists(id uint32) bool {
	e := c.Entity(id)
	return e != nil && e.Created
}

// Instance is the client's instance of a graph on an entity, 0 for none.
func (c *Client) Instance(entity uint32, graphIndex int) int {
	e := c.Entity(entity)
	if e == nil || e.Body == nil {
		return 0
	}
	found := 0
	for id, g := range e.Body.Instances {
		if g == graphIndex && (found == 0 || id < found) {
			found = id
		}
	}
	return found
}

// State reports whether the client has a state of an entity's graph on (the state's m_states index).
func (c *Client) State(entity uint32, graphIndex, state int) bool {
	inst := c.Instance(entity, graphIndex)
	return inst != 0 && c.entities[entity].Body.States[[2]int{inst, state}]
}

// Edges are a state's changes on the client, in the order of the chunks that made them.
func (c *Client) Edges(entity uint32, graphIndex, state int) []Edge {
	e := c.Entity(entity)
	if e == nil {
		return nil
	}
	return slices.Clone(e.edges[[2]int{graphIndex, state}])
}

// Var is a variable's value as the last frame gave it: graph 0 for the entity's own variable, else the variable of the
// entity's instance of the graph. nil when the client has none.
func (c *Client) Var(entity uint32, graphIndex, id int) expr.Value {
	e := c.Entity(entity)
	if e == nil || e.Body == nil {
		return nil
	}
	inst := 0
	if graphIndex != 0 {
		if inst = c.Instance(entity, graphIndex); inst == 0 {
			return nil
		}
	}
	return e.Body.Vars[[2]int{inst, id}]
}

// Ran are the ticks the client ran an RM item of a node of an entity's graph.
func (c *Client) Ran(entity uint32, graphIndex, node int) []int {
	c.sync()
	var ticks []int
	for _, r := range c.ran {
		if r.Entity == entity && r.Graph == graphIndex && r.Node != nil && r.Node.Pos == node {
			ticks = append(ticks, r.Tick)
		}
	}
	return ticks
}

// Runs are every RM item the client ran.
func (c *Client) Runs() []Run {
	c.sync()
	return slices.Clone(c.ran)
}

// Locals are values a test gives an evaluation where the client computes them itself and the model does not: by scope
// (expr.InstanceScope, expr.EntityScope) and variable id.
type Locals map[expr.VarRef]expr.Value

// Eval evaluates an expression (a node's field, a Stack's m_value, a presenter member's value) as the client does on an
// entity's instance of a graph, from the values its frames gave it. The graph's instance may be one the client makes itself
// and the server never sends (a client-only subgraph): then its own variables are the locals and its client-only Stacks'.
func (c *Client) Eval(entity uint32, graphIndex int, cfg any, locals Locals) expr.Value {
	c.sync()
	return expr.Evaluate(cfg, c.context(entity, graphIndex, locals))
}

// EvalNode evaluates a field of a node of the graph (Eval).
func (c *Client) EvalNode(entity uint32, graphIndex, node int, field string, locals Locals) expr.Value {
	g := c.Decoder.Graphs.Graph(graphIndex)
	if g == nil || g.Node(node) == nil {
		c.fail("graph %04X has no node %d", graphIndex, node)
		return nil
	}
	return c.Eval(entity, graphIndex, g.Node(node).Field(field), locals)
}

func (c *Client) context(entity uint32, graphIndex int, locals Locals) *clientContext {
	return &clientContext{BaseContext: expr.BaseContext{W: &expr.Warner{}, N: c.Names}, c: c, entity: entity, graph: graphIndex,
		inst: c.Instance(entity, graphIndex), locals: locals, busy: map[[3]int]bool{}}
}

// clientContext reads what a client reads: the locals first, then the frames' values, then the client-only Stacks that
// write the variable.
type clientContext struct {
	expr.BaseContext
	c      *Client
	entity uint32
	graph  int
	inst   int
	locals Locals
	busy   map[[3]int]bool // the client-only reads under way, against a Stack that reads its own variable
}

func (x *clientContext) KnowsEntities() bool { return true }

func (x *clientContext) Var(scope, id int) expr.Value {
	if v, ok := x.locals[expr.VarRef{Scope: scope, ID: id}]; ok {
		return v
	}
	if scope == expr.EntityScope {
		return x.member(x.entity, id)
	}
	if e := x.c.entities[x.entity]; e != nil && e.Body != nil && x.inst != 0 {
		if v, ok := e.Body.Vars[[2]int{x.inst, id}]; ok {
			return v
		}
	}
	return x.clientOnly(x.entity, []int{x.graph}, expr.InstanceScope, id)
}

func (x *clientContext) Member(entity uint32, id int) expr.Value { return x.member(entity, id) }

func (x *clientContext) member(entity uint32, id int) expr.Value {
	e := x.c.entities[entity]
	if e != nil && e.Body != nil {
		if v, ok := e.Body.Vars[[2]int{0, id}]; ok {
			return v
		}
	}
	graphs := []int{}
	if entity == x.entity {
		graphs = append(graphs, x.graph)
	}
	if e != nil && e.Body != nil {
		for _, g := range e.Body.Instances {
			if !slices.Contains(graphs, g) {
				graphs = append(graphs, g)
			}
		}
	}
	slices.Sort(graphs)
	return x.clientOnly(entity, graphs, expr.EntityScope, id)
}

func (x *clientContext) EntityValid(entity uint32) bool {
	e := x.c.entities[entity]
	return e != nil && e.Created
}

func (x *clientContext) Position(entity uint32) expr.Vec3 {
	if e := x.c.entities[entity]; e != nil {
		return expr.Vec3{X: e.Position[0], Y: e.Position[1], Z: e.Position[2]}
	}
	return expr.Vec3{}
}

// clientOnly is the value a Stack the client runs itself gives the variable: its m_value on its graph's instance. The client
// runs a client-only Stack of a networked instance, and every Stack of an instance the server does not send (a graph a
// client-only node makes, as 0xF4A n21 makes the clock panel 0x1FEB, whose own nodes carry no client-only flag).
func (x *clientContext) clientOnly(entity uint32, graphs []int, scope, id int) expr.Value {
	for _, index := range graphs {
		g := x.c.Decoder.Graphs.Graph(index)
		if g == nil {
			continue
		}
		own := x.c.instanceOf(entity, index) == 0
		for _, n := range g.Nodes {
			if !(n.ClientOnly || own) || !isStack(n.Class) {
				continue
			}
			target, ok := expr.Lvalue(n.Field("m_out_Var"))
			if !ok || target.Scope != scope || target.ID != id || n.Field("m_value") == nil {
				continue
			}
			key := [3]int{int(entity), index, id}
			if x.busy[key] {
				return nil
			}
			x.busy[key] = true
			inner := &clientContext{BaseContext: x.BaseContext, c: x.c, entity: entity, graph: index, inst: x.c.instanceOf(entity, index),
				locals: x.locals, busy: x.busy}
			if entity != x.entity || index != x.graph {
				inner.locals = entityLocals(x.locals) // another instance's own variables are not this one's
			}
			v := expr.Evaluate(n.Field("m_value"), inner)
			delete(x.busy, key)
			return v
		}
	}
	return nil
}

func (c *Client) instanceOf(entity uint32, graphIndex int) int {
	e := c.entities[entity]
	if e == nil || e.Body == nil {
		return 0
	}
	found := 0
	for id, g := range e.Body.Instances {
		if g == graphIndex && (found == 0 || id < found) {
			found = id
		}
	}
	return found
}

func entityLocals(l Locals) Locals {
	out := Locals{}
	for k, v := range l {
		if k.Scope == expr.EntityScope {
			out[k] = v
		}
	}
	return out
}

func isStack(class string) bool {
	return class == "STUStatescriptStateStack" || class == stuname.STUStatescriptStateStackAnimParam
}

// PresenterClass is the class of a UI presenter's member (a data binding of a widget to an expression, m_id and m_value).
const PresenterClass = stuname.STUTuxViewModelInstanceProperty

// Member is the presenter member of the id in a node's fields, nil when there is none.
func Member(fields any, id uint64) data.Object {
	switch f := fields.(type) {
	case data.Object:
		if data.Str(f["$"]) == PresenterClass && data.GUID(f["m_id"]) == id {
			return f
		}
		for _, v := range f {
			if found := Member(v, id); found != nil {
				return found
			}
		}
	case []any:
		for _, v := range f {
			if found := Member(v, id); found != nil {
				return found
			}
		}
	}
	return nil
}

// HUD is the branch a presenter member of a UI node shows on the client: the index into its m_configVars of the config var
// its m_value picks (its format, its text), -1 when it picks none of them. The member's value is evaluated as Eval does,
// with each config var replaced by its index.
func (c *Client) HUD(entity uint32, graphIndex, node int, member uint64, locals Locals) (int, error) {
	g := c.Decoder.Graphs.Graph(graphIndex)
	if g == nil || g.Node(node) == nil {
		return -1, fmt.Errorf("graph %04X has no node %d", graphIndex, node)
	}
	m := Member(g.Node(node).Fields, member)
	if m == nil {
		return -1, fmt.Errorf("graph %04X n%d has no member %X", graphIndex, node, member)
	}
	value := data.Obj(m["m_value"])
	branches := data.Lst(value["m_configVars"])
	indexed := data.Object{}
	for k, v := range value {
		indexed[k] = v
	}
	named := make([]any, len(branches))
	for i := range branches {
		named[i] = data.Object{"$": "STUConfigVarInt", "m_value": i}
	}
	indexed["m_configVars"] = named
	got := c.Eval(entity, graphIndex, indexed, locals)
	if got == nil {
		return -1, nil
	}
	i := expr.Int(got)
	if i < 0 || i >= len(branches) {
		return -1, nil
	}
	return i, nil
}

// IDs are the entities the client has been sent anything of.
func (c *Client) IDs() []uint32 {
	c.sync()
	return slices.Sorted(maps.Keys(c.entities))
}
