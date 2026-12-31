// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"container/list"
	"encoding/json"
	"errors"
	"fmt"
	"openwatch/internal/game/breakables"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"weak"

	"openwatch/internal/casc"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/logx"
	"openwatch/internal/tasks"
)

// keepWorlds is the number of maps kept loaded after their matches; a running match keeps its own, and the library finds that one
// for the next match on the map (held, heldNavs).
const keepWorlds = 4

// missCheckEvery is how often a remembered missing world's cache file is looked for again.
const missCheckEvery = time.Second

// Library loads the maps' collision: from the cache files, built from the player's game install when one is
// missing, outdated or refused by the reader. It keeps the last few worlds loaded. A map whose build or load fails,
// in any way, is reported and left without collision.
type Library struct {
	breakables   *breakables.Table // the props the match stands up itself: they are not in the cache
	keys         map[uint64]props.FileKey
	props        *props.Data
	graphs       *graph.Store // where the model of a map object's definition comes from (graph.Store.ModelOf); nil: none
	cacheDir     string
	gamePathFile string
	log          logx.Logger
	loadWorld    func(path string, identifiers map[uint64]bool) (*World, error) // LoadWorld; a test puts a failure there

	mu         sync.Mutex                 // guards worlds, order, pending, navs and navPending
	worlds     map[worldKey]*list.Element // recently used last; a nil world is a map with none to be had
	order      *list.List
	pending    map[worldKey]bool
	navs       map[uint64]*nav.Grid // the maps' navigation, read once (Navigation); a nil grid is a map that has none
	navPending map[uint64]bool
	held       map[worldKey]weak.Pointer[World] // every world loaded, for as long as a match still holds it
	heldNavs   map[uint64]weak.Pointer[nav.Grid]

	now func() time.Time // the clock of missCheckEvery; a test's, else nil

	loading sync.WaitGroup // the loads WorldWhenReady started

	modeKeys sync.Map // the identifiers part of a world's key, by game mode (keyForMode)

	*modelReads

	navDir string // where the packed navigation lives: cacheDir, or the library Beside shares it with

	objectPosed map[uint64]PosedShapes // what a test gives in their place (GivePosed)
	rigs        map[uint64]props.Rig   // the models' physics of a data pack, by definition (UseRigs): read before the game
}

// modelReads is what a library has read from the game install: it depends on the install and the graphs and on nothing of a
// map's cache file, so libraries made Beside one another read it once.
type modelReads struct {
	building sync.Mutex // one cache build at a time

	objectMu     sync.RWMutex // shared by the reads, which every match makes at once; guards install and the maps here, and Library's objectPosed and rigs
	install      *casc.Install
	objectShapes map[uint64][]props.Shape
	objectFrames map[uint64]map[uint32]props.Frame // the node frames of the same models (ObjectFrames)
	objectLocal  map[uint64][]props.Shape          // the same shapes each in its node's frame (ObjectShapesLocal)
	objectBroken map[uint64]brokenShapes           // what of the same models stands once their breakable zone breaks (ObjectRemains)
	objectModels map[uint64][]byte                 // the model files of the definitions whose hulls a clip moves (ObjectShapesPosed)
	objectRigs   map[uint64]props.Rig              // the rigs of the definitions whose hulls a clip moves (ObjectShapesPosed)
	entityShapes map[uint64][]props.Shape          // the shapes of the entities the graphs make (EntityShapes)
	entityGeoms  map[uint64][]contacts.Geometry    // cached contact geometries of entityShapes (EntityGeometries)
	entityStatic map[uint64][]props.Shape          // their static parts' shapes (EntityStaticShapes)
	entityRigs   map[uint64]props.Rig              // their models' rigs (entityRig)
}

