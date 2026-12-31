// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/match"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server"
	"openwatch/internal/game/workshop"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/paths"
	"openwatch/internal/testutil"
	"openwatch/internal/zstd"
)

func TestANativeWorkshopPresetRunsAfterSaveImportAndRestart(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	t.Cleanup(func() {
		if t.Failed() {
			for line := range strings.SplitSeq(f.h.Log.Text(), "\n") {
				if strings.Contains(line, "fits no datagram") {
					t.Log(line)
				}
			}
		}
	})
	inPlace(f)
	deps := workshopIntegrationDeps(f)
	preparations := countWorkshopPreparations(f, deps)
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	createRoom(b, "Imported")
	b.Expect(jamgroups.MatchLobby, 53002)

	rules := nativeWorkshopRules()
	uploadNativeWorkshop(f, a, 0, 3, rules)
	a.Send(jamgroups.CustomLaunch, 40800, jamcodec.Message{"+0x78": int64(3)})
	saved := expectNativeWorkshopPreset(f, a, rules)

	uploadNativeWorkshop(f, a, 2, -1, rules)
	share := a.Expect(jamgroups.CustomPresets, 40913).Value
	code := jamcodec.StringAt(share, "+0x78")
	if code == "" || jamcodec.UintAt(share, "+0xA1") != 0 {
		t.Fatalf("share response = %v, want a valid room code", share)
	}
	b.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": code, "+0xA0": false})
	expectNativeWorkshopPreset(f, b, rules)

	uploadNativeWorkshop(f, a, 1, -1, saved)
	a.Flush()
	b.Flush()
	prepared := preparations.Load()
	if prepared == 0 {
		t.Fatal("neither upload nor import prepared the native rules")
	}
	started := startedSpec(f, a)
	imported := startedSpec(f, b)

	factory := match.NewFactory(deps)
	for _, spec := range []struct {
		name    string
		mapSpec gamehost.MapSpec
	}{
		{"saved preset", started},
		{"imported code", imported},
	} {
		t.Run(spec.name, func(t *testing.T) {
			assertNativeWorkshopMatch(t, f.h.Server.Schemas, factory, deps.Messages, spec.mapSpec, rules)
		})
	}

	id := matchOf(f, b)
	f.h.Game.Connect(b.account.ID)
	b.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(3)})
	testutil.WaitFor(t, "the native Workshop restart", func() bool { return f.h.Game.Restarts(id) == 1 })
	restarted, ok := f.h.Game.MatchSpec(id)
	if !ok {
		t.Fatal("restart lost the match spec")
	}
	if got := preparations.Load(); got != prepared {
		t.Fatalf("Start or Restart prepared the same rules again, got %d calls, want %d", got, prepared)
	}
	if !bytes.Equal(restarted.WorkshopNative, imported.WorkshopNative) {
		t.Fatal("restart changed the prepared rules")
	}
	t.Run("restarted code", func(t *testing.T) {
		assertNativeWorkshopMatch(t, f.h.Server.Schemas, factory, deps.Messages, restarted, rules)
	})
}

func TestALocalizedWorkshopExportIsPreparedBeforeHandoff(t *testing.T) {
	const spanish = `configuración
{
}
regla("Prueba")
{
 evento { En curso - Global; }
 acciones { Establecer variable global(D, 23); }
}
`
	const french = `paramètres
{
}
règle("Essai")
{
 évènement { Toute la partie - Tout le monde; }
 actions { Définir une variable globale(D, 29); }
}
`

	src := gamedatatest.Source(t)
	names := &match.WorkshopSource{Open: func() (workshop.Opener, error) { return src, nil }}
	for _, test := range []struct {
		name, code, text string
		want             float64
	}{
		{name: "esMX code", code: "ESMX1", text: spanish, want: 23},
		{name: "frFR code", code: "FRFR1", text: french, want: 29},
		{name: "esMX editor", text: spanish, want: 23},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t, matchmaker.Settings{})
			sourceDeps := workshopIntegrationDeps(f)
			sourceDeps.Workshop = names
			preparations := countWorkshopPreparations(f, sourceDeps)
			hostDeps := *sourceDeps
			hostDeps.Workshop = nil
			a := f.login("Alpha")
			createRoom(a, "Editor")
			a.Expect(jamgroups.MatchLobby, 53002)
			if test.code != "" {
				codes := withCodes(f, t.TempDir())
				if err := os.WriteFile(codes.Path(test.code), []byte(test.text), 0o644); err != nil {
					t.Fatal(err)
				}
				a.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": test.code, "+0xA0": false})
				a.Expect(jamgroups.CustomPresets, 40901)
			} else {
				packed := base64.StdEncoding.EncodeToString(zstd.EncodeRaw([]byte(test.text)))
				for i := 0; i < 2; i++ {
					a.Send(jamgroups.GameRequest, 24013, jamcodec.Message{"+0x168": packed, "+0x190": uint64(1)})
				}
			}
			a.Flush()
			if source := f.room(a).WorkshopScript(); source != test.text {
				t.Fatalf("the room kept source %q, want %q", source, test.text)
			}
			if got := preparations.Load(); got != 1 {
				t.Fatalf("the room prepared its text %d times, want once", got)
			}

			spec := startedSpec(f, a)
			if got := preparations.Load(); got != 1 {
				t.Fatalf("Start prepared the same text again, got %d calls, want 1", got)
			}
			var envelope workshop.NativeScript
			if err := json.Unmarshal(spec.WorkshopNative, &envelope); err != nil {
				t.Fatal(err)
			}
			if envelope.Prepared == nil {
				t.Fatal("the game host received no prepared program for the text export")
			}
			m, _ := tickWorkshopIntegrationMatch(t, match.NewFactory(&hostDeps), spec)
			vars := m.WorkshopGlobals()
			if vars == nil {
				for line := range strings.SplitSeq(f.h.Log.Text(), "\n") {
					if strings.Contains(line, "workshop") {
						t.Log(line)
					}
				}
				t.Fatal("no legacy Workshop rule set ran in the match")
			}
			if got := vars.EntityVar(vars.Entity, 0xFF82); got != expr.F32(test.want) {
				t.Fatalf("global variable D = %v, want %v", got, test.want)
			}
		})
	}
}

