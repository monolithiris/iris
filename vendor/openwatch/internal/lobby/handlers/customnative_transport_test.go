// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/game/workshop"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/zstd"
)

const nativeExport = `regla("Prueba")
{
 evento { En curso - Global; }
 acciones { Establecer variable global(A, 17); }
}
`

func beginNativeUpload(f *fixture, a *player, kind uint64) {
	settings := roomSettingsOf(f, a)
	maps := jamcodec.ListAt(settings, "+0x0")
	settings["+0x0"] = []any{}
	a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{
		"+0x78": kind, "+0x7C": int64(-1), "+0xB0": settings, "+0x408": true,
	})
	for _, entry := range maps {
		a.Send(jamgroups.CustomLaunch, 40803, jamcodec.Message{"+0x78": entry, "+0x1B8": true})
	}
}

func sendNativeUpload(f *fixture, a *player, kind uint64, text string) {
	beginNativeUpload(f, a, kind)
	for i, name := range []string{"Prueba", "Regla dos"} {
		a.Send(jamgroups.CustomLaunch, 40806, nativeTransportRule(i, name))
	}
	a.Send(jamgroups.CustomLaunch, 40806, jamcodec.Message{
		"+0x128": jamcodec.Message{"+0x0": "Nombre"}, "+0x1D0": uint64(2), "+0x1D1": true,
	})
	if text != "" {
		sendNativeUploadEnd(a, text)
	}
}

func nativeTransportRule(index int, name string) jamcodec.Message {
	return jamcodec.Message{
		"+0x78":  jamcodec.Message{"+0x30": jamcodec.Message{"+0x10": int64(-1)}, "+0x50": name},
		"+0x1C8": uint64(index), "+0x1D1": true,
	}
}

func sendNativeUploadEnd(a *player, text string) {
	packed := base64.StdEncoding.EncodeToString(zstd.EncodeRaw([]byte(text)))
	a.Send(jamgroups.CustomLaunch, 40807, jamcodec.Message{"+0x190": uint64(0), "+0x191": true})
	a.Send(jamgroups.CustomLaunch, 40807, jamcodec.Message{"+0x168": packed, "+0x190": uint64(1)})
}