// Beside is a second library over another folder of .col files, for the same data, install and graphs: its worlds are its
// own; what is read from the install (the models, the packed navigation) is read once for both. A test's stage writes a
// world of its own per test; without this each also read the game (tf3: 40% of the CPU of a match test on a stage).
func (l *Library) Beside(cacheDir string) *Library {
	return &Library{breakables: l.breakables, keys: l.keys, props: l.props, graphs: l.graphs, cacheDir: cacheDir, navDir: l.navDir,
		gamePathFile: l.gamePathFile, log: l.log, loadWorld: l.loadWorld, modelReads: l.modelReads,
		objectPosed: map[uint64]PosedShapes{},
		worlds:      map[worldKey]*list.Element{}, order: list.New(), pending: map[worldKey]bool{}}
}

// UseRigs gives the library the physics of the map objects' models as a data pack holds them (internal/game/datapack), by
// definition: ObjectShapes takes a definition's from there before it reads the model from the game, so a server whose PC
// has no game install still stands the objects up. The rigs are what reading the model file gives (props.Rig).
func (l *Library) UseRigs(rigs map[uint64]props.Rig) {
	l.objectMu.Lock()
	defer l.objectMu.Unlock()
	l.rigs = rigs
}

type worldKey struct {
	mapGUID     uint64
	identifiers string
}

type worldEntry struct {
	key     worldKey
	world   *World
	missed  fileStamp // a nil world: the cache file as it was before the load that found none
	checked time.Time // when WorldWhenReady last looked for a new cache file (staleMissNow)
}

// fileStamp is what tells a cache file from the one read earlier: a missing file is the zero stamp.
type fileStamp struct {
	size     int64
	modified time.Time
	exists   bool
}

func stampOf(path string) fileStamp {
	info, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{info.Size(), info.ModTime(), true}
}

// NewLibrary reads the key tables from the data folder. cacheDir is where the .col files live; gamePathFile
// remembers the game's. graphs says which model a map object's definition has; without it (nil) only the props of
// collision_props have models.
func NewLibrary(dataDir, cacheDir, gamePathFile string, graphs *graph.Store, log logx.Logger) (*Library, error) {
	p, err := props.LoadData(filepath.Join(dataDir, "collision_props_174.json"))
	if err != nil {
		return nil, err
	}
	if graphs != nil {
		p.Looks = graphs // the props' visibility sets (props.LookSets), so a hidden part stops nothing
	}
	keys, err := loadKeys(filepath.Join(dataDir, "collision_keys_174.json"))
	if err != nil {
		return nil, err
	}
	return &Library{breakables: breakables.FromStore(graphs), keys: keys, props: p, graphs: graphs, cacheDir: cacheDir, navDir: cacheDir, gamePathFile: gamePathFile, log: log, loadWorld: LoadWorld,
		modelReads:  &modelReads{objectShapes: map[uint64][]props.Shape{}, objectFrames: map[uint64]map[uint32]props.Frame{}, objectLocal: map[uint64][]props.Shape{}, objectBroken: map[uint64]brokenShapes{}, objectModels: map[uint64][]byte{}, objectRigs: map[uint64]props.Rig{}, entityShapes: map[uint64][]props.Shape{}, entityGeoms: map[uint64][]contacts.Geometry{}, entityStatic: map[uint64][]props.Shape{}, entityRigs: map[uint64]props.Rig{}},
		objectPosed: map[uint64]PosedShapes{},
		worlds:      map[worldKey]*list.Element{}, order: list.New(), pending: map[worldKey]bool{}}, nil
}

// loadKeys is map GUID -> the keys of its collision chunk in build 104319's storage.
func loadKeys(path string) (map[uint64]props.FileKey, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[uint64]props.FileKey{}, nil
	}
	if err != nil {
		return nil, err
	}
	var table map[string]json.RawMessage
	if err := json.Unmarshal(raw, &table); err != nil {
		return nil, fmt.Errorf("collision: %s: %w", path, err)
	}
	out := map[uint64]props.FileKey{}
	for key, value := range table {
		if !strings.HasPrefix(key, "0x") {
			continue
		}
		guid, err := strconv.ParseUint(key[2:], 16, 64)
		if err != nil {
			continue
		}
		var k props.FileKey
		if err := json.Unmarshal(value, &k); err != nil {
			return nil, fmt.Errorf("collision: %s: %s: %w", path, key, err)
		}
		out[guid] = k
	}
	return out, nil
}