func countWorkshopPreparations(f *fixture, deps *match.Deps) *atomic.Int32 {
	calls := new(atomic.Int32)
	f.h.Server.LockState()
	f.h.Server.PrepareWorkshop = func(native json.RawMessage, text string) (json.RawMessage, error) {
		if len(native) > 0 || text != "" {
			calls.Add(1)
		}
		return deps.PrepareWorkshop(native, text)
	}
	f.h.Server.UnlockState()
	return calls
}

func nativeWorkshopRules() []jamcodec.Message {
	// Authored fixture following the wire Workshop rule format.
	number := func(bits uint64) jamcodec.Message {
		return jamcodec.Message{"+0x24": uint64(0x4876), "+0x8": []any{uint64(6), bits}}
	}
	set := func(value jamcodec.Message) jamcodec.Message {
		return jamcodec.Message{"+0x18": uint64(0), "+0x0": []any{jamcodec.Message{"+0x20": uint64(3)}, value}}
	}
	add := jamcodec.Message{"+0x24": uint64(0x55B1), "+0x8": []any{
		uint64(12), uint64(0x0D80000000004876), uint64(6), uint64(0x40000000),
		uint64(12), uint64(0x0D80000000004876), uint64(6), uint64(0x41700000),
	}}
	failedCondition := jamcodec.Message{"+0x1D": true, "+0x0": []any{
		jamcodec.Message{"+0x24": uint64(0x4877)}, jamcodec.Message{}, jamcodec.Message{"+0x24": uint64(0x4878)},
	}}
	skippedAction := set(number(0x42C60000))
	skippedAction["+0x1C"] = true
	skippedAction["+0x20"] = "Se omite"
	return []jamcodec.Message{
		{
			"+0x50": "Regla numérica",
			"+0x30": jamcodec.Message{"+0x8": uint64(0)},
			"+0x0":  []any{failedCondition},
			"+0x18": []any{set(add), skippedAction},
		},
		{
			"+0x50": "Regla deshabilitada",
			"+0x30": jamcodec.Message{"+0x8": uint64(0)},
			"+0x48": true,
			"+0x18": []any{set(number(0x42C60000))},
		},
	}
}

func uploadNativeWorkshop(f *fixture, a *player, kind uint64, preset int64, rules []jamcodec.Message) {
	f.t.Helper()
	settings := jamcodec.Clone(f.room(a).Settings).(jamcodec.Message)
	mapEntry := jamcodec.ListAt(settings, "+0x0")[0]
	_, mode := chosenMode(f, a)
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{"+0x78": kind, "+0x7C": preset, "+0xB0": settings, "+0x408": true})
	a.Send(jamgroups.CustomLaunch, 40803, jamcodec.Message{"+0x78": mapEntry, "+0x1B8": true})
	a.Send(jamgroups.CustomLaunch, 40804, jamcodec.Message{"+0x78": mode, "+0x1B0": true})
	for i, rule := range rules {
		a.Send(jamgroups.CustomLaunch, 40806, jamcodec.Message{"+0x78": rule, "+0x1D0": uint64(0), "+0x1D1": i+1 < len(rules)})
	}
}