func nativeSpec(t *testing.T, spec gamehost.MapSpec) workshop.NativeScript {
	t.Helper()
	data, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		Native workshop.NativeScript `json:"workshop_native"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		t.Fatal(err)
	}
	return envelope.Native
}

func expectNativeTransportTree(t *testing.T, spec gamehost.MapSpec) {
	t.Helper()
	native := nativeSpec(t, spec)
	tree := native.Tree
	if tree == nil || len(tree.Rules) != 2 || tree.Rules[0].Name != "Prueba" || tree.Rules[1].Name != "Regla dos" {
		t.Fatalf("Start's native rules = %+v, want the two complete uploaded rules in order", tree)
	}
	if spec.Workshop != "" {
		t.Fatalf("Start handed off raw Workshop text %q", spec.Workshop)
	}
	if got := native.GlobalVars[0]; got != "Nombre" {
		t.Fatalf("global declaration 0 = %q, want Nombre", got)
	}
}

func TestCompletedStartUploadCarriesNativeRulesAndOriginalExport(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	sendNativeUpload(f, a, 1, nativeExport)
	a.Flush()
	if got := f.room(a).WorkshopScript(); got != nativeExport {
		t.Fatalf("room export = %q, want %q", got, nativeExport)
	}
	expectNativeTransportTree(t, startedSpec(f, a))
}

func TestIncompleteStartUploadDoesNotHandOffNativeRules(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	sendNativeUpload(f, a, 1, "")
	expectNativeUploadStartError(t, a)
}

func TestCompletedUploadWithOnlyDeclarationsCanStart(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	beginNativeUpload(f, a, 1)
	a.Send(jamgroups.CustomLaunch, 40806, jamcodec.Message{
		"+0x128": jamcodec.Message{"+0x0": "Nombre"}, "+0x1D0": uint64(2),
	})
	a.Flush()
	spec := startedSpec(f, a)
	if tree := nativeSpec(t, spec).Tree; tree != nil || spec.Workshop != "" {
		t.Fatalf("Start handed off tree %+v and text %q for a preset without rules", tree, spec.Workshop)
	}
}

func TestNativeShareImportVerifiesTheStoredRuleBatch(t *testing.T) {
	for _, damaged := range []bool{false, true} {
		name := "valid"
		if damaged {
			name = "missing declaration"
		}
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, matchmaker.Settings{})
			a, b := f.login("Alpha"), f.login("Bravo")
			createRoom(a, "Editor")
			a.Expect(jamgroups.MatchLobby, 53002)
			sendNativeUpload(f, a, 2, nativeExport)
			code := jamcodec.StringAt(a.Expect(jamgroups.CustomPresets, 40913).Value, "+0x78")
			a.Flush()
			data, err := os.ReadFile(a.account.Path)
			if err != nil {
				t.Fatal(err)
			}
			var profile accounts.Profile
			if err := json.Unmarshal(data, &profile); err != nil {
				t.Fatal(err)
			}
			if len(profile.SettingsCodes) != 1 || profile.SettingsCodes[0].Code != code || len(profile.SettingsCodes[0].Rules) != 3 {
				t.Fatalf("stored codes = %+v, want code %q with two 40905 rules and one declaration", profile.SettingsCodes, code)
			}
			if damaged {
				profile.SettingsCodes[0].Rules = profile.SettingsCodes[0].Rules[:2]
			}
			f.h.Server.LockState()
			a.account.Profile.SettingsCodes = profile.SettingsCodes
			f.h.Server.UnlockState()
			createRoom(b, "Imported")
			b.Expect(jamgroups.MatchLobby, 53002)
			b.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": code})
			b.Expect(jamgroups.CustomPresets, 40901)
			b.Flush()
			if got := f.room(b).WorkshopScript(); got != nativeExport {
				t.Fatalf("imported export = %q, want %q", got, nativeExport)
			}
			if damaged {
				expectStartWithoutWorkshop(t, f, b)
				return
			}
			expectNativeTransportTree(t, startedSpec(f, b))
		})
	}
}

func TestWorkshopEditorUpdatesThePreparedScript(t *testing.T) {
	for _, id := range []uint32{24008, 24012, 24013} {
		t.Run(map[uint32]string{24008: "settings", 24012: "rule stream", 24013: "workshop part"}[id], func(t *testing.T) {
			f := newFixture(t, matchmaker.Settings{})
			a := f.login("Alpha")
			createRoom(a, "Editor")
			a.Expect(jamgroups.MatchLobby, 53002)
			sendNativeUpload(f, a, 1, nativeExport)
			a.Flush()
			switch id {
			case 24008:
				a.Send(jamgroups.GameRequest, id, jamcodec.Message{"+0x78": roomSettingsOf(f, a)})
				a.Send(jamgroups.GameRequest, 24013, jamcodec.Message{"+0x190": uint64(0), "+0x191": true})
				a.Send(jamgroups.GameRequest, 24013, editorExport(nativeExport))
			case 24012:
				a.Send(jamgroups.GameRequest, id, nativeTransportRule(0, "Edit"))
				expectNativeUploadStartError(t, a)
				a.Send(jamgroups.GameRequest, 24013, editorExport(nativeExport))
			case 24013:
				a.Send(jamgroups.GameRequest, id, editorExport(nativeExport+"\n// updated"))
			}
			a.Flush()
			spec := startedSpec(f, a)
			if id == 24008 {
				expectNativeTransportTree(t, spec)
			} else if tree := nativeSpec(t, spec).Tree; tree != nil || spec.Workshop != "" || len(spec.WorkshopNative) == 0 {
				t.Fatalf("editing handed off tree %+v, raw text %q and payload %s, want converted export", tree, spec.Workshop, spec.WorkshopNative)
			}
		})
	}
}

// Catches: a match without its script after an edit whose text the client left out, as it does while it holds its settings for
// invalid (0xB84550): the edit's rules run, not the older text's (live 2026-12-19, a script that ran after some restarts).
func TestAnEditWithoutItsTextRunsItsRules(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24013, editorExport(nativeExport))
	a.Flush()
	a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": roomSettingsOf(f, a)})
	for i, name := range []string{"Prueba", "Regla dos"} {
		a.Send(jamgroups.GameRequest, 24012, nativeTransportRule(i, name))
	}
	a.Send(jamgroups.GameRequest, 24012, jamcodec.Message{
		"+0x128": jamcodec.Message{"+0x0": "Nombre"}, "+0x1D0": uint64(2), "+0x1D1": true,
	})
	a.Send(jamgroups.GameRequest, 24013, jamcodec.Message{"+0x190": uint64(0), "+0x191": false})
	a.Flush()
	expectNativeTransportTree(t, startedSpec(f, a))
}

func TestRestartReloadsTheClientWhenNativeRulesChange(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	inPlace(f)
	a := f.login("Alpha")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	sendNativeUpload(f, a, 1, nativeExport)
	a.Flush()
	expectNativeTransportTree(t, startedSpec(f, a))
	id := matchOf(f, a)
	f.h.Game.Connect(a.account.ID)
	a.Send(jamgroups.GameRequest, 24012, nativeTransportRule(0, "Edit"))
	a.Send(jamgroups.GameRequest, 24013, editorExport(nativeExport))
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(3)})
	a.Flush()
	home, err := f.h.Game.GoingHome(context.Background(), a.account.ID, id)
	if err != nil || !home || f.h.Game.Restarts(id) != 0 {
		t.Fatalf("Restart: going home %v, error %v, in-place restarts %d", home, err, f.h.Game.Restarts(id))
	}
}

func TestMalformedNativeStartUploadWithoutTextReportsError(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	sendNativeUpload(f, a, 1, "")
	rule := nativeTransportRule(2, "Bad envelope")
	rule["+0x1D0"] = uint64(99)
	a.Send(jamgroups.CustomLaunch, 40806, rule)
	sendNativeUploadEnd(a, "")
	expectStartWithoutWorkshop(t, f, a)
}

func TestUndecodableUploadPartCannotBecomeAnAuthoritativeRuleBatch(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	sendNativeUpload(f, a, 1, "")
	schemas := f.h.Server.Schemas
	wire := slices.Index(schemas.Groups(), jamgroups.CustomLaunch) + 1
	header, err := schemas.Header(jamgroups.CustomLaunch, byte(wire), 40806)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SendRaw(header); err != nil {
		t.Fatal(err)
	}
	sendNativeUploadEnd(a, "")
	expectStartWithoutWorkshop(t, f, a)
}

// Catches: an edit with a rule part the server could not read running without that rule, as if the owner had left it out.
func TestAnEditWithAnUndecodableRulePartDoesNotRunWithoutIt(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	edit := func(broken, ends bool) {
		a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": roomSettingsOf(f, a)})
		a.Send(jamgroups.GameRequest, 24012, nativeTransportRule(0, "Prueba"))
		if broken {
			schemas := f.h.Server.Schemas
			wire := slices.Index(schemas.Groups(), jamgroups.GameRequest) + 1
			header, err := schemas.Header(jamgroups.GameRequest, byte(wire), 24012)
			if err != nil {
				t.Fatal(err)
			}
			if err := a.SendRaw(header); err != nil {
				t.Fatal(err)
			}
		} else {
			a.Send(jamgroups.GameRequest, 24012, nativeTransportRule(1, "Regla dos"))
			a.Send(jamgroups.GameRequest, 24012, jamcodec.Message{
				"+0x128": jamcodec.Message{"+0x0": "Nombre"}, "+0x1D0": uint64(2), "+0x1D1": true,
			})
		}
		if ends {
			a.Send(jamgroups.GameRequest, 24013, jamcodec.Message{"+0x190": uint64(0), "+0x191": false})
		}
		a.Flush()
	}
	edit(true, true)
	if _, err := f.room(a).PreparedWorkshop(); err == nil {
		t.Error("an edit with an unread rule part was prepared without an error")
	}
	edit(true, false) // cut off before its end: the parts it missed are none of the next edit's
	edit(false, true)
	expectNativeTransportTree(t, startedSpec(f, a))
}

// expectStartWithoutWorkshop: a Workshop script that cannot be prepared does not hold Start (workshopHold); the match goes
// without it and the owner is told why in the lobby chat.
func expectStartWithoutWorkshop(t *testing.T, f *fixture, a *player) {
	t.Helper()
	a.Flush()
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	told := ""
	for _, msg := range a.Flush() {
		if msg.CRC == jamgroups.ChatIn && msg.ID == 20400 {
			told += serverChatText(t, msg.Value) + "; "
		}
	}
	const line = "Workshop: the game goes without its rules: the server cannot prepare them (details in the server log).; "
	if told != line { // a fixed line: no internal error chain reaches the player (PR #382 review)
		t.Fatalf("Start told the owner %q, want only %q", told, line)
	}
	spec, ok := f.h.Game.MatchSpec(matchOf(f, a))
	if !ok {
		t.Fatal("Start made no match")
	}
	if len(spec.WorkshopNative) != 0 || spec.Workshop != "" {
		t.Fatalf("the match got a Workshop script it could not prepare: native %s, text %q", spec.WorkshopNative, spec.Workshop)
	}
}

func expectNativeUploadStartError(t *testing.T, a *player) {
	t.Helper()
	a.Flush()
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	got := a.Flush()
	for _, msg := range got {
		if msg.CRC == jamgroups.Handoff && msg.ID == 20600 {
			t.Fatal("Start created a match despite the incomplete or malformed upload")
		}
	}
	for _, msg := range got {
		if msg.CRC == jamgroups.ChatIn && msg.ID == 20400 &&
			strings.Contains(serverChatText(t, msg.Value), "Cannot start the custom game: ") {
			return
		}
	}
	t.Fatal("Start reported no error for the incomplete or malformed upload")
}

// TestASharedCodeKeepsTheEditorsTextCompressedInItsData: a code shared with native rules and no text in its upload keeps
// the room's export inside its 40901 Data (zstd'd, as main kept it), not as plain text beside it, and only when the
// room's prepared script came from that export (keepUploadWorkshopText). Catches: half a MB of plain text per code in
// the profile, and a stale or unfinished edit kept as the code's rules.
func TestASharedCodeKeepsTheEditorsTextCompressedInItsData(t *testing.T) {
	for _, editing := range []bool{false, true} {
		t.Run(map[bool]string{false: "matching export", true: "unfinished edit"}[editing], func(t *testing.T) {
			f := newFixture(t, matchmaker.Settings{})
			a := f.login("Alpha")
			createRoom(a, "Editor")
			a.Expect(jamgroups.MatchLobby, 53002)
			a.Send(jamgroups.GameRequest, 24013, editorExport(nativeExport))
			if editing {
				a.Send(jamgroups.GameRequest, 24013, jamcodec.Message{"+0x190": uint64(0), "+0x191": true})
			}
			a.Flush()
			sendNativeUpload(f, a, 2, "")
			a.Send(jamgroups.CustomLaunch, 40807, jamcodec.Message{"+0x190": uint64(0), "+0x191": false})
			a.Expect(jamgroups.CustomPresets, 40913)
			a.Flush()
			codes := loadWorkshopProfile(t, a).SettingsCodes
			if len(codes) != 1 || len(codes[0].Rules) != 3 {
				t.Fatalf("stored codes = %+v, want one with three rules", codes)
			}
			if codes[0].Script != "" {
				t.Fatalf("the code kept %d bytes of plain text beside its Data", len(codes[0].Script))
			}
			header, err := f.h.Server.Schemas.Decode(jamgroups.CustomPresets, 40901, codes[0].Data, true)
			if err != nil {
				t.Fatal(err)
			}
			packed := jamcodec.StringAt(jamcodec.MessageAt(header, "+0x2F8"), "+0xF0")
			text := ""
			if packed != "" {
				raw, err := base64.StdEncoding.DecodeString(packed)
				if err != nil {
					t.Fatal(err)
				}
				var out strings.Builder
				if _, err := io.Copy(&out, zstd.NewReader(bytes.NewReader(raw))); err != nil {
					t.Fatal(err)
				}
				text = out.String()
			}
			if want := map[bool]string{false: nativeExport, true: ""}[editing]; text != want {
				t.Fatalf("the code's Data keeps text %q, want %q", text, want)
			}
		})
	}
}
