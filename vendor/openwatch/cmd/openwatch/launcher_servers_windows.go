// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owclient

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"gioui.org/app"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"openwatch/internal/selfupdate"
)

const (
	externalServersFileName = "servers.json"
	maxExternalServersBytes = 64 << 10
	maxExternalServers      = 64
	maxExternalLabelRunes   = 64

	launcherDanger      = 0x9e322c
	launcherDangerHover = 0xb83c35
)

type launcherServer struct {
	address      string
	label        string
	given        string // the name servers.json or the signed feed gives it
	savedAddress bool
	preset       bool // one of launcherPresets, still at its address
	external     bool
	synced       bool // advertised by the signed remote feed
	button       widget.Clickable
	status       launcherServerStatus
	checkedAt    time.Time
	cancelProbe  context.CancelFunc
	viaTunnel    bool
}

type externalServerEntry struct {
	Address string `json:"address"`
	Label   string `json:"label"`
}

type externalServersFile struct {
	Version int                   `json:"version"`
	Servers []externalServerEntry `json:"servers"`
}

var launcherPresets []struct{ address, label string }

func sanitizeServerLabel(raw string) string {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, raw)
	cleaned = strings.TrimSpace(cleaned)
	runes := []rune(cleaned)
	if len(runes) > maxExternalLabelRunes {
		cleaned = strings.TrimSpace(string(runes[:maxExternalLabelRunes]))
	}
	return cleaned
}

func loadExternalServersFile(path string) []externalServerEntry {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() > maxExternalServersBytes {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxExternalServersBytes+1))
	if err != nil || len(raw) > maxExternalServersBytes {
		return nil
	}
	var doc externalServersFile
	if err := json.Unmarshal(raw, &doc); err != nil || doc.Version != 1 {
		return nil
	}
	var out []externalServerEntry
	seen := make(map[string]bool, min(len(doc.Servers), maxExternalServers))
	for _, entry := range doc.Servers {
		if len(out) >= maxExternalServers {
			break
		}
		addr, err := launcherAddress(strings.TrimSpace(entry.Address))
		if err != nil || seen[addr] {
			continue
		}
		seen[addr] = true
		out = append(out, externalServerEntry{
			Address: addr,
			Label:   sanitizeServerLabel(entry.Label),
		})
	}
	return out
}

func loadExternalServers(base, self string) []externalServerEntry {
	var paths []string
	if self != "" {
		exeDir := filepath.Dir(self)
		if exeDir != "" && exeDir != "." {
			paths = append(paths, filepath.Join(exeDir, externalServersFileName))
		}
	}
	if base != "" {
		basePath := filepath.Join(base, externalServersFileName)
		duplicate := false
		for _, existing := range paths {
			if strings.EqualFold(filepath.Clean(existing), filepath.Clean(basePath)) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			paths = append(paths, basePath)
		}
	}
	var merged []externalServerEntry
	indexByAddr := make(map[string]int)
	for _, path := range paths {
		for _, entry := range loadExternalServersFile(path) {
			if idx, ok := indexByAddr[entry.Address]; ok {
				if entry.Label != "" {
					merged[idx].Label = entry.Label
				}
				continue
			}
			if len(merged) >= maxExternalServers {
				break
			}
			indexByAddr[entry.Address] = len(merged)
			merged = append(merged, entry)
		}
	}
	return merged
}

// movedPresets maps retired preset addresses to their replacements when built-in presets exist.
var movedPresets = map[string]string{}

// movePresets names each moved preset in cfg by its address now. A saved login stays at the old address: its password is
// sealed with the address (loginEntropy), so the player signs in again once.
func movePresets(cfg *launcherSettings) {
	move := func(address string) string {
		if to, ok := movedPresets[address]; ok {
			return to
		}
		return address
	}
	cfg.Server = move(cfg.Server)
	for _, list := range [][]string{cfg.Servers, cfg.SavedPresets, cfg.HiddenPresets} {
		for i := range list {
			list[i] = move(list[i]) // one named twice now loads once (findServer, slices.Contains)
		}
	}
	for from, to := range movedPresets {
		if name, ok := cfg.Labels[from]; ok {
			delete(cfg.Labels, from)
			if _, kept := cfg.Labels[to]; !kept {
				cfg.Labels[to] = name
			}
		}
	}
}

// presetLabel is a preset's built-in name; "" for a server the player added.
func presetLabel(server *launcherServer) string {
	if server.preset {
		for _, preset := range launcherPresets {
			if preset.address == server.address {
				return preset.label
			}
		}
	}
	return ""
}

func (u *launcherUI) findServer(address string) *launcherServer {
	for _, server := range u.servers {
		if server.address == address {
			return server
		}
	}
	return nil
}

