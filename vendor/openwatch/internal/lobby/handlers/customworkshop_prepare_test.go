// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/zstd"
)

func prepareWorkshopForFakeHost(native json.RawMessage, text string) (json.RawMessage, error) {
	if len(native) == 0 && text != "" {
		return json.RawMessage(`{"test_prepared":true}`), nil
	}
	return native, nil
}

func editorExport(text string) jamcodec.Message {
	return jamcodec.Message{
		"+0x168": base64.StdEncoding.EncodeToString(zstd.EncodeRaw([]byte(text))), "+0x190": uint64(1),
	}
}

func TestEditorsWorkshopTextIsPreparedBeforeHandoff(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	inPlace(f)
	var prepared atomic.Int32
	f.h.Server.PrepareWorkshop = func(native json.RawMessage, text string) (json.RawMessage, error) {
		prepared.Add(1)
		if text != nativeExport || len(native) != 0 {
			t.Errorf("prepare input native %s, text %q", native, text)
		}
		return prepareWorkshopForFakeHost(native, text)
	}
	a := f.login("Alpha")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24013, jamcodec.Message{"+0x190": uint64(0), "+0x191": true})
	a.Flush()
	if got := prepared.Load(); got != 0 {
		t.Fatalf("the unfinished editor update prepared %d payloads", got)
	}
	a.Send(jamgroups.GameRequest, 24013, editorExport(nativeExport))
	a.Flush()
	if got := prepared.Load(); got != 1 {
		t.Fatalf("the editor prepared %d payloads before Start, want 1", got)
	}
	a.Send(jamgroups.GameRequest, 24013, editorExport(nativeExport))
	spec := startedSpec(f, a)
	if spec.Workshop != "" || len(spec.WorkshopNative) == 0 {
		t.Fatalf("Start handed off raw text %q and prepared payload %s", spec.Workshop, spec.WorkshopNative)
	}
	if got := f.room(a).WorkshopScript(); got != nativeExport {
		t.Fatalf("room export = %q, want %q", got, nativeExport)
	}
	id := matchOf(f, a)
	f.h.Game.Connect(a.account.ID)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(3)})
	a.Flush()
	restarted, ok := f.h.Game.MatchSpec(id)
	if !ok || string(restarted.WorkshopNative) != string(spec.WorkshopNative) || f.h.Game.Restarts(id) != 1 {
		t.Fatalf("Restart did not reuse prepared payload %s", spec.WorkshopNative)
	}
	if got := prepared.Load(); got != 1 {
		t.Fatalf("identical editor update, Start and Restart invoked preparation %d times, want 1", got)
	}
	if home, err := f.h.Game.GoingHome(context.Background(), a.account.ID, id); err != nil || home {
		t.Fatalf("Restart sent the player to the room: %v, %v", home, err)
	}
}

func TestWorkshopPreparationErrorIsReusedUntilTheExportChanges(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	var attempts atomic.Int32
	f.h.Server.PrepareWorkshop = func(native json.RawMessage, text string) (json.RawMessage, error) {
		if attempts.Add(1) == 1 {
			return nil, errors.New("test Workshop conversion failure")
		}
		return prepareWorkshopForFakeHost(native, text)
	}
	a := f.login("Alpha")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24013, editorExport(nativeExport))
	a.Send(jamgroups.GameRequest, 24013, editorExport(nativeExport))
	a.Flush()
	if got := attempts.Load(); got != 1 {
		t.Fatalf("an unchanged export prepared %d times, want 1", got)
	}
	a.Send(jamgroups.GameRequest, 24013, editorExport(nativeExport+"\n"))
	spec := startedSpec(f, a)
	if len(spec.WorkshopNative) == 0 || spec.Workshop != "" {
		t.Fatalf("recovered start got native %s and raw %q", spec.WorkshopNative, spec.Workshop)
	}
}

// TestAWorkshopScriptThatCannotBePreparedDoesNotHoldStart: an export the server cannot prepare (text the parser refuses,
// one past the size bound) starts the match without the script and tells the owner, as main started it without one.
// Catches: Start refused for good on any Workshop text the server cannot read.
func TestAWorkshopScriptThatCannotBePreparedDoesNotHoldStart(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	f.h.Server.PrepareWorkshop = func(json.RawMessage, string) (json.RawMessage, error) {
		return nil, errors.New("workshop: parse: unknown syntax")
	}
	a := f.login("Alpha")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24013, editorExport(nativeExport))
	expectStartWithoutWorkshop(t, f, a)
}