// CachePath is the cache file of a map.
func (l *Library) CachePath(mapGUID uint64) string {
	return filepath.Join(l.cacheDir, fmt.Sprintf("%04X.col", mapGUID&0xFFFFFFFF))
}

// Maps are the maps the data knows a collision chunk for, in order.
func (l *Library) Maps() []uint64 {
	out := make([]uint64, 0, len(l.keys))
	for guid := range l.keys {
		out = append(out, guid)
	}
	slices.Sort(out)
	return out
}

// HasKeys reports whether the data knows a collision chunk for the map.
func (l *Library) HasKeys(mapGUID uint64) bool {
	_, ok := l.keys[mapGUID]
	return ok
}

// GameRoot is the game install's root the player picked (installedGame): aimsheet.Reader reads the blend sets and clips from it.
func (l *Library) GameRoot() (string, bool) {
	if l == nil {
		return "", false
	}
	return l.installedGame()
}

// installedGame is the game install the player picked on the first start (game_path.txt), if it has its data.
func (l *Library) installedGame() (string, bool) {
	raw, err := os.ReadFile(l.gamePathFile)
	if err != nil {
		return "", false
	}
	root, err := casc.GameRoot(strings.TrimSpace(strings.TrimPrefix(string(raw), "\uFEFF")))
	return root, err == nil
}

// Build reads a map's collision chunk and its props from the game and writes its cache file; it returns the path.
func (l *Library) Build(mapGUID uint64, storage *casc.Storage, name string) (string, error) {
	return l.BuildPart(mapGUID, storage, name, Kept)
}

// BuildPart is Build with the chunk's triangles and polytopes that stop the category (Mover: the mover's part
// alone).
func (l *Library) BuildPart(mapGUID uint64, storage *casc.Storage, name string, category int) (string, error) {
	keys, ok := l.keys[mapGUID]
	if !ok {
		return "", failf("no collision chunk known for map %#x", mapGUID)
	}
	read := func(k props.FileKey) ([]byte, error) { return readKey(storage, k) }
	data, err := read(keys)
	if err != nil {
		return "", err
	}
	meshes, hulls, outOfWorld, err := ParseChunk(data, category)
	if err != nil {
		return "", err
	}
	models, placed, err := l.props.MapShapes(mapGUID, read, l.breakables.Skip(mapGUID))
	if err != nil {
		return "", failf("the props of map %#x: %v", mapGUID, err)
	}
	seen := map[uint64]bool{}
	var identifiers []uint64
	for _, p := range placed {
		if p.Identifier != 0 && !seen[p.Identifier] {
			seen[p.Identifier] = true
			identifiers = append(identifiers, p.Identifier)
		}
	}
	slices.Sort(identifiers)
	placements := make([]Placement, len(placed))
	for i, p := range placed {
		group := 0
		if p.Identifier != 0 {
			group = slices.Index(identifiers, p.Identifier) + 1
		}
		placements[i] = Placement{p.Model, group, p.Translation, p.Scale, p.Rotation}
	}
	source := map[string]any{
		"map": fmt.Sprintf("0x%016X", mapGUID), "chunk": fmt.Sprintf("0x%016X", ChunkGUID(mapGUID)),
		"ckey": keys.CKey, "props": len(placements),
	}
	blob, err := Pack(name, meshes, hulls, source, models, placements, identifiers, outOfWorld)
	if err != nil {
		return "", err
	}
	path := l.CachePath(mapGUID)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, blob, 0o644); err != nil {
		return "", err
	}
	return path, os.Rename(temporary, path)
}

// readEKey reads a file of the install by its encoding key alone, which the key tables hold as hexadecimal text.
func readEKey(install *casc.Install, k props.FileKey) ([]byte, error) {
	ekey, err := hexBytes(k.EKey)
	if err != nil {
		return nil, err
	}
	return install.ReadEncoded(ekey)
}

// ReadKey reads a file of the install's storage by a key table's entry (a map's collision chunk, a prop's model).
func ReadKey(storage *casc.Storage, k props.FileKey) ([]byte, error) { return readKey(storage, k) }