func (u *launcherUI) findExternalServer(address string) (string, bool) {
	for _, entry := range loadExternalServers(u.base, u.self) {
		if entry.Address == address {
			return entry.Label, true
		}
	}
	if cached, ok := selfupdate.LoadCachedServers(u.base); ok {
		for _, entry := range cached {
			if addr, err := launcherAddress(strings.TrimSpace(entry.Address)); err == nil && addr == address {
				return sanitizeServerLabel(entry.Label), true
			}
		}
	}
	for _, preset := range launcherPresets {
		if preset.address == address {
			return preset.label, true
		}
	}
	return "", false
}

// applySyncedServers merges servers from a verified signed feed into u.servers while preserving user renames,
// user-added servers, explicitly saved servers, hidden servers, and any active signed-in session.
func (u *launcherUI) applySyncedServers(entries []selfupdate.ServerEntry, clear bool) (added, updated, removed int) {
	liveLabels := make(map[string]string, len(entries))
	liveOrder := make([]string, 0, len(entries))
	for _, entry := range entries {
		if len(liveOrder) >= maxExternalServers {
			break
		}
		addr, err := launcherAddress(strings.TrimSpace(entry.Address))
		if err != nil {
			continue
		}
		if _, dup := liveLabels[addr]; dup {
			continue
		}
		liveLabels[addr] = sanitizeServerLabel(entry.Label)
		liveOrder = append(liveOrder, addr)
	}

	// Prune retired feed-only servers unless saved by the user, also in local servers.json/presets, or currently selected.
	localExt := make(map[string]bool)
	for _, ext := range loadExternalServers(u.base, u.self) {
		localExt[ext.Address] = true
	}
	kept := u.servers[:0]
	for _, s := range u.servers {
		if s.synced {
			if _, stillLive := liveLabels[s.address]; !stillLive {
				if clear || (!s.savedAddress && !s.preset && !localExt[s.address] && s.address != u.server) {
					if s.address != u.server || (u.session == nil && !u.authModalOpen) {
						s.stopProbe()
						if s.address == u.server {
							u.server = ""
						}
						removed++
						continue
					}
				}
				s.synced = false
				if !localExt[s.address] {
					s.external = false
				}
			}
		}
		kept = append(kept, s)
	}
	u.servers = kept

	for _, addr := range liveOrder {
		if slices.Contains(u.hiddenServers, addr) {
			continue
		}
		label := liveLabels[addr]
		existing := u.findServer(addr)
		if existing == nil {
			u.servers = append(u.servers, &launcherServer{
				address:  addr,
				label:    label,
				given:    label,
				external: true,
				synced:   true,
			})
			added++
			continue
		}
		existing.synced = true
		existing.external = true
		prevGiven := existing.given
		if label != "" && label != prevGiven {
			existing.given = label
			if existing.label == "" || existing.label == prevGiven {
				existing.label = label
			}
			updated++
		}
	}

	if u.server == "" && u.session == nil && !u.authModalOpen && len(u.servers) > 0 {
		u.server = u.servers[0].address
		u.account.SetText(u.saved[u.server].Account)
		u.remember.Value, u.manualLogin = u.canContinueSaved(), false
	}
	if added > 0 || updated > 0 {
		u.refreshServers(false)
	}
	return added, updated, removed
}

func (u *launcherUI) selectServer(value string) error {
	if u.busy {
		return errors.New("wait for the current operation before switching servers")
	}
	address, err := launcherAddress(strings.TrimSpace(value))
	if err != nil {
		return err
	}
	server := u.findServer(address)
	if server == nil {
		if i := slices.Index(u.hiddenPresets, address); i >= 0 { // a deleted preset added again comes back as the preset
			u.hiddenPresets = slices.Delete(u.hiddenPresets, i, i+1)
			for _, preset := range launcherPresets {
				if preset.address == address {
					server = &launcherServer{address: address, preset: true, label: preset.label}
					u.servers = append(u.servers, server)
				}
			}
		}
	}
	saveAddress := server == nil || u.addingServer && !server.savedAddress
	wasHidden := slices.Contains(u.hiddenServers, address)
	if address == u.server && !saveAddress && !wasHidden {
		u.confirmRemove = ""
		return nil
	}
	cfg := u.settings()
	if wasHidden {
		cfg.HiddenServers = slices.DeleteFunc(slices.Clone(cfg.HiddenServers), func(a string) bool { return a == address })
	}
	if address != u.server {
		cfg.Server, cfg.Account = address, u.saved[address].Account
	}
	externalLabel, isExternal := "", false
	if server == nil && wasHidden {
		externalLabel, isExternal = u.findExternalServer(address)
	}
	if saveAddress {
		if (server != nil && (server.preset || server.external)) || isExternal {
			if !slices.Contains(cfg.SavedPresets, address) {
				cfg.SavedPresets = append(cfg.SavedPresets, address)
			}
		} else {
			if !slices.Contains(cfg.Servers, address) {
				cfg.Servers = append(cfg.Servers, address)
			}
		}
		cfg.HiddenPresets = slices.Clone(u.hiddenPresets)
	}
	if err := u.save(cfg); err != nil {
		return err
	}
	u.hiddenServers = cfg.HiddenServers
	u.confirmRemove = ""
	if server == nil {
		server = &launcherServer{
			address:  address,
			label:    externalLabel,
			given:    externalLabel,
			external: wasHidden && isExternal,
		}
		u.servers = append(u.servers, server)
	}
	if saveAddress {
		server.savedAddress = true
	}
	if address == u.server {
		return nil
	}
	wasSignedIn := u.session != nil
	u.signOutSession()
	u.server = address
	u.account.SetText(cfg.Account)
	u.remember.Value, u.manualLogin = u.canContinueSaved(), false
	u.registering = false
	if wasSignedIn {
		u.status = "Switched to " + serverDisplayName(server) + ". Signed out."
	} else {
		u.status = ""
	}
	return nil
}