func TestAnOldSharedCodeStartsFromItsNativeRuleUpload(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	rules := nativeWorkshopRules()
	uploadNativeWorkshop(f, a, 2, -1, rules)
	share := a.Expect(jamgroups.CustomPresets, 40913).Value
	code := jamcodec.StringAt(share, "+0x78")
	if code == "" || jamcodec.UintAt(share, "+0xA1") != 0 {
		t.Fatalf("failed to share rules: %v", share)
	}
	f.h.Server.LockState()
	shared := &a.account.Profile.SettingsCodes[0]
	shared.Workshop = nil
	f.h.Server.UnlockState()

	createRoom(b, "Imported")
	b.Expect(jamgroups.MatchLobby, 53002)
	b.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": code})
	expectNativeWorkshopPreset(f, b, rules)
	spec := startedSpec(f, b)
	if len(spec.WorkshopNative) == 0 || spec.Workshop != "" {
		t.Fatalf("legacy code handed off native %s and raw %q", spec.WorkshopNative, spec.Workshop)
	}
}

func TestNativeUploadDoesNotFallBackToAnEarlierRoomExport(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	f.h.Server.PrepareWorkshop = func(native json.RawMessage, text string) (json.RawMessage, error) {
		if len(native) != 0 && text == "" {
			return nil, errors.New("test unsupported native rule")
		}
		return prepareWorkshopForFakeHost(nil, text)
	}
	a := f.login("Alpha")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24013, editorExport(nativeExport))
	a.Flush()
	beginNativeUpload(f, a, 1)
	row := nativeTransportRule(0, "Different rule")
	row["+0x1D1"] = false
	a.Send(jamgroups.CustomLaunch, 40806, row)
	expectStartWithoutWorkshop(t, f, a)
}

func TestSharedPreparedWorkshopSurvivesProfileReloadWithoutConverter(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24013, editorExport(nativeExport))
	a.Flush()
	code := shareRoom(f, a)
	reloaded := loadWorkshopProfile(t, a)
	if len(reloaded.SettingsCodes) != 1 {
		t.Fatal("the shared code did not reach the profile")
	}
	stored := reloaded.SettingsCodes[0].Workshop
	if stored == nil || string(stored.Prepared) != `{"test_prepared":true}` {
		t.Fatalf("the profile did not save the prepared Workshop program: %+v", stored)
	}
	f.h.Server.LockState()
	f.h.Server.PrepareWorkshop = nil
	a.account.Profile.SettingsCodes = reloaded.SettingsCodes
	f.h.Server.UnlockState()
	createRoom(b, "Imported")
	b.Expect(jamgroups.MatchLobby, 53002)
	b.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": code})
	b.Expect(jamgroups.CustomPresets, 40901)
	b.Flush()
	spec := startedSpec(f, b)
	if spec.Workshop != "" || string(spec.WorkshopNative) != `{"test_prepared":true}` {
		t.Fatalf("reloaded code handed off raw %q and prepared %s", spec.Workshop, spec.WorkshopNative)
	}
	f.h.Server.LockState()
	stored.Prepared = []byte(`{"test_prepared":false}`)
	f.h.Server.UnlockState()
	createRoom(c, "Tampered")
	c.Expect(jamgroups.MatchLobby, 53002)
	c.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": code})
	c.Expect(jamgroups.CustomPresets, 40901)
	expectStartWithoutWorkshop(t, f, c)
}

func TestLargeWorkshopCacheIsRebuiltFromTheSavedExport(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	var calls atomic.Int32
	payload := json.RawMessage(`{"test_prepared":"` + strings.Repeat("X", 256<<10) + `"}`)
	f.h.Server.PrepareWorkshop = func(native json.RawMessage, text string) (json.RawMessage, error) {
		calls.Add(1)
		return payload, nil
	}

	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24013, editorExport(nativeExport))
	a.Flush()
	code := shareRoom(f, a)
	reloaded := loadWorkshopProfile(t, a)
	shared := reloaded.SettingsCodes[0]
	if shared.Workshop != nil && len(shared.Workshop.Prepared) != 0 {
		t.Fatal("the oversized prepared cache was saved in the profile")
	}

	createRoom(b, "Imported")
	b.Expect(jamgroups.MatchLobby, 53002)
	b.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": code})
	b.Expect(jamgroups.CustomPresets, 40901)
	spec := startedSpec(f, b)
	if got := calls.Load(); got != 2 || string(spec.WorkshopNative) != string(payload) {
		t.Fatalf("the imported code made %d prepares and produced %d bytes", got, len(spec.WorkshopNative))
	}
}

func TestProfileDropsAnExistingLargeWorkshopCache(t *testing.T) {
	profile := accounts.Default()
	code := accounts.SettingsCode{Code: "1UA23", Data: []byte("settings"), Rules: [][]byte{[]byte("rules")}}
	saved := &accounts.SavedWorkshop{Prepared: []byte(strings.Repeat("X", 256<<10))}
	saved.Digest = saved.DigestFor(code.Data, code.Rules)
	code.Workshop = saved
	profile.SettingsCodes = append(profile.SettingsCodes, code)

	reloaded := profile.Clone().SettingsCodes[0]
	if len(reloaded.Workshop.Prepared) != 0 || !reloaded.Workshop.ValidFor(reloaded.Data, reloaded.Rules) {
		t.Fatal("removing the legacy cache invalidated the saved source")
	}
}