func readKey(storage *casc.Storage, k props.FileKey) ([]byte, error) {
	ekey, err := hexBytes(k.EKey)
	if err != nil {
		return nil, err
	}
	ckey, err := hexBytes(k.CKey)
	if err != nil {
		return nil, err
	}
	return storage.Read(ekey, ckey)
}

func hexBytes(s string) ([]byte, error) {
	if len(s)%2 != 0 {
		return nil, failf("bad key %q", s)
	}
	out := make([]byte, len(s)/2)
	for i := range out {
		b, err := strconv.ParseUint(s[2*i:2*i+2], 16, 8)
		if err != nil {
			return nil, failf("bad key %q", s)
		}
		out[i] = byte(b)
	}
	return out, nil
}

// identifierSet is the placeable identifiers a game mode keeps.
func (l *Library) identifierSet(mode *uint64) map[uint64]bool {
	set := map[uint64]bool{}
	if mode != nil {
		for _, id := range l.props.ModeIdentifiers(*mode, true) {
			set[id] = true
		}
	}
	return set
}

func keyOf(mapGUID uint64, identifiers map[uint64]bool) worldKey {
	ids := make([]uint64, 0, len(identifiers))
	for id := range identifiers {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var b strings.Builder
	for _, id := range ids {
		fmt.Fprintf(&b, "%x,", id)
	}
	return worldKey{mapGUID, b.String()}
}

func label(mapGUID uint64, name string) string {
	if name == "" {
		return fmt.Sprintf("%#x", mapGUID)
	}
	return name
}

// load is the map's world from its cache file. When the file is missing, of another version or refused by the reader,
// and buildMissing is set for a map whose keys are known, the cache is built from the game install and read again.
// nil, with the reason logged, when there is none to be had.
func (l *Library) load(mapGUID uint64, name string, buildMissing bool, identifiers map[uint64]bool) *World {
	path := l.CachePath(mapGUID)
	world, err := l.loadWorld(path, identifiers)
	if err != nil && buildMissing && l.HasKeys(mapGUID) {
		if buildErr := l.buildUnusable(mapGUID, name, path); buildErr != nil {
			l.log.Warnf("[game] no collision for %s: %v", label(mapGUID, name), buildErr)
			return nil
		}
		world, err = l.loadWorld(path, identifiers)
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
		l.log.Warnf("[game] no collision for %s: bodies walk on a flat floor", label(mapGUID, name))
		return nil
	case err != nil:
		l.log.Warnf("[game] no collision for %s: %v", label(mapGUID, name), err)
		return nil
	}
	return world
}

// loadContained is load with a panic in it taken as a failure of that map's load: reported, with its stack, and the map
// left without collision, while the server goes on.
func (l *Library) loadContained(mapGUID uint64, name string, buildMissing bool, identifiers map[uint64]bool) (world *World) {
	defer func() {
		if failure := recover(); failure != nil {
			l.log.Warnf("[game] no collision for %s: its load failed: %v\n%s", label(mapGUID, name), failure, tasks.Stack())
			world = nil
		}
	}()
	world = l.load(mapGUID, name, buildMissing, identifiers)
	if world != nil && world.worldData != nil {
		world.CastEngine() // here, off the match's tick: built on the first sweep it stopped the match for 0.4 s
	}
	return world
}

// prepareWalks makes the world's sweep orders (contacts.StaticWorld.PrepareWalks) off the match's tick: a Doomfist's first Seismic
// Slam on Eichenwalde made them in its finder's sweeps, 23 ms of one command. It runs after keep, so a match that waits for its map
// (WorldWhenReady) gets it no later than before: made in the load, they held the map back from the tests' fast matches, which then
// ran without collision for longer. Each mesh's lock lets a match's sweep and this share the orders meanwhile.
func (l *Library) prepareWalks(world *World) {
	if world != nil && world.worldData != nil {
		tasks.Contain(l.log, "preparing a map's sweep orders", world.Engine().PrepareWalks)
	}
}

// buildUnusable builds the cache of a map whose file is missing, of another version or refused by the reader, one
// build at a time. It builds nothing when the file is usable by now (another load built it) or no install is known.
func (l *Library) buildUnusable(mapGUID uint64, name, path string) error {
	l.building.Lock()
	defer l.building.Unlock()
	if _, err := readCache(path); err == nil {
		return nil
	}
	root, ok := l.installedGame()
	if !ok {
		return nil
	}
	started := time.Now()
	storage, err := casc.Open(root)
	if err != nil {
		return err
	}
	if _, err := l.Build(mapGUID, storage, name); err != nil {
		return err
	}
	l.log.Infof("[game] built the collision of %s in %.1f s", label(mapGUID, name), time.Since(started).Seconds())
	return nil
}

// staleMiss reports a remembered missing world whose cache file exists now and is not the file the load failed on (built after
// the miss, e.g. by `openwatch data build` while the server runs) and forgets it, so the next lookup loads the file. A file that
// is refused stays refused until it changes: it is not read (and rebuilt) again at every lookup. Called with l.mu held.
func (l *Library) staleMiss(e *list.Element, mapGUID uint64) bool {
	entry := e.Value.(*worldEntry)
	if entry.world != nil {
		return false
	}
	now := stampOf(l.CachePath(mapGUID))
	if !now.exists || now == entry.missed {
		return false
	}
	l.order.Remove(e)
	delete(l.worlds, entry.key)
	return true
}

// staleMissNow is staleMiss at most once per missCheckEvery for a remembered miss. Called with l.mu held.
func (l *Library) staleMissNow(e *list.Element, mapGUID uint64) bool {
	entry := e.Value.(*worldEntry)
	if entry.world != nil {
		return false
	}
	now := time.Now()
	if l.now != nil {
		now = l.now()
	}
	if !entry.checked.IsZero() && now.Sub(entry.checked) < missCheckEvery {
		return false
	}
	entry.checked = now
	return l.staleMiss(e, mapGUID)
}

// keyForMode is keyOf the game mode's identifier set, worked out once per mode (the props' lists do not change after their load).
// It holds no lock while it reads the props.
func (l *Library) keyForMode(mapGUID uint64, mode *uint64) worldKey {
	if mode == nil {
		return worldKey{mapGUID: mapGUID}
	}
	if ids, ok := l.modeKeys.Load(*mode); ok {
		return worldKey{mapGUID, ids.(string)}
	}
	key := keyOf(mapGUID, l.identifierSet(mode))
	l.modeKeys.Store(*mode, key.identifiers)
	return key
}

func (l *Library) keep(key worldKey, world *World, missed fileStamp) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.keepHeld(key, world, missed)
	if world != nil {
		if l.held == nil {
			l.held = map[worldKey]weak.Pointer[World]{}
		}
		l.held[key] = weak.Make(world)
	}
	delete(l.pending, key)
}

