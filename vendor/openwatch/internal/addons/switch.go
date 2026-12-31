// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package addons

import "fmt"

// Enable adds an add-on to addons.json without starting it.
func (l *Launcher) Enable(name string) (string, error) {
	if _, err := l.accept(name); err != nil {
		return "", err
	}
	list, err := l.readEnabled()
	if err != nil {
		return "", err
	}
	if isEnabled(list, name) {
		return name + " is enabled already.", nil
	}
	if err := l.setEnabled(name, true); err != nil {
		return "", err
	}
	return name + " is enabled: it starts with the server.", nil
}

// Disable takes an add-on out of addons.json without stopping it.
func (l *Launcher) Disable(name string) (string, error) {
	if err := checkName(name); err != nil {
		return "", err
	}
	list, err := l.readEnabled()
	if err != nil {
		return "", err
	}
	if !isEnabled(list, name) {
		return "", fmt.Errorf("the add-on %s is not enabled", name)
	}
	if err := l.setEnabled(name, false); err != nil {
		return "", err
	}
	return name + " is disabled. A server that runs now keeps the program until it stops.", nil
}

// On starts an add-on in this server and keeps it in addons.json.
func (l *Launcher) On(name string) (string, error) {
	if _, err := l.accept(name); err != nil {
		return "", err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	list, err := l.readEnabled()
	if err != nil {
		return "", err
	}
	entry, was := Entry{Name: name}, l.programs[name].running()
	for _, e := range list {
		if e.Name == name {
			entry = e
		}
	}
	if err := l.startLocked(entry); err != nil {
		return "", fmt.Errorf("%s is not started: %w", name, err)
	}
	if err := l.setEnabledLocked(name, true); err != nil {
		if !was {
			l.programs[name].stop()
			return "", fmt.Errorf("%s is stopped again: %w", name, err)
		}
		return "", err
	}
	if was {
		return name + " runs already and starts with the server.", nil
	}
	return name + " is started and starts with the server from now on.", nil
}

// Off takes an add-on out of addons.json and stops its program.
func (l *Launcher) Off(name string) (string, error) {
	if err := checkName(name); err != nil {
		return "", err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	list, err := l.readEnabled()
	if err != nil {
		return "", err
	}
	running := l.programs[name].running()
	if !running && !isEnabled(list, name) {
		return "", fmt.Errorf("the add-on %s is neither enabled nor running", name)
	}
	if err := l.setEnabledLocked(name, false); err != nil {
		return "", err
	}
	if !running {
		return name + " is disabled. It was not running.", nil
	}
	l.programs[name].stop()
	return name + " is disabled and stopped.", nil
}