func expectNativeWorkshopPreset(f *fixture, a *player, want []jamcodec.Message) []jamcodec.Message {
	f.t.Helper()
	a.Expect(jamgroups.CustomPresets, 40901)
	var rules []jamcodec.Message
	for i, rule := range want {
		download := a.Expect(jamgroups.CustomPresets, 40905).Value
		got := jamcodec.MessageAt(download, "+0x78")
		assertNativeWorkshopRule(f.t, f.h.Server.Schemas, i, got, rule)
		rules = append(rules, got)
	}
	a.Expect(jamgroups.CustomPresets, 40906)
	return rules
}

func workshopIntegrationDeps(f *fixture) *match.Deps {
	f.t.Helper()
	data := testutil.DataDir(f.t)
	p := paths.New(filepath.Dir(data))
	p.Logs, p.ReplaysIncoming = f.t.TempDir(), ""
	library, err := collision.NewLibrary(data, f.t.TempDir(), "", nil, f.h.Log)
	if err != nil {
		f.t.Fatal(err)
	}
	deps, err := match.LoadDeps(p, gamedatatest.Graphs(f.t), library, nil, f.h.Log)
	if err != nil {
		f.t.Fatal(err)
	}
	codec, err := messages.Load(data)
	if err != nil {
		f.t.Fatal(err)
	}
	deps.Messages = codec
	deps.InputsDir = ""
	return deps
}

func assertNativeWorkshopMatch(t *testing.T, schema *jamcodec.Schemas, factory *match.Factory, codec *messages.Codec, spec gamehost.MapSpec, want []jamcodec.Message) {
	t.Helper()
	m, player := tickWorkshopIntegrationMatch(t, factory, spec)
	vars := m.WorkshopGlobals()
	if vars == nil {
		t.Fatal("no Workshop rule set ran in the match")
	}
	if got := vars.EntityVar(vars.Entity, 0xFF82); got != expr.F32(17) {
		t.Fatalf("global variable 3 = %v, want 17", got)
	}
	instance := m.InstanceMessage(player)
	before := jamcodec.MessageAt(jamcodec.MessageAt(jamcodec.MessageAt(instance, "+0x80"), "+0x0"), "+0x0")
	beforeRules := jamcodec.ListAt(jamcodec.MessageAt(before, "+0x0"), "+0x0")
	encoded, err := codec.Encode(messages.InstanceID, instance)
	if err != nil {
		t.Fatal(err)
	}
	_, decoded, err := codec.ReadMessage(encoded)
	if err != nil {
		t.Fatal(err)
	}
	gameSetup := jamcodec.MessageAt(jamcodec.MessageAt(jamcodec.MessageAt(decoded, "+0x80"), "+0x0"), "+0x0")
	rules := jamcodec.ListAt(jamcodec.MessageAt(gameSetup, "+0x0"), "+0x0")
	compact, err := workshop.SetupTree(gameSetup)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != len(want) || len(compact.Rules) != len(want) {
		t.Fatalf("20300 Workshop rule count = %d before encode, %d after decode, %d in compact text, want %d", len(beforeRules), len(rules), len(compact.Rules), len(want))
	}
	for i, raw := range rules {
		assertNativeWorkshopRule(t, schema, i, raw.(jamcodec.Message), want[i])
	}
	active := compact.Rules[0]
	if active.Name != "Regla numérica" || len(active.Conditions) != 1 || !active.Conditions[0].Disabled || !compact.Rules[1].Disabled {
		t.Fatalf("20300 compact rules lost the rule name or the disabled markers: %+v", compact.Rules)
	}
}

func tickWorkshopIntegrationMatch(t *testing.T, factory *match.Factory, spec gamehost.MapSpec) (*match.Match, server.Player) {
	t.Helper()
	if spec.Workshop != "" || len(spec.WorkshopNative) == 0 {
		t.Fatalf("handoff sent %d bytes of Workshop text and %d bytes of prepared rules", len(spec.Workshop), len(spec.WorkshopNative))
	}
	body, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	var received gamehost.MapSpec
	if err := json.Unmarshal(body, &received); err != nil {
		t.Fatal(err)
	}
	game, err := factory.NewMatch(received, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	m := game.(*match.Match)
	player, err := m.AddPlayer(gamehost.PlayerSpec{Account: 1, Name: "Host", Team: 0})
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 10; i++ {
		m.Update(1000+float64(i)/60, 1000+i, 1)
	}
	return m, player
}

func assertNativeWorkshopRule(t *testing.T, schema *jamcodec.Schemas, i int, got, want jamcodec.Message) {
	t.Helper()
	haveWire, err := schema.Encode(jamgroups.CustomPresets, 40905, jamcodec.Message{"+0x78": got})
	if err != nil {
		t.Fatal(err)
	}
	wantWire, err := schema.Encode(jamgroups.CustomPresets, 40905, jamcodec.Message{"+0x78": want})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(haveWire, wantWire) {
		t.Fatalf("Workshop rule %d = %v, want %v", i, got, want)
	}
}