// keepHeld puts the world at the recent end of the worlds kept loaded. Called with l.mu held.
func (l *Library) keepHeld(key worldKey, world *World, missed fileStamp) {
	if e, ok := l.worlds[key]; ok {
		l.order.Remove(e)
	}
	l.worlds[key] = l.order.PushBack(&worldEntry{key: key, world: world, missed: missed})
	for l.order.Len() > keepWorlds {
		front := l.order.Front()
		l.order.Remove(front)
		delete(l.worlds, front.Value.(*worldEntry).key)
	}
}

// stillHeld is the world of the key that a running match still holds, kept loaded again; nil when no match does. Called with l.mu held.
func (l *Library) stillHeld(key worldKey) *World {
	world := l.held[key].Value()
	if world != nil {
		l.keepHeld(key, world, fileStamp{})
	}
	return world
}

// Cache is what the map's cache file holds: every shape of every game mode. A file that is missing or refused is built first when the
// library knows the map's chunk. The error says why there is none; a map without collision gives os.ErrNotExist.
func (l *Library) Cache(mapGUID uint64, name string) (*Cache, error) {
	path := l.CachePath(mapGUID)
	c, err := readCache(path)
	if err == nil || !l.HasKeys(mapGUID) {
		return c, err
	}
	if err := l.buildUnusable(mapGUID, name, path); err != nil {
		return nil, err
	}
	return readCache(path)
}