func (u *launcherUI) removeServer(address string) error {
	if u.busy {
		return errors.New("wait for the current operation before removing a server")
	}
	trimmed := strings.TrimSpace(address)
	if norm, err := launcherAddress(trimmed); err == nil {
		trimmed = norm
	}
	idx := slices.IndexFunc(u.servers, func(s *launcherServer) bool { return s.address == trimmed })
	if idx < 0 {
		u.confirmRemove = ""
		return nil
	}
	server := u.servers[idx]
	server.stopProbe()

	if err := forgetRememberedLogin(u.base, trimmed); err != nil {
		return err
	}
	delete(u.saved, trimmed)

	if u.consents != nil && u.consents.revoke(trimmed) {
		if err := u.consents.save(integrityConsentPath(u.base)); err != nil {
			return err
		}
	}

	u.tunnelMu.Lock()
	if u.tunnelOf == trimmed {
		u.dropTunnel()
	}
	u.tunnelMu.Unlock()

	wasActive := trimmed == u.server
	wasSignedIn := u.session != nil
	isPreset := server.preset || slices.ContainsFunc(launcherPresets, func(p struct{ address, label string }) bool {
		return p.address == trimmed
	})
	isExternal := server.external || server.synced || isPreset

	u.servers = slices.Delete(u.servers, idx, idx+1)
	if u.editingServer == server {
		u.editingServer = nil
		u.serverName.SetText("")
		u.serverInput.SetText("")
	}
	if isPreset && !slices.Contains(u.hiddenPresets, trimmed) {
		u.hiddenPresets = append(u.hiddenPresets, trimmed)
	}
	if isExternal && !slices.Contains(u.hiddenServers, trimmed) {
		u.hiddenServers = append(u.hiddenServers, trimmed)
	}

	if wasActive {
		next := ""
		if len(u.servers) > 0 {
			next = u.servers[min(idx, len(u.servers)-1)].address
		}
		if wasSignedIn {
			u.signOutSession()
		}
		u.server = next
		if next != "" {
			u.account.SetText(u.saved[next].Account)
		} else {
			u.account.SetText("")
		}
		u.remember.Value, u.manualLogin = u.canContinueSaved(), false
		u.registering = false
	}

	if err := u.save(u.settings()); err != nil {
		return err
	}

	u.confirmRemove = ""
	u.serverError = ""

	if u.rosterVisible {
		if len(u.servers) > 0 {
			u.pendingFocus = &u.servers[min(idx, len(u.servers)-1)].button
		} else {
			u.pendingFocus = &u.serverAdd
		}
	} else {
		u.pendingFocus = &u.play
	}

	if wasActive && wasSignedIn {
		u.status = "Removed " + trimmed + " and signed out."
	} else {
		u.status = "Removed " + trimmed + "."
	}
	return nil
}

func (u *launcherUI) signOutSession() {
	if u.session != nil {
		u.invalidateSelectedServerStatus()
	}
	u.session, u.sessionTunnel, u.identity = nil, nil, launcherSettings{}
	u.signedInAt = time.Time{}
	u.consentOpen, u.consentLaunch = false, false
	u.noIntegrityOpen = false
	u.confirmRemove = ""
	u.page, u.activity = "Connection", ""
	u.password.SetText("")
	u.confirm.SetText("")
	u.invite.SetText("")
	u.list.Position = layout.Position{}
}

func (s *launcherServer) stopProbe() {
	if s.cancelProbe != nil {
		s.cancelProbe()
		s.cancelProbe = nil
	}
}

func (u *launcherUI) automaticallyChecks(server *launcherServer) bool {
	return server.address == u.server || server.savedAddress || server.synced
}

func (u *launcherUI) stopUnsavedServerProbes() {
	for _, server := range u.servers {
		if !u.automaticallyChecks(server) {
			server.stopProbe()
		}
	}
}

const (
	serverStatusInterval      = 60 * time.Second
	serverStatusLifetime      = 2 * serverStatusInterval
	runningGameStatusInterval = 5 * time.Second
)

