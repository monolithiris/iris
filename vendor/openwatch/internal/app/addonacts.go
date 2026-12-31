// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"path/filepath"

	"openwatch/internal/addons"
	"openwatch/internal/admin"
	"openwatch/internal/casc"
	"openwatch/internal/logx"
	"openwatch/internal/paths"
)

// addonValues are the values an add-on's args may name with a placeholder: {game}, the read-only install folder the
// server reads (the one that holds data/casc, found from the game client executable it was given), and {data}, the
// folder of the data files the server ships. {gamedata} is where an add-on reads what it needs of the game: the install
// folder when the server has one, so it equals {game} there; with no install, or with --pack (the server reads that pack
// alone), the launcher fills it per add-on from the data pack's folder for that add-on, when one is there
// (addons.Config.PackAddons, PackAlone), and with neither an install nor a folder an add-on that names it does not
// start. A value that cannot be found stays out, and an add-on that names it does not start (its log line says so).
func addonValues(game string, p paths.Paths) map[string]string {
	values := map[string]string{}
	if root, err := casc.GameRoot(game); err == nil {
		values["game"] = root
		values["gamedata"] = root
	}
	if dir, err := filepath.Abs(p.Data); err == nil {
		values["data"] = dir
	}
	return values
}

// AddonConfig is the add-on launcher's configuration for pure server add-ons and data-pack builder hooks.
func AddonConfig(game string, p paths.Paths, adminFile string, log logx.Logger) addons.Config {
	values := addonValues(game, p)
	return addons.Config{
		Dir:       p.Addons,
		File:      p.AddonsFile,
		AdminFile: adminFile,
		Values:    values,
		Log:       log,
		Install:   values["game"],
	}
}

// registerAddonActs registers the acts of the add-on launcher: which server add-ons are installed, enabled and running,
// and turning one on or off. The launcher keeps the enabled ones in addons.json and starts or stops the process at once;
// it knows no add-on by name.
func (srv *Server) registerAddonActs(a *admin.Server) {
	a.Handle("addons", func(map[string]string) (any, error) { return srv.addons.List(), nil })
	a.HandleAudited("addon.on", func(args map[string]string) (any, error) { return srv.addons.On(args["name"]) }, "name")
	a.HandleAudited("addon.off", func(args map[string]string) (any, error) { return srv.addons.Off(args["name"]) }, "name")
}