// WorldFor is the map's collision for a game mode (its props that need an identifier only when the mode lists it;
// mode nil: none), loaded once (and built from the game install when its cache is missing, outdated or refused); nil
// when there is none to be had or its load failed (the mover then walks on a flat floor).
func (l *Library) WorldFor(mapGUID uint64, name string, buildMissing bool, mode *uint64) *World {
	identifiers := l.identifierSet(mode)
	key := keyOf(mapGUID, identifiers)
	l.mu.Lock()
	if e, ok := l.worlds[key]; ok && !l.staleMissNow(e, mapGUID) {
		l.order.MoveToBack(e)
		world := e.Value.(*worldEntry).world
		l.mu.Unlock()
		return world
	}
	if world := l.stillHeld(key); world != nil {
		l.mu.Unlock()
		return world
	}
	l.mu.Unlock()
	before := stampOf(l.CachePath(mapGUID)) // before the load: a file built during it is looked at once more
	world := l.loadContained(mapGUID, name, buildMissing, identifiers)
	l.keep(key, world, before)
	l.prepareWalks(world)
	return world
}

// WorldWhenReady is the map's collision for a game mode if it is loaded; else it starts loading it in the
// background and returns nil for now, so a match never waits for it. A load that fails leaves the map without
// collision.
func (l *Library) WorldWhenReady(mapGUID uint64, name string, mode *uint64) *World {
	key := l.keyForMode(mapGUID, mode)
	l.mu.Lock()
	if e, ok := l.worlds[key]; ok && !l.staleMissNow(e, mapGUID) {
		l.order.MoveToBack(e)
		world := e.Value.(*worldEntry).world
		l.mu.Unlock()
		return world
	}
	if l.pending[key] {
		l.mu.Unlock()
		return nil
	}
	if world := l.stillHeld(key); world != nil {
		l.mu.Unlock()
		return world
	}
	l.pending[key] = true
	l.loading.Add(1)
	l.mu.Unlock()
	identifiers := l.identifierSet(mode)
	go func() {
		defer l.loading.Done()
		before := stampOf(l.CachePath(mapGUID)) // before the load: a file built during it is looked at once more
		world := l.loadContained(mapGUID, name, true, identifiers)
		l.keep(key, world, before)
		l.prepareWalks(world)
	}()
	return nil
}

// Wait returns once the loads WorldWhenReady started have ended. Call it when nothing asks for worlds any more.
func (l *Library) Wait() { l.loading.Wait() }

// Loading says whether a load that WorldWhenReady started for the map and game mode still runs. It is false when the map has its
// collision, and false when its load failed (the map then has none).
func (l *Library) Loading(mapGUID uint64, mode *uint64) bool {
	key := l.keyForMode(mapGUID, mode)
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.pending[key]
}