func (u *launcherUI) invalidateSelectedServerStatus() {
	if server := u.findServer(u.server); server != nil {
		server.stopProbe()
		server.checkedAt, server.status, server.viaTunnel = time.Time{}, launcherServerStatus{}, false
	}
}

func (u *launcherUI) refreshVisibleServerStatus(gtx layout.Context) {
	if u.windowMode == app.Minimized {
		return
	}
	if !(u.gameRunning || u.page == "Connection") {
		return
	}
	u.refreshServers(false)
	interval := serverStatusInterval
	if u.gameRunning {
		interval = runningGameStatusInterval
	}
	gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(interval)})
}

func (u *launcherUI) refreshServers(force bool) {
	type target struct {
		ctx       context.Context
		server    *launcherServer
		address   string // the server's address now: Edit can change it while the probe runs
		lobby     string
		viaTunnel bool
	}
	var targets []target
	for _, server := range u.servers {
		if server.cancelProbe != nil || !force && !u.automaticallyChecks(server) {
			continue
		}
		interval := serverStatusInterval
		if u.gameRunning && server.address == u.server {
			interval = runningGameStatusInterval
		}
		if !force && time.Since(server.checkedAt) < interval {
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		server.cancelProbe = cancel
		t := target{ctx: ctx, server: server, address: server.address}
		if server.address == u.server && u.session != nil {
			if u.sessionTunnel == nil || u.sessionTunnel.Alive() {
				t.lobby = u.session.Welcome.Lobby
				t.viaTunnel = u.sessionTunnel != nil
			}
		}
		targets = append(targets, t)
	}
	workers := min(6, len(targets))
	for worker := range workers {
		go func() {
			for i := worker; i < len(targets); i += workers {
				t := targets[i]
				if t.ctx.Err() != nil {
					continue
				}
				query, done := context.WithTimeout(t.ctx, 4*time.Second)
				status := probeLauncherServer(query, t.address, t.lobby)
				checkedAt := time.Now()
				done()
				if t.ctx.Err() != nil {
					continue
				}
				u.post(func() {
					if t.ctx.Err() == nil {
						t.server.stopProbe()
						t.server.status, t.server.checkedAt, t.server.viaTunnel = status, checkedAt, t.viaTunnel
					}
				})
			}
		}()
	}
}

func (u *launcherUI) dismissServerControls() {
	u.addingServer = false
	u.editingServer = nil
	u.confirmRemove = ""
	u.serverName.SetText("")
	u.stopUnsavedServerProbes()
	u.serverError = ""
	u.serverInput.SetText("")
	if u.rosterVisible {
		u.pendingFocus = &u.serverAdd
		if server := u.findServer(u.server); server != nil {
			u.pendingFocus = &server.button
		}
	} else {
		u.pendingFocus = &u.play
	}
}

func (u *launcherUI) chooseServer(value string) {
	if err := u.selectServer(value); err != nil {
		u.serverError = err.Error()
		return
	}
	u.dismissServerControls()
	u.refreshServers(false)
}

func (u *launcherUI) serverKeys(gtx layout.Context) {
	if u.busy {
		return
	}
	if u.consentOpen {
		for {
			ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
			if !ok {
				return
			}
			if k, ok := ev.(key.Event); ok && k.State == key.Press && k.Name == key.NameEscape {
				u.declineIntegrityConsent()
				gtx.Execute(op.InvalidateCmd{})
			}
		}
	}
	if u.authModalOpen {
		for {
			ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
			if !ok {
				return
			}
			if k, ok := ev.(key.Event); ok && k.State == key.Press && k.Name == key.NameEscape {
				u.closeAuth()
				gtx.Execute(op.InvalidateCmd{})
			}
		}
	}
	if u.noIntegrityOpen {
		for {
			ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
			if !ok {
				return
			}
			if k, ok := ev.(key.Event); ok && k.State == key.Press && k.Name == key.NameEscape {
				u.closeNoIntegrityWarning()
				gtx.Execute(op.InvalidateCmd{})
			}
		}
	}
	var filters []event.Filter
	if u.addingServer || u.editingServer != nil || u.confirmRemove != "" {
		filters = append(filters, key.Filter{Name: key.NameEscape})
	}
	rosterFocus := -1
	if u.rosterVisible && !u.addingServer && u.editingServer == nil {
		for i, server := range u.servers {
			if gtx.Focused(&server.button) {
				rosterFocus = i
				filters = append(filters,
					key.Filter{Focus: &server.button, Name: key.NameUpArrow},
					key.Filter{Focus: &server.button, Name: key.NameDownArrow},
					key.Filter{Focus: &server.button, Name: key.NameDeleteForward})
				break
			}
		}
	}
	if len(filters) == 0 {
		u.deleteKeyHeld = false
		return
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			return
		}
		k, ok := ev.(key.Event)
		if !ok {
			continue
		}
		if k.Name == key.NameDeleteForward && k.State == key.Release {
			u.deleteKeyHeld = false
			continue
		}
		if k.State != key.Press {
			continue
		}
		switch k.Name {
		case key.NameEscape:
			if u.confirmRemove != "" {
				u.confirmRemove = ""
			} else {
				u.dismissServerControls()
			}
		case key.NameDeleteForward:
			if u.deleteKeyHeld {
				continue // ignore OS key-repeat while Delete is held down
			}
			u.deleteKeyHeld = true
			if rosterFocus >= 0 && rosterFocus < len(u.servers) {
				target := u.servers[rosterFocus]
				if u.confirmRemove == target.address {
					if err := u.removeServer(target.address); err != nil {
						u.serverError = err.Error()
					}
				} else {
					u.confirmRemove = target.address
					u.serverError = ""
				}
			}
		case key.NameUpArrow, key.NameDownArrow:
			u.confirmRemove = ""
			step := 1
			if k.Name == key.NameUpArrow {
				step = -1
			}
			if rosterFocus >= 0 && len(u.servers) > 0 {
				rosterFocus = min(len(u.servers)-1, max(0, rosterFocus+step))
				u.revealServerRow(rosterFocus)
				u.pendingFocus = &u.servers[rosterFocus].button
			}
		}
		gtx.Execute(op.InvalidateCmd{})
	}
}

