// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"encoding/json"
	"fmt"

	"openwatch/data"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/world"
)

// The fillers' per-hero play is data (data/bot_heroes.json, embedded as data.BotHeroes): which part a hero plays when it is not its
// role's usual one, whether it closes into a swing's reach, how far its ultimate is answered, how it presses to hurt a target and its
// tactics. The code below reads it into the tables the bots run (heroTactics, botClasses, meleeHeroes, ultReach, heroAttacks); no
// code names a hero.

// attackStyle is how a hero presses to hurt a target (attackButtons).
type attackStyle int

const (
	attackFire        attackStyle = iota // its primary fire
	attackMeleeShield                    // the swing within its reach, its shield until then
	attackMelee                          // the swing within its reach, nothing until then
	attackScoped                         // through the scope: held up, with a shot when it has steadied
	attackBow                            // drawn, then let go
	attackSecondary                      // its secondary fire (a primary that heals)
	attackTouch                          // its primary fire beside the target (npcattack.go)
)

var (
	heroTactics map[string][]tactic
	botClasses  map[string]botClass
	meleeHeroes map[string]bool
	ultReach    map[string]float64
	heroAttacks map[string]attackStyle
	// heroGraphButtons are the buttons a hero's own AI graphs press (botgraphaction.go).
	heroGraphButtons map[string]int
	heroGraphVars    map[string]map[int]int // graphVarStands
	heroGraphFaces   map[string]bool        // graphFace
)

func init() {
	if err := loadBotHeroes(data.BotHeroes); err != nil {
		panic("match: data/bot_heroes.json: " + err.Error())
	}
}

type botHeroFile struct {
	Heroes map[string]struct {
		Class    string          `json:"class"`
		Melee    bool            `json:"melee"`
		UltReach float64         `json:"ultReach"`
		Attack   string          `json:"attack"`
		Graph    []string        `json:"graph"`
		Tactics  []botTacticFile `json:"tactics"`
		Move     *botMoveFile    `json:"move"`
		Vars     map[int]int     `json:"graphVars"`
		Faces    bool            `json:"graphFaces"`
	} `json:"heroes"`
}

type botTacticFile struct {
	Heal      string             `json:"heal"`
	Name      string             `json:"name"`
	Button    string             `json:"button"`
	Every     float64            `json:"every"`
	Hold      int                `json:"hold"`
	Level     int                `json:"level"`
	Ult       bool               `json:"ult"`
	Answer    bool               `json:"answer"`
	When      json.RawMessage    `json:"when"`
	Aim       string             `json:"aim"`
	ThenLevel int                `json:"thenLevel"`
	Then      []botComboStepFile `json:"then"`
	Steer     *struct {
		Press  string  `json:"press"`
		Within float64 `json:"within"`
		Most   float64 `json:"most"`
	} `json:"steer"`
}

type botComboStepFile struct {
	Name   string  `json:"name"`
	Button string  `json:"button"`
	After  int     `json:"after"`
	Hold   int     `json:"hold"`
	Within float64 `json:"within"`
}

var botButtons = map[string]int{
	"fire": commands.Fire, "secondary": commands.Secondary, "ability1": abilityOne, "ability2": abilityTwo,
	"ultimate": ultimateButton, "melee": meleeButton, "interact": useButton, "crouch": commands.Crouch,
}

// buttonNames are the ability buttons by their name in the file.
var buttonNames = map[int]string{commands.Secondary: "secondary", abilityOne: "ability1", abilityTwo: "ability2", ultimateButton: "ultimate"}

var botClassNames = map[string]botClass{"mid": classMid, "front": classFront, "back": classBack, "flank": classFlank}

var botAttackNames = map[string]attackStyle{
	"": attackFire, "fire": attackFire, "meleeShield": attackMeleeShield, "melee": attackMelee, "scoped": attackScoped,
	"bow": attackBow, "secondary": attackSecondary, "touch": attackTouch,
}

func loadBotHeroes(raw []byte) error {
	var f botHeroFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return err
	}
	tactics, classes, melee, reach, attacks := map[string][]tactic{}, map[string]botClass{}, map[string]bool{}, map[string]float64{}, map[string]attackStyle{}
	graphs, moves, vars := map[string]int{}, map[string]*botMove{}, map[string]map[int]int{}
	faces := map[string]bool{}
	for hero, h := range f.Heroes {
		if h.Class != "" {
			c, ok := botClassNames[h.Class]
			if !ok {
				return fmt.Errorf("%s: class %q", hero, h.Class)
			}
			classes[hero] = c
		}
		if h.Melee {
			melee[hero] = true
		}
		if h.UltReach > 0 {
			reach[hero] = h.UltReach
		}
		a, ok := botAttackNames[h.Attack]
		if !ok {
			return fmt.Errorf("%s: attack %q", hero, h.Attack)
		}
		if a != attackFire {
			attacks[hero] = a
		}
		for _, name := range h.Graph {
			b, ok := botButtons[name]
			if !ok || buttonNames[b] == "" {
				return fmt.Errorf("%s: graph button %q", hero, name)
			}
			graphs[hero] |= b
		}
		if len(h.Vars) > 0 {
			vars[hero] = h.Vars
		}
		faces[hero] = h.Faces
		if h.Move != nil {
			mv, err := h.Move.move()
			if err != nil {
				return fmt.Errorf("%s: %v", hero, err)
			}
			moves[hero] = mv
		}
		for _, tf := range h.Tactics {
			t, err := tf.tactic()
			if err != nil {
				return fmt.Errorf("%s: %v", hero, err)
			}
			tactics[hero] = append(tactics[hero], t)
		}
	}
	heroTactics, botClasses, meleeHeroes, ultReach, heroAttacks = tactics, classes, melee, reach, attacks
	heroGraphButtons, heroMoves, heroGraphVars, heroGraphFaces = graphs, moves, vars, faces
	return nil
}