// ObjectShapes are the physics shapes of the model of a map object's entity definition that stop a character or a shot, in model space
// (the object's frame places them). They are read from the player's game the first time; nil when the definition has no
// model with such shapes, or the game cannot be read.
func (l *Library) ObjectShapes(definition uint64) []props.Shape {
	l.objectMu.Lock()
	defer l.objectMu.Unlock()
	if shapes, done := l.objectShapes[definition]; done {
		return shapes
	}
	var model graph.Model
	found := false
	if l.graphs != nil {
		model, found = l.graphs.ModelOf(definition)
		found = found && model.HasKey
	}
	key, ok := props.FileKey{}, false
	if !found { // it may be a prop of collision_props
		key, ok = l.props.ModelKey(definition)
	}
	if !found && !ok {
		l.objectShapes[definition] = nil
		return nil
	}
	var pose map[uint32]props.BonePose // the bones of an animated piece are where its idle animation holds them
	if l.graphs != nil {
		pose = l.graphs.IdlePose(definition)
	}
	if rig, packed := l.rigs[definition]; packed {
		shapes := rig.Posed(pose)
		l.objectFrames[definition] = rig.NodeFrames(pose)
		l.objectLocal[definition] = rig.Local()
		l.objectBroken[definition] = brokenOf(rig, pose)
		if l.posesAgain(definition) {
			l.objectRigs[definition] = rig // a clip moves its hulls: ObjectShapesPosed poses the rig again
		}
		l.objectShapes[definition] = shapes
		return shapes
	}
	if l.rigs != nil || !l.openInstall() {
		// a pack's rigs hold every model this library reads (datapack.makeRigs): one missing failed there, and the
		// install is not opened for it (it would stay open, ~230 MB: pf2)
		l.objectShapes[definition] = nil
		return nil
	}
	var data []byte
	var err error
	if found {
		data, err = l.install.Read(model.Key)
	} else {
		data, err = readEKey(l.install, key)
	}
	var shapes []props.Shape
	if err == nil {
		shapes, err = props.ModelShapesPosed(data, Kept, pose) // the shots' hulls too: a door has its own for them
		if err == nil {
			l.objectFrames[definition], _ = props.ModelNodeFrames(data, pose)
			if rig, err := props.ModelRig(data, Kept); err == nil {
				l.objectLocal[definition] = rig.Local()
				l.objectBroken[definition] = brokenOf(rig, pose)
			}
			if l.posesAgain(definition) {
				l.objectModels[definition] = data
			}
		}
	}
	if err != nil {
		l.log.Warnf("the model of definition %#x: %v", definition, err)
	}
	l.objectShapes[definition] = shapes
	return shapes
}

// brokenShapes are the shapes a breakable model keeps once its zone breaks, in model space and each in its node's frame.
type brokenShapes struct{ shapes, local []props.Shape }

func brokenOf(rig props.Rig, pose map[uint32]props.BonePose) brokenShapes {
	return brokenShapes{rig.PosedRemains(pose), rig.LocalRemains()}
}

// ObjectRemains are the shapes of the model of a breakable prop's definition that the mover still meets once its zone breaks
// (props.Rig.PosedRemains), and the same shapes each in its node's frame; none for a prop that leaves nothing standing.
func (l *Library) ObjectRemains(definition uint64) (shapes, local []props.Shape) {
	l.ObjectShapes(definition)
	l.objectMu.Lock()
	defer l.objectMu.Unlock()
	b := l.objectBroken[definition]
	return b.shapes, b.local
}

// posesAgain reports whether a clip moves the definition's hulls after ObjectShapes: a door's clips, or the idle animation the client
// loops on them (graph.Store.IdleClipOf).
func (l *Library) posesAgain(definition uint64) bool {
	if l.graphs == nil {
		return false
	}
	_, idle := l.graphs.IdleClipOf(definition)
	return idle || l.graphs.HasClips(definition)
}

// ObjectShapesLocal are ObjectShapes each in the frame of the node it hangs on (props.Rig.Local), in the same order; a shape on
// no node is in model space. Nil before ObjectShapes read the definition, or when its shapes came from no rig.
func (l *Library) ObjectShapesLocal(definition uint64) []props.Shape {
	l.objectMu.Lock()
	defer l.objectMu.Unlock()
	return l.objectLocal[definition]
}

// EntityShapes are the physics shapes of the model of an entity definition a graph makes that stop a character or a shot, in
// model space, its moving parts' among them (props.Rig.PosedAll: a barrier's or a turret's body is not a static part), at the
// bind pose, after commit c6a7e5c6 (collision/library.go ModelShapes). They come from a data pack's
// rig, else the player's game the first time; nil when the definition has no model with such shapes or neither can be read.
func (l *Library) EntityShapes(definition uint64) []props.Shape {
	l.objectMu.RLock()
	kept, done := l.entityShapes[definition]
	l.objectMu.RUnlock()
	if done {
		return kept
	}
	l.objectMu.Lock()
	defer l.objectMu.Unlock()
	if shapes, done := l.entityShapes[definition]; done {
		return shapes
	}
	shapes := l.entityRig(definition).PosedAll(nil)
	l.entityShapes[definition] = shapes
	return shapes
}