func (u *launcherUI) revealServerRow(index int) {
	p := u.serverMenuList.Position
	last := p.First + max(1, p.Count) - 1
	if index < p.First || (index == p.First && p.Offset > 0) || index > last || (index == last && p.OffsetLast < 0) {
		u.serverMenuList.ScrollTo(index)
	}
}

func (u *launcherUI) serverAddButton() layout.Widget {
	return u.compactSecondary(&u.serverAdd, "Add", !u.addingServer && u.editingServer == nil, u.beginAddServer)
}

func (u *launcherUI) beginAddServer() {
	u.addingServer, u.serverError, u.confirmRemove = true, "", ""
	u.editingServer = nil
	u.serverInput.SetText("")
	u.stopUnsavedServerProbes()
	u.pendingFocus = &u.serverInput
}

// beginEditServer opens the form that renames the selected server and changes its address.
func (u *launcherUI) beginEditServer() {
	server := u.findServer(u.server)
	if server == nil {
		u.serverError = "Select a server to edit"
		return
	}
	u.addingServer, u.confirmRemove, u.serverError = false, "", ""
	u.editingServer = server
	u.serverName.SetText(server.label)
	u.serverInput.SetText(server.address)
	u.pendingFocus = &u.serverName
}

func (u *launcherUI) serverEditRows() []layout.Widget {
	return []layout.Widget{
		u.input(&u.serverName, "Name", "Optional"),
		u.input(&u.serverInput, "Address", "host[:port]"),
		u.actionPair(u.button(&u.serverSave, "Save", true, u.saveServerEdit),
			u.secondary(&u.serverCancel, "Cancel", true, u.dismissServerControls)),
	}
}

func (u *launcherUI) saveServerEdit() {
	if err := u.editServer(u.editingServer, u.serverName.Text(), u.serverInput.Text()); err != nil {
		u.serverError = err.Error()
		return
	}
	u.dismissServerControls()
	u.refreshServers(false)
}

// editServer gives a server of the list a name ("" for its preset name or its address) and an address. A preset moved to
// another address becomes the player's own server, and the preset stays out of the list; the selected server moved signs
// out, as a switch of servers does.
func (u *launcherUI) editServer(server *launcherServer, name, value string) error {
	if u.busy {
		return errors.New("wait for the current operation before editing servers")
	}
	if server == nil || !slices.Contains(u.servers, server) {
		return errors.New("the server is no longer in the list")
	}
	address, err := launcherAddress(strings.TrimSpace(value))
	if err != nil {
		return err
	}
	if other := u.findServer(address); other != nil && other != server {
		return fmt.Errorf("%s is already in the list", address)
	}
	old := server.address
	name = sanitizeServerLabel(name)
	if name == "" && address == old {
		name = server.given
		if name == "" {
			name = presetLabel(server)
		}
	}
	// Snapshot and save settings BEFORE mutating in-memory UI/session state so a disk save error leaves state intact.
	origAddress, origLabel, origSaved := server.address, server.label, server.savedAddress
	origPreset, origExternal, origSynced, origGiven := server.preset, server.external, server.synced, server.given
	origHiddenPresets := slices.Clone(u.hiddenPresets)
	origHiddenServers := slices.Clone(u.hiddenServers)
	origServer := u.server
	if address != old {
		if server.preset && !slices.Contains(u.hiddenPresets, old) {
			u.hiddenPresets = append(u.hiddenPresets, old)
		}
		if (server.external || server.synced) && !slices.Contains(u.hiddenServers, old) {
			u.hiddenServers = append(u.hiddenServers, old)
		}
		server.preset, server.external, server.synced, server.given = false, false, false, ""
		server.address = address
		if old == u.server {
			u.server = address
		}
	}
	server.label, server.savedAddress = name, true
	cfg := u.settings()
	if old == origServer && address != old {
		cfg.Server = address
		cfg.Account = u.saved[address].Account
	}
	if err := u.save(cfg); err != nil {
		server.address, server.label, server.savedAddress = origAddress, origLabel, origSaved
		server.preset, server.external, server.synced, server.given = origPreset, origExternal, origSynced, origGiven
		u.hiddenPresets, u.hiddenServers, u.server = origHiddenPresets, origHiddenServers, origServer
		return err
	}
	if address != old {
		server.stopProbe()
		server.status, server.checkedAt, server.viaTunnel = launcherServerStatus{}, time.Time{}, false
	}
	if old == origServer && address != old {
		u.signOutSession()
		u.account.SetText(u.saved[address].Account)
		u.remember.Value, u.manualLogin = u.canContinueSaved(), false
	}
	return nil
}

