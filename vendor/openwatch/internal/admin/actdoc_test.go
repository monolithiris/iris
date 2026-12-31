// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package admin

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func twoActs() *Server {
	s := NewServer(Config{})
	s.HandleAudited("light.set", func(map[string]string) (any, error) { return "set", nil }, "on")
	s.Handle("light", func(map[string]string) (any, error) { return "off", nil })
	return s
}

func TestActsAreListedWithTheirDescriptions(t *testing.T) {
	s := twoActs()
	list := func() string {
		raw, err := json.Marshal(s.Acts())
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	if got := list(); got != `[{"name":"light","about":"","audited":false,"args":[]},{"name":"light.set","about":"","audited":true,"args":[]}]` {
		t.Errorf("before the descriptions: %s", got)
	}
	s.Describe([]ActDoc{ // each says the wrong thing of whether it is audited
		{Name: "light.set", About: "switch it", Args: []ArgDoc{{Name: "on", About: "true or false"}}},
		{Name: "light", About: "whether it is on", Audited: true},
	})
	if got := list(); got != `[{"name":"light","about":"whether it is on","audited":false,"args":[]},`+
		`{"name":"light.set","about":"switch it","audited":true,"args":[{"name":"on","optional":false,"about":"true or false"}]}]` {
		t.Errorf("after the descriptions: %s", got)
	}
}

func TestDescribeStopsAtAMistakeInItsTable(t *testing.T) {
	light, set := ActDoc{Name: "light", About: "a"}, ActDoc{Name: "light.set", About: "b"}
	for what, c := range map[string]struct {
		docs  []ActDoc
		names []string
	}{
		"an act that is not registered": {[]ActDoc{light, set, {Name: "lamp", About: "c"}}, []string{"lamp"}},
		"an act twice":                  {[]ActDoc{light, set, light}, []string{"light"}},
		"an act without a text":         {[]ActDoc{light, {Name: "light.set"}}, []string{"light.set"}},
		"an act left out":               {[]ActDoc{light}, []string{"light.set"}},
		"both left out":                 {nil, []string{"light, light.set"}},
	} {
		said := func() (said string) {
			defer func() { said = fmt.Sprint(recover()) }()
			twoActs().Describe(c.docs)
			return ""
		}()
		for _, name := range c.names {
			if !strings.Contains(said, name) {
				t.Errorf("%s: the panic %q does not name %s", what, said, name)
			}
		}
	}
}