func TestSavedPresetReusesThePreparedExportAfterProfileReload(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24013, editorExport(nativeExport))
	a.Flush()
	a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{
		"+0x78": uint64(0), "+0x7C": uint64(7), "+0xB0": roomSettingsOf(f, a),
	})
	a.Flush()
	reloaded := loadWorkshopProfile(t, a)
	if len(reloaded.CustomPresets) != 1 || reloaded.CustomPresets[0].Workshop == nil {
		t.Fatal("the profile did not save the prepared preset")
	}
	f.h.Server.LockState()
	f.h.Server.PrepareWorkshop = nil
	a.account.Profile.CustomPresets = reloaded.CustomPresets
	f.h.Server.UnlockState()
	a.Send(jamgroups.GameRequest, 24013, jamcodec.Message{"+0x190": uint64(1), "+0x168": ""})
	a.Flush()
	a.Send(jamgroups.CustomLaunch, 40800, jamcodec.Message{"+0x78": int64(7)})
	a.Expect(jamgroups.CustomPresets, 40901)
	a.Expect(jamgroups.CustomPresets, 40906)
	part := a.Expect(jamgroups.CustomPresets, 40906).Value
	if got := jamcodec.StringAt(part, "+0x168"); got != jamcodec.StringAt(editorExport(nativeExport), "+0x168") {
		t.Fatal("the preset did not return the original editor export")
	}
	a.Send(jamgroups.GameRequest, 24013, part)
	spec := startedSpec(f, a)
	if spec.Workshop != "" || string(spec.WorkshopNative) != `{"test_prepared":true}` {
		t.Fatalf("reloaded preset handed off raw %q and prepared %s", spec.Workshop, spec.WorkshopNative)
	}
}

func TestSettingsOnlyExportStartsWithoutAWorkshopConverter(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	f.h.Server.PrepareWorkshop = nil
	a := f.login("Alpha")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24013, editorExport("settings {\n main {\n Description: Lobby settings\n }\n}"))
	spec := startedSpec(f, a)
	if spec.Workshop != "" || len(spec.WorkshopNative) != 0 {
		t.Fatalf("settings-only export handed off raw %q and prepared %s", spec.Workshop, spec.WorkshopNative)
	}
}

func loadWorkshopProfile(t *testing.T, a *player) accounts.Profile {
	t.Helper()
	a.Flush()
	data, err := os.ReadFile(a.account.Path)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded accounts.Profile
	if err := json.Unmarshal(data, &reloaded); err != nil {
		t.Fatal(err)
	}
	return reloaded
}

// TestSkippedWorkshopRulesAreToldToTheOwner: a text import whose prepare skipped rules (workshop.PreparedProgram.Skipped)
// is told to the room's owner in the lobby chat before Start, with the count and the rules' names, once per prepare.
// Catches: rules missing from the mode with nothing but the match log saying so.
func TestSkippedWorkshopRulesAreToldToTheOwner(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	inPlace(f)
	f.h.Server.PrepareWorkshop = func(native json.RawMessage, text string) (json.RawMessage, error) {
		return json.RawMessage(`{"tree":{},"prepared":{"version":1,"rules":[],"skipped":{"Unsupported":"unknown value","Also":"unknown action"}}}`), nil
	}
	a := f.login("Alpha")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24013, editorExport(nativeExport))
	got := serverChatText(t, a.Expect(jamgroups.ChatIn, 20400).Value)
	if !strings.HasPrefix(got, "Workshop: 2 rules skipped") || !strings.Contains(got, "Also, Unsupported") {
		t.Fatalf("owner told %q, want the two skipped rules", got)
	}
	a.Send(jamgroups.GameRequest, 24013, editorExport(nativeExport)) // the same export: already prepared, told once
	if lines := messagesOf(a.Collect(200*time.Millisecond), jamgroups.ChatIn, 20400); len(lines) != 0 {
		t.Fatalf("the unchanged export told the owner again: %v", lines)
	}
}

// TestSkippedWorkshopRuleNamesAreShortened: the owner's line names at most five skipped rules, each cut to 40 runes, and counts
// the rest. Catches (PR #382 review): rule names of any length in one chat line.
func TestSkippedWorkshopRuleNamesAreShortened(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	inPlace(f)
	long := strings.Repeat("Ä", 60)
	f.h.Server.PrepareWorkshop = func(native json.RawMessage, text string) (json.RawMessage, error) {
		return json.RawMessage(`{"tree":{},"prepared":{"version":1,"rules":[],"skipped":{"A` + long + `":"x","B":"x","C":"x","D":"x","E":"x","F":"x","G":"x"}}}`), nil
	}
	a := f.login("Alpha")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24013, editorExport(nativeExport))
	got := serverChatText(t, a.Expect(jamgroups.ChatIn, 20400).Value)
	want := "Workshop: 7 rules skipped (the server cannot run them): A" + strings.Repeat("Ä", 38) + "…, B, C, D, E and 2 more"
	if got != want {
		t.Fatalf("owner told %q, want %q", got, want)
	}
}