// pressDelete arms removal for the selected server (unified with keyboard Delete confirmation).
func (u *launcherUI) pressDelete() {
	server := u.findServer(u.server)
	if server == nil {
		u.serverError = "Select a server to remove"
		return
	}
	if u.confirmRemove == server.address {
		if err := u.removeServer(server.address); err != nil {
			u.serverError = err.Error()
		}
		return
	}
	u.confirmRemove, u.serverError = server.address, ""
	u.pendingFocus = &u.confirmRemoveBtn
}

func (u *launcherUI) removePromptText(address string) string {
	name := address
	if s := u.findServer(address); s != nil {
		name = serverDisplayName(s)
	}
	hasLogin := u.saved[address].Account != ""
	hasConsent := false
	if u.consents != nil {
		_, hasConsent = u.consents.get(address)
	}
	switch {
	case hasLogin && hasConsent:
		return "Remove " + name + ", its saved login, and integrity consent?"
	case hasLogin:
		return "Remove " + name + " and its saved login?"
	case hasConsent:
		return "Remove " + name + " and its saved integrity consent?"
	default:
		return "Remove " + name + "?"
	}
}

func (u *launcherUI) removeConfirmBar(gtx layout.Context) layout.Dimensions {
	addr := u.confirmRemove
	if addr == "" {
		return layout.Dimensions{}
	}
	confirmBtn := func(gtx layout.Context) layout.Dimensions {
		if u.busy {
			gtx = gtx.Disabled()
		} else if u.confirmRemoveBtn.Clicked(gtx) {
			if err := u.removeServer(addr); err != nil {
				u.serverError = err.Error()
			}
			gtx.Execute(op.InvalidateCmd{})
		}
		b := material.Button(u.theme, &u.confirmRemoveBtn, "Remove")
		b.Background, b.Color = launcherColor(launcherDanger), launcherColor(launcherInk)
		if u.confirmRemoveBtn.Hovered() {
			b.Background = launcherColor(launcherDangerHover)
		}
		b.CornerRadius, b.TextSize = 8, 12
		b.Inset = layout.Inset{Top: 6, Bottom: 6, Left: 10, Right: 10}
		if gtx.Focused(&u.confirmRemoveBtn) {
			border := widget.Border{Color: launcherColor(launcherInk), Width: 1, CornerRadius: 8}
			return border.Layout(gtx, b.Layout)
		}
		return b.Layout(gtx)
	}
	cancelBtn := u.compactSecondary(&u.cancelRemoveBtn, "Cancel", true, func() {
		u.confirmRemove = ""
		if s := u.findServer(addr); s != nil {
			u.pendingFocus = &s.button
		}
	})
	return launcherBorderedCard(gtx, 10, 0x291c1d, launcherDanger, false, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(u.label(12, u.removePromptText(addr), launcherInk)),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(confirmBtn),
					layout.Rigid(layout.Spacer{Width: 8}.Layout),
					layout.Rigid(cancelBtn),
				)
			}),
		)
	})
}

func (u *launcherUI) serverAddRows() []layout.Widget {
	return []layout.Widget{
		u.input(&u.serverInput, "Address", "host[:port]"),
		u.actionPair(u.button(&u.serverSave, "Add", true, func() { u.chooseServer(u.serverInput.Text()) }),
			u.secondary(&u.serverCancel, "Cancel", true, u.dismissServerControls)),
	}
}

func (u *launcherUI) serverRosterCard(gtx layout.Context) layout.Dimensions {
	return launcherBorderedCard(gtx, 16, launcherPanel, launcherCardBorder, false, u.serverRoster)
}