// EntityStaticShapes are EntityShapes less the moving parts' (props.Rig.Posed): the parts the client's builders make static
// shapes of category 1, 0x80, 0x400 or 0x1000, the only categories in the character mover's include (filter,
// : 0x1081, 0x1481 or 0x1499; the pair filter wants each side's category in the other's include).
// A moving part is a dynamic body (category 0x100), a 0x800 part or a body another builder makes (a sensor is none): no
// character meets it (props package notes). These are what a made entity puts in a mover's way.
func (l *Library) EntityStaticShapes(definition uint64) []props.Shape {
	l.objectMu.RLock()
	kept, done := l.entityStatic[definition]
	l.objectMu.RUnlock()
	if done {
		return kept
	}
	l.objectMu.Lock()
	defer l.objectMu.Unlock()
	if shapes, done := l.entityStatic[definition]; done {
		return shapes
	}
	shapes := l.entityRig(definition).Posed(nil)
	l.entityStatic[definition] = shapes
	return shapes
}

// EntityGeometries returns cached contact geometries for EntityShapes(definition) at unit scale.
func (l *Library) EntityGeometries(definition uint64) []contacts.Geometry {
	l.objectMu.RLock()
	kept, done := l.entityGeoms[definition]
	l.objectMu.RUnlock()
	if done {
		return kept
	}
	shapes := l.EntityShapes(definition)
	geoms := ObjectGeometries(shapes, props.Vec{1, 1, 1})
	l.objectMu.Lock()
	if existing, ok := l.entityGeoms[definition]; ok {
		l.objectMu.Unlock()
		return existing
	}
	l.entityGeoms[definition] = geoms
	l.objectMu.Unlock()
	return geoms
}

// EntityRig is entityRig under the lock.
func (l *Library) EntityRig(definition uint64) props.Rig {
	l.objectMu.RLock()
	kept, done := l.entityRigs[definition]
	l.objectMu.RUnlock()
	if done {
		return kept
	}
	l.objectMu.Lock()
	defer l.objectMu.Unlock()
	return l.entityRig(definition)
}

// entityRig is the rig of an entity definition's model (EntityShapes), read once; the zero rig when there is none. Called
// with objectMu held.
func (l *Library) entityRig(definition uint64) props.Rig {
	if rig, done := l.entityRigs[definition]; done {
		return rig
	}
	var rig props.Rig
	if packed, ok := l.rigs[definition]; ok {
		rig = packed
	} else if model, found := l.modelOf(definition); found && l.rigs == nil && l.openInstall() { // a pack's rigs hold every model (ObjectShapes)
		data, err := l.install.Read(model.Key)
		if err == nil {
			rig, err = props.ModelRig(data, Kept)
		}
		if err != nil {
			l.log.Warnf("the model of definition %#x: %v", definition, err)
		}
	}
	l.entityRigs[definition] = rig
	return rig
}

// modelOf is a definition's model as the graph data has it, when the install holds the model as a file of its own.
func (l *Library) modelOf(definition uint64) (graph.Model, bool) {
	if l.graphs == nil {
		return graph.Model{}, false
	}
	model, found := l.graphs.ModelOf(definition)
	return model, found && model.HasKey
}

// openInstall opens the player's game for the models once (under objectMu); false when there is none to open.
func (l *Library) openInstall() bool {
	if l.install != nil {
		return true
	}
	root, installed := l.installedGame()
	if !installed {
		return false
	}
	install, err := casc.OpenInstall(root)
	if err != nil {
		l.log.Warnf("the map objects' models: %v", err)
		return false
	}
	l.install = install
	return true
}

// ObjectFrames are the frames of the nodes the parts of the model of a map object's definition hang on, by node (after ObjectShapes read the
// model): where the client keeps a hero standing on that part (the parent's sub-index). Nodes at the entity's own origin are left out.
func (l *Library) ObjectFrames(definition uint64) map[uint32]props.Frame {
	l.objectMu.Lock()
	defer l.objectMu.Unlock()
	return l.objectFrames[definition]
}