func (tf botTacticFile) tactic() (tactic, error) {
	if tf.Heal != "" {
		b, ok := botButtons[tf.Heal]
		if !ok {
			return tactic{}, fmt.Errorf("heal button %q", tf.Heal)
		}
		return heal(b), nil
	}
	b, ok := botButtons[tf.Button]
	if !ok {
		return tactic{}, fmt.Errorf("%s: button %q", tf.Name, tf.Button)
	}
	when, err := botCondition(tf.When)
	if err != nil {
		return tactic{}, fmt.Errorf("%s: %v", tf.Name, err)
	}
	t := tactic{name: tf.Name, button: b, every: tf.Every, hold: tf.Hold, level: tf.Level, ult: tf.Ult, answer: tf.Answer, when: when,
		thenLevel: tf.ThenLevel}
	switch tf.Aim {
	case "":
	case "lowestAlly":
		t.aim = lowestAlly
	case "fallenAlly":
		t.aim, t.revives = fallenAlly, true
	case "guarded":
		t.aim = guardedPlayer
	default:
		return tactic{}, fmt.Errorf("%s: aim %q", tf.Name, tf.Aim)
	}
	if s := tf.Steer; s != nil {
		press, ok := botButtons[s.Press]
		if !ok || s.Within <= 0 || s.Most <= 0 {
			return tactic{}, fmt.Errorf("%s: steer %+v", tf.Name, *s)
		}
		t.steer = &steering{press: press, within: s.Within, most: int(s.Most / world.TickSeconds)}
	}
	for _, sf := range tf.Then {
		sb, ok := botButtons[sf.Button]
		if !ok {
			return tactic{}, fmt.Errorf("%s: step %s: button %q", tf.Name, sf.Name, sf.Button)
		}
		t.then = append(t.then, comboStep{name: sf.Name, button: sb, after: sf.After, hold: sf.Hold, within: sf.Within})
	}
	return t, nil
}

// botCondition reads a tactic's condition: [name, args...], where all, any and foeUltOr take conditions and the others numbers.
func botCondition(raw json.RawMessage) (func(*botCtx) bool, error) {
	var parts []json.RawMessage
	if err := json.Unmarshal(raw, &parts); err != nil || len(parts) == 0 {
		return nil, fmt.Errorf("condition %s", raw)
	}
	var name string
	if err := json.Unmarshal(parts[0], &name); err != nil {
		return nil, fmt.Errorf("condition %s", raw)
	}
	args := parts[1:]
	switch name {
	case "all", "any", "foeUltOr":
		subs := make([]func(*botCtx) bool, len(args))
		for i, a := range args {
			s, err := botCondition(a)
			if err != nil {
				return nil, err
			}
			subs[i] = s
		}
		switch {
		case name == "foeUltOr" && len(subs) == 1:
			return foeUltOr(subs[0]), nil
		case name == "all" && len(subs) > 0:
			return func(c *botCtx) bool {
				for _, s := range subs {
					if !s(c) {
						return false
					}
				}
				return true
			}, nil
		case name == "any" && len(subs) > 0:
			return func(c *botCtx) bool {
				for _, s := range subs {
					if s(c) {
						return true
					}
				}
				return false
			}, nil
		}
		return nil, fmt.Errorf("condition %s", raw)
	}
	nums := make([]float64, len(args))
	for i, a := range args {
		if err := json.Unmarshal(a, &nums[i]); err != nil {
			return nil, fmt.Errorf("condition %s", raw)
		}
	}
	want := map[string]int{
		"answersUlt": 0, "inFight": 0, "visible": 0, "teamHasDivers": 0, "hasLowestAlly": 0, "allyFallen": 0, "guards": 0,
		"selfBelow": 1, "healthBelow": 1, "allyBelow": 1, "alliesLowNear": 1, "foesNearAtLeast": 1, "targetCloser": 1, "targetBelow": 1,
		"targetBetween": 2, "foesAtTarget": 2, "lowestBetween": 2,
	}
	if n, ok := want[name]; !ok || n != len(nums) {
		return nil, fmt.Errorf("condition %s", raw)
	}
	switch name {
	case "answersUlt":
		return answersUlt, nil
	case "inFight":
		return inFight, nil
	case "visible":
		return func(c *botCtx) bool { return c.visible }, nil
	case "teamHasDivers":
		return func(c *botCtx) bool { return len(c.team.divers) > 0 }, nil
	case "hasLowestAlly":
		return func(c *botCtx) bool { return c.lowest != nil }, nil
	case "allyFallen":
		return func(c *botCtx) bool { return c.fallen != nil && c.m.sees(c.p, c.fallen) }, nil
	case "guards":
		return guards, nil
	case "lowestBetween":
		return lowestBetween(nums[0], nums[1]), nil
	case "targetBelow":
		share := nums[0]
		return func(c *botCtx) bool { return c.visible && c.targetHealth < share }, nil
	case "selfBelow":
		return selfBelow(nums[0]), nil
	case "healthBelow":
		share := nums[0]
		return func(c *botCtx) bool { return c.health < share }, nil
	case "allyBelow":
		return allyBelow(nums[0]), nil
	case "alliesLowNear":
		return alliesLowNear(int(nums[0])), nil
	case "foesNearAtLeast":
		n := int(nums[0])
		return func(c *botCtx) bool { return c.foesNear >= n }, nil
	case "targetCloser":
		d := nums[0]
		return func(c *botCtx) bool { return c.targetDist < d }, nil
	case "targetBetween":
		return targetBetween(nums[0], nums[1]), nil
	}
	return foesAtTarget(int(nums[0]), nums[1]), nil
}