func (u *launcherUI) serverRoster(gtx layout.Context) layout.Dimensions {
	if u.addingServer {
		rows := append([]layout.Widget{u.headline(16, "Add server")}, u.serverAddRows()...)
		if u.serverError != "" {
			rows = append(rows, u.label(13, u.serverError, launcherMuted))
		}
		return launcherStack(gtx, rows...)
	}
	if u.editingServer != nil {
		rows := append([]layout.Widget{u.headline(16, "Edit server")}, u.serverEditRows()...)
		if u.serverError != "" {
			rows = append(rows, u.label(13, u.serverError, launcherMuted))
		}
		return launcherStack(gtx, rows...)
	}

	heading := func(gtx layout.Context) layout.Dimensions {
		title := material.Label(u.theme, 16, "Servers")
		title.Color = launcherColor(launcherInk)
		title.Font.Weight = font.SemiBold
		title.MaxLines = 1
		var actionChildren []layout.FlexChild
		actionChildren = append(actionChildren, layout.Rigid(u.compactSecondary(&u.serverRefresh, "Refresh", true, func() { u.refreshServers(true); u.syncFeed(true, true) })))
		if len(u.servers) > 0 {
			actionChildren = append(actionChildren,
				layout.Rigid(layout.Spacer{Width: 6}.Layout),
				layout.Rigid(u.compactSecondary(&u.serverEdit, "Edit", u.server != "", u.beginEditServer)),
				layout.Rigid(layout.Spacer{Width: 6}.Layout),
				layout.Rigid(u.compactSecondary(&u.serverDelete, "Remove", u.server != "", u.pressDelete)),
			)
		}
		actionChildren = append(actionChildren,
			layout.Rigid(layout.Spacer{Width: 6}.Layout),
			layout.Rigid(u.serverAddButton()),
		)
		actions := func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, actionChildren...)
		}
		if gtx.Constraints.Max.X < gtx.Dp(330) {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(title.Layout),
				layout.Rigid(layout.Spacer{Height: 8}.Layout),
				layout.Rigid(actions))
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, title.Layout),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Rigid(actions))
	}

	sbWidth := material.List(u.theme, &u.serverMenuList).ScrollbarStyle.Width()
	header := launcherInset(layout.Inset{Left: 12, Right: 12 + sbWidth}, func(gtx layout.Context) layout.Dimensions {
		return u.serverTableColumns(gtx, u.label(12, "Server", launcherMuted), "Ping", "Online", 68, 52)
	})
	if u.wide && u.page == "Connection" && u.playSplitFits {
		children := []layout.FlexChild{layout.Rigid(heading)}
		if u.confirmRemove != "" {
			children = append(children, layout.Rigid(layout.Spacer{Height: 8}.Layout), layout.Rigid(u.removeConfirmBar))
		}
		if len(u.servers) > 0 {
			children = append(children,
				layout.Rigid(layout.Spacer{Height: 10}.Layout),
				layout.Rigid(header),
				layout.Rigid(layout.Spacer{Height: 6}.Layout),
				layout.Flexed(1, u.serverOptions),
			)
		} else {
			children = append(children, layout.Rigid(layout.Spacer{Height: 10}.Layout), layout.Rigid(u.serverOptions))
		}
		if u.serverError != "" {
			children = append(children, layout.Rigid(launcherInset(layout.Inset{Top: 6}, u.label(13, u.serverError, launcherMuted))))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	}
	rows := []layout.Widget{heading}
	if u.confirmRemove != "" {
		rows = append(rows, u.removeConfirmBar)
	}
	if len(u.servers) > 0 {
		rows = append(rows, header)
	}
	rows = append(rows, u.serverOptions)
	if u.serverError != "" {
		rows = append(rows, u.label(13, u.serverError, launcherMuted))
	}
	return launcherStack(gtx, rows...)
}

func (u *launcherUI) selectedServerRows() []layout.Widget {
	if u.server == "" {
		if len(u.servers) == 0 {
			return []layout.Widget{u.headline(26, "Add a server")}
		}
		return []layout.Widget{u.headline(26, "Select a server")}
	}
	name := u.server
	endpoint := u.server
	named := false
	server := u.findServer(u.server)
	if server != nil && server.label != "" {
		var region string
		name, region, _ = strings.Cut(server.label, " (")
		if region != "" {
			endpoint = strings.TrimSuffix(region, ")") + "  ·  " + endpoint
		}
		named = name != endpoint
	}
	headSize := unit.Sp(26)
	if named {
		headSize = 30
	}
	rows := []layout.Widget{u.headline(headSize, name)}
	if named {
		rows = append(rows, u.label(13, endpoint, launcherMuted))
	}
	if server == nil {
		return rows
	}
	status, dot := server.displayStatus()
	return append(rows, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				size := gtx.Dp(6)
				paint.FillShape(gtx.Ops, launcherColor(dot), clip.Ellipse(image.Rect(0, 0, size, size)).Op(gtx.Ops))
				return layout.Dimensions{Size: image.Pt(size, size)}
			}),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Flexed(1, u.label(13, status, launcherMuted)))
	})
}

func (u *launcherUI) serverTableColumns(gtx layout.Context, name layout.Widget, ping, players string, pingWidth, playersWidth unit.Dp) layout.Dimensions {
	cell := func(width unit.Dp, value string) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(width))
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			label := material.Label(u.theme, 13, value)
			label.MaxLines, label.Truncator = 1, "…"
			label.Color, label.Alignment = launcherColor(launcherMuted), text.End
			return label.Layout(gtx)
		}
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Flexed(1, name),
		layout.Rigid(cell(pingWidth, ping)), layout.Rigid(cell(playersWidth, players)))
}

func (u *launcherUI) serverOptions(gtx layout.Context) layout.Dimensions {
	if len(u.servers) == 0 {
		return launcherInset(layout.Inset{Top: 8, Bottom: 8, Left: 4, Right: 4},
			u.label(13, "No saved servers.", launcherMuted))(gtx)
	}
	list := material.List(u.theme, &u.serverMenuList)
	if !u.wide || u.page != "Connection" || !u.playSplitFits {
		gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(228))
	}
	gtx.Constraints.Min.Y = 0
	return list.Layout(gtx, len(u.servers), func(gtx layout.Context, i int) layout.Dimensions {
		s := u.servers[i]
		return layout.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return u.serverRosterRow(gtx, s)
		})
	})
}

func serverDisplayName(server *launcherServer) string {
	if server == nil {
		return ""
	}
	if server.label != "" {
		return server.label
	}
	return server.address
}

func (u *launcherUI) serverRosterRow(gtx layout.Context, server *launcherServer) layout.Dimensions {
	if !u.busy && server.button.Clicked(gtx) {
		u.chooseServer(server.address)
		gtx.Execute(op.InvalidateCmd{})
	}
	selected := server.address == u.server
	armed := u.confirmRemove == server.address
	focused := gtx.Focused(&server.button)
	bg := uint32(launcherSurface)
	if selected || server.button.Hovered() || armed {
		bg = launcherHover
	}
	border := widget.Border{Color: launcherColor(launcherLine), Width: 0, CornerRadius: 8}
	if armed {
		border.Color, border.Width = launcherColor(launcherDanger), 1
	} else if focused {
		border.Color, border.Width = launcherColor(launcherInk), 1
	}
	return border.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		dims := launcherCard(gtx, 0, bg, func(gtx layout.Context) layout.Dimensions {
			if u.busy {
				gtx = gtx.Disabled()
			}
			return server.button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				semantic.Button.Add(gtx.Ops)
				semantic.SelectedOp(selected).Add(gtx.Ops)
				return launcherInset(layout.Inset{Top: 9, Bottom: 9, Left: 12, Right: 12}, func(gtx layout.Context) layout.Dimensions {
					title := material.Label(u.theme, 13, serverDisplayName(server))
					title.MaxLines, title.Truncator = 1, "…"
					ping, players := serverReadouts(server)
					return u.serverTableColumns(gtx, title.Layout, ping, players, 68, 52)
				})(gtx)
			})
		})
		if selected {
			y := (dims.Size.Y - gtx.Dp(16)) / 2
			paint.FillShape(gtx.Ops, launcherColor(launcherAccent), clip.Rect(image.Rect(gtx.Dp(4), y, gtx.Dp(7), y+gtx.Dp(16))).Op())
		}
		return dims
	})
}

func serverReadouts(server *launcherServer) (string, string) {
	if server.statusFresh() && server.status.Online {
		players := "—"
		if server.status.HasPlayers {
			players = fmt.Sprint(server.status.Players)
		}
		return server.latencyText(), players
	}
	status, _ := server.displayStatus()
	return status, "—"
}

func (s *launcherServer) statusFresh() bool {
	return !s.checkedAt.IsZero() && time.Since(s.checkedAt) < serverStatusLifetime
}

func (s *launcherServer) displayStatus() (string, uint32) {
	if !s.statusFresh() {
		if s.cancelProbe != nil {
			return "Checking…", launcherMuted
		}
		return "Unknown", launcherMuted
	}
	switch {
	case s.status.Unavailable:
		return "Stats via SSH", launcherMuted
	case s.status.NoStatus:
		return "No status", launcherMuted
	case !s.status.Online:
		return "Offline", launcherMuted
	default:
		status := s.latencyText() + " lobby · players unknown"
		if s.status.HasPlayers {
			status = fmt.Sprintf("%s lobby · %d online", s.latencyText(), s.status.Players)
		}
		if s.viaTunnel {
			status += " · SSH"
		}
		return status, 0x9aca9e
	}
}

func (s *launcherServer) latencyText() string {
	if ms := s.status.Latency.Milliseconds(); ms > 0 {
		return fmt.Sprintf("%d ms", ms)
	}
	return "<1 ms"
}
