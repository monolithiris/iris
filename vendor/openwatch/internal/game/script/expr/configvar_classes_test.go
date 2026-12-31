// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"os"
	"testing"

	"openwatch/internal/casc"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// classCtx records what the evaluators ask of the world.
type classCtx struct {
	expr.BaseContext
	owner    expr.Value
	asked    []expr.Priority
	askedVar []*expr.VarRef
	top      bool
	unknown  bool
}

func (c *classCtx) Owner() expr.Value { return c.owner }

// StackPriority knows every priority record (level 1, not above) unless unknown is set.
func (c *classCtx) StackPriority(uint64) (expr.Priority, bool) {
	return expr.Priority{Level: 1}, !c.unknown
}
func (c *classCtx) Var(scope, id int) expr.Value {
	return "var"
}
func (c *classCtx) WouldStackToTop(v *expr.VarRef, p expr.Priority) bool {
	c.askedVar = append(c.askedVar, v)
	c.asked = append(c.asked, p)
	return c.top
}

func newClassCtx() *classCtx {
	return &classCtx{BaseContext: expr.BaseContext{R: expr.NewRand(1), W: &expr.Warner{}, N: scripttest.Names()}, owner: uint32(77)}
}

func walkConfigs(v any, f func(map[string]any)) {
	switch x := v.(type) {
	case map[string]any:
		f(x)
		for _, c := range x {
			walkConfigs(c, f)
		}
	case []any:
		for _, c := range x {
			walkConfigs(c, f)
		}
	}
}

// modeCtx is a class context whose world knows the client's mode.
type modeCtx struct {
	*classCtx
	mode int
}

func (c modeCtx) ClientMode() int { return c.mode }

// instancesOf is every instance of the class in every graph of the store (mode, announcer and hero graphs).
func instancesOf(t *testing.T, class string) []expr.Config {
	t.Helper()
	store := scripttest.Graphs(t)
	out := []expr.Config{}
	for _, idx := range store.Indexes() {
		g := store.Graph(idx)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil {
				continue
			}
			walkConfigs(map[string]any(n.Fields), func(o map[string]any) {
				if o["$"] == class {
					out = append(out, expr.Config(o))
				}
			})
		}
	}
	if len(out) == 0 {
		t.Fatalf("%s: no graph carries it", class)
	}
	return out
}

// Catches: the client-mode classes answering null (read as false by accident) or ignoring the mode: 99A1D7EB is mode 8 (kill
// cam), 12DDFABC mode 7, CA91299C mode 9 (highlight), CC570F3C (runs in the replay world) is false in every mode the server's live world has.
func TestClientModeClassesFollowTheMode(t *testing.T) {
	want := map[string]int{stuname.STUConfigVarIsModeKillCam: expr.ClientModeKillCam, stuname.STUConfigVarIsModeReplay: expr.ClientModeSequence, stuname.STUConfigVarIsModeHighlight: expr.ClientModeHighlight, stuname.STUConfigVarIsScopeReplay: -1}
	for class, on := range want {
		for _, cfg := range instancesOf(t, class) {
			for _, mode := range []int{0, expr.ClientModeLive, expr.ClientModeAfterSeq, expr.ClientModeSequence, expr.ClientModeKillCam, expr.ClientModeHighlight} {
				got := expr.Evaluate(cfg, modeCtx{newClassCtx(), mode})
				if got != (mode == on) {
					t.Fatalf("%s mode %d: %v", class, mode, got)
				}
			}
			if got := expr.Evaluate(cfg, newClassCtx()); got != false {
				t.Fatalf("%s without a mode (live): %v", class, got)
			}
		}
	}
}

// harvest is the first instance of the class in each hero's graphs (initial graphs and weapons of the hero's bodies), by hero name.
func harvest(t *testing.T, class string, want int) map[string]expr.Config {
	t.Helper()
	store := scripttest.Graphs(t)
	found := map[string]expr.Config{}
	for _, b := range store.Bodies() {
		if b.Name == "" {
			continue
		}
		indexes := []int{}
		for _, g := range b.Graphs {
			indexes = append(indexes, g.Graph)
		}
		indexes = append(indexes, b.Weapons...)
		for _, idx := range indexes {
			g := store.Graph(idx)
			if g == nil {
				continue
			}
			for _, n := range g.Nodes {
				if n == nil {
					continue
				}
				walkConfigs(map[string]any(n.Fields), func(o map[string]any) {
					if o["$"] == class && found[b.Name] == nil {
						found[b.Name] = expr.Config(o)
					}
				})
			}
		}
	}
	if len(found) < want {
		t.Fatalf("%s: only %d heroes carry it, want %d", class, len(found), want)
	}
	return found
}

// Catches: STUConfigVarWouldVarStackToTop answering a constant, or asking about another variable or priority than its fields name.
func TestClass3ACE35FBAsksWhetherThePriorityWouldBeTop(t *testing.T) {
	for hero, cfg := range harvest(t, stuname.STUConfigVarWouldVarStackToTop, 2) {
		for _, top := range []bool{true, false} {
			c := newClassCtx()
			c.top = top
			if got := expr.Evaluate(cfg, c); got != top {
				t.Fatalf("%s: %v, want %v", hero, got, top)
			}
			want, _ := expr.Lvalue(cfg[stuname.M_var])
			if len(c.askedVar) != 1 || c.askedVar[0] == nil || *c.askedVar[0] != want {
				t.Fatalf("%s: asked about %v, want %v", hero, c.askedVar, want)
			}
		}
	}
}

// Catches: STUConfigVarWouldVarStackToTop asking the stack when answers false: no variable, priority id 0, or a
// priority record the game does not hold (dq12).
func TestClass3ACE35FBFalseWithoutVariableOrPriority(t *testing.T) {
	for hero, cfg := range harvest(t, stuname.STUConfigVarWouldVarStackToTop, 3) {
		c := newClassCtx()
		c.top, c.unknown = true, true
		if got := expr.Evaluate(cfg, c); got != false {
			t.Fatalf("%s: unknown priority gave %v (%#v)", hero, got, cfg[stuname.M_stackPriority])
		}
		for _, drop := range []string{stuname.M_var, stuname.M_stackPriority} {
			cut := map[string]any{}
			for k, v := range cfg {
				if k != drop {
					cut[k] = v
				}
			}
			c := newClassCtx()
			c.top = true
			if got := expr.Evaluate(expr.Config(cut), c); got != false || len(c.askedVar) != 0 {
				t.Fatalf("%s without %s: %v (asked %d)", hero, drop, got, len(c.askedVar))
			}
		}
	}
}

// Catches: STUConfigVarTuxViewModel losing its type pair, a member, or the order of the members.
func TestClassB317E7B5IsAMapOfTypeAndMembers(t *testing.T) {
	for hero, cfg := range harvest(t, stuname.STUConfigVarTuxViewModel, 2) {
		got, ok := expr.Evaluate(cfg, newClassCtx()).(expr.Map)
		if !ok {
			t.Fatalf("%s: not a map", hero)
		}
		model := data.Obj(cfg[stuname.M_instance])
		members := data.Lst(model[stuname.M_propertyOverrides_77CF91F7])
		if len(got.Items) != len(members)+1 {
			t.Fatalf("%s: %d items, want %d", hero, len(got.Items), len(members)+1)
		}
		if got.Items[0].Key != (expr.Asset{GUID: guidname.IdentifierVMTypeKey}) || got.Items[0].Value != (expr.Asset{GUID: data.GUID(model[stuname.M_schema])}) {
			t.Fatalf("%s: first pair %v", hero, got.Items[0])
		}
		for i, m := range members {
			if k := got.Items[i+1].Key; k != (expr.Asset{GUID: data.GUID(data.Obj(m)["m_id"])}) {
				t.Fatalf("%s: member %d key %v", hero, i, k)
			}
		}
	}
}

// Catches: STUConfigVarFormatString answering its own fields instead of the wrapped config var's value.
func TestClassE7579408GivesTheWrappedValue(t *testing.T) {
	for hero, cfg := range harvest(t, stuname.STUConfigVarFormatString, 2) {
		inner := cfg[stuname.M_formatSpecifier]
		want := expr.Evaluate(inner, newClassCtx())
		if got := expr.Evaluate(cfg, newClassCtx()); got != want {
			t.Fatalf("%s: %v, want %v", hero, got, want)
		}
	}
	cfg := expr.Config{"$": stuname.STUConfigVarFormatString, stuname.M_formatSpecifier: expr.Config{"$": "STUConfigVarUXDisplayText", "m_displayText": "0x0DE0000000000939"}}
	if got := expr.Evaluate(cfg, newClassCtx()); got != (expr.Asset{GUID: guidname.TextWantsToAttackPoint}) {
		t.Fatalf("wrapped text = %v", got)
	}
}

// Catches: a UX display text with a text answering the native default, or one without text answering anything but id 0 (the
// shared evaluator writes the reference whatever it is: test table STUConfigVarUXDisplayText, case 0x0).
func TestUXDisplayTextIsTheTextAssetOrIdZero(t *testing.T) {
	for hero, cfg := range harvest(t, "STUConfigVarUXDisplayText", 2) {
		want := expr.Asset{GUID: data.GUID(cfg["m_displayText"])}
		if got := expr.Evaluate(cfg, newClassCtx()); got != want || want.GUID == 0 {
			t.Fatalf("%s: %v, want %v", hero, got, want)
		}
	}
	if got := expr.Evaluate(expr.Config{"$": "STUConfigVarUXDisplayText", "m_displayText": nil}, newClassCtx()); got != (expr.Asset{}) {
		t.Fatalf("empty text = %v", got)
	}
}

// Catches: STUConfigVarGetUITeamColor answering a colour for a team the server holds no colour set for.
func TestClass32208212IsNoColourWithoutATeamTable(t *testing.T) {
	for hero, cfg := range harvest(t, stuname.STUConfigVarGetUITeamColor, 2) {
		if got := expr.Evaluate(cfg, newClassCtx()); got != expr.Color(0x00FFFFFF) { // a colour
			t.Fatalf("%s: %v", hero, got)
		}
	}
}

// Catches: the team colour classes answering an entry the server's (absent) team colour table cannot hold: 377B7AAB the id 0,
// 67AFF7D7 false, on real instances of three or more heroes.
func TestTeamColourClassesAnswerNoEntry(t *testing.T) {
	for class, want := range map[string]expr.Value{stuname.STUConfigVarGetTeamColor: expr.Asset{}, stuname.STUConfigVarIsTeamColorSpecified: false} {
		for hero, cfg := range harvest(t, class, 3) {
			if got := expr.Evaluate(cfg, newClassCtx()); got != want {
				t.Fatalf("%s %s: %v, want %v", class, hero, got, want)
			}
		}
	}
}

// Catches: STUConfigVarGetLocalPlayer answering null, or another entity than the graph's owner where the context knows no controllers.
func TestClass8985E00AIsTheOwnerWithoutControllers(t *testing.T) {
	for hero, cfg := range harvest(t, stuname.STUConfigVarGetLocalPlayer, 2) {
		if got := expr.Evaluate(cfg, newClassCtx()); got != uint32(77) {
			t.Fatalf("%s: %v", hero, got)
		}
	}
}

// Catches: STUConfigVarHealthType answering something else than its pool selector, as an int.
func TestClass297E1A30IsThePoolSelector(t *testing.T) {
	for hero, cfg := range harvest(t, stuname.STUConfigVarHealthType, 2) {
		if got := expr.Evaluate(cfg, newClassCtx()); got != expr.I32(int64(data.Int(cfg[stuname.M_healthType]))) {
			t.Fatalf("%s: %v", hero, got)
		}
	}
}

// Catches: STUConfigVarColor packing channels rounded instead of truncated, or in another byte order (R low, A high), or giving
// anything but a colour.
func TestColourLiteralPacksTruncatedChannels(t *testing.T) {
	for hero, cfg := range harvest(t, "STUConfigVarColor", 2) {
		c := data.Obj(cfg["m_value"])
		ch := func(k string) uint32 { return uint32(uint8(int64(data.Float(c[k]) * 255.0))) }
		want := expr.Color(ch("R") | ch("G")<<8 | ch("B")<<16 | ch("A")<<24)
		if got := expr.Evaluate(cfg, newClassCtx()); got != want {
			t.Fatalf("%s: %v, want %v", hero, got, want)
		}
	}
	lit := expr.Config{"$": "STUConfigVarColor", "m_value": data.Object{"R": 0.5, "G": 1.0, "B": 0.0, "A": 0.999}} // a parsed record's types (data.Obj, data.Float)
	if got := expr.Evaluate(lit, newClassCtx()); got != expr.Color(0xFE00FF7F) {
		t.Fatalf("literal = %v", got)
	}
}

// TestResourceGateKey: a resource config var's m_resourceKey is a gate: unset (null or all ones) the own
// reference is the value; set, the content key set decides: unknown (no install opened) Native, not held null.
func TestResourceGateKey(t *testing.T) {
	var gate expr.Value // another test of this process may have opened the install: its keyring then decides
	if _, opened := casc.ResourceKeyHeld(0x28B8EBB462B83EEA); opened {
		gate = expr.Asset{}
	}
	cases := []struct {
		cfg  expr.Config
		want expr.Value
	}{
		{expr.Config{"$": "STUConfigVarUXDisplayText", "m_displayText": "0x0DE000000001765E", "m_resourceKey": nil}, expr.Asset{GUID: 0x0DE000000001765E}},
		{expr.Config{"$": stuname.STUConfigVarStatescriptGraph, "m_graph": "0x0580000000000F9C", "m_resourceKey": "0xFFFFFFFFFFFFFFFF"}, expr.Asset{GUID: guidname.GraphHitFeedbackScript}},
		{expr.Config{"$": "STUConfigVarUXDisplayText", "m_displayText": "0x0DE0000000017667", "m_resourceKey": "0x28B8EBB462B83EEA"}, gate},
		// no own reference (graph 0BA8 n3 m_animCategory, n7 value; every hero body and bot reads them): the null reference, as
		// writes its +0x28 word (0) and succeeds
		{expr.Config{"$": "STUConfigVarAnimCategory", "m_category": nil, "m_resourceKey": nil}, expr.Asset{}},
		{expr.Config{"$": "STUConfigVarTexture", "m_texture": nil, "m_resourceKey": nil}, expr.Asset{}},
		{expr.Config{"$": stuname.STUConfigVarUXScreen, stuname.M_screen_C21DB248: nil, "m_resourceKey": nil}, expr.Asset{}},
	}
	for i, tc := range cases {
		if got := expr.Evaluate(tc.cfg, newClassCtx()); got != tc.want {
			t.Errorf("case %d: got %v, want %v", i, got, tc.want)
		}
	}
	// With the 1.74 install opened, its keyring decides: the gate key is not held, so the value is the null reference.
	root := os.Getenv("OW174_INSTALL")
	if root == "" {
		t.Skip("OW174_INSTALL not set")
	}
	if _, err := casc.OpenInstall(root); err != nil {
		t.Skip(err)
	}
	gated := expr.Config{"$": "STUConfigVarUXDisplayText", "m_displayText": "0x0DE0000000017667", "m_resourceKey": "0x28B8EBB462B83EEA"}
	if got := expr.Evaluate(gated, newClassCtx()); got != (expr.Asset{}) {
		t.Errorf("held-key gate: got %v, want the null reference", got)
	}
}

// askCtx is a class context whose world answers the asked classes: every entity fact is fact.
type askCtx struct {
	*classCtx
	fact expr.Value
}

func (c askCtx) Asks() bool                                          { return true }
func (c askCtx) Setting(int) expr.Value                              { return nil }
func (c askCtx) GameMode() uint64                                    { return 0 }
func (c askCtx) Fact(string, uint32, expr.Config) (expr.Value, bool) { return c.fact, true }

// Catches (dq7): STUConfigVarGetTeam without m_target left unanswered; the client's evaluator answers -1 when the field
// (+0x10) is null, as for the null entity. With m_target it is the world's fact.
func TestClass65ABFCCCIsMinusOneWithoutATarget(t *testing.T) {
	for hero, cfg := range harvest(t, stuname.STUConfigVarGetTeam, 2) {
		bare := expr.Config{}
		for k, v := range cfg {
			if k != "m_target" {
				bare[k] = v
			}
		}
		ctx := askCtx{classCtx: newClassCtx(), fact: 3}
		if got := expr.Evaluate(bare, ctx); got != -1 {
			t.Fatalf("%s: no m_target gave %v", hero, got)
		}
	}
}

// Catches (ov1): CTF Lijiang's mode graph 0CE8 n304 reads STUConfigVarGetTeam{target = param 142} before the param is given. The field
// is set but evaluates to no entity; the client's evaluator takes the null id then, so a
// world that does not ask answers -1, not a gap.
func TestClass65ABFCCCWithATargetThatIsNoEntityIsMinusOne(t *testing.T) {
	for hero, cfg := range harvest(t, stuname.STUConfigVarGetTeam, 2) {
		set := expr.Config{}
		for k, v := range cfg {
			set[k] = v
		}
		set["m_target"] = expr.Entity{}
		if got := expr.Evaluate(set, newClassCtx()); got != -1 {
			t.Fatalf("%s: a target of no entity gave %v", hero, got)
		}
	}
}

// Catches (dq9): the pawn and the place of an unset m_entity answered null / the owner's
// place; stock finds no entity for the null id and leaves both unanswered. A non-zero vector in m_entity is the place.
func TestPawnAndPlaceOfNoEntityAreUnanswered(t *testing.T) {
	for _, class := range []string{stuname.STUConfigVarGetPrimaryPossessedEntity, stuname.STUConfigVarGetEntityPosition} {
		for hero, cfg := range harvest(t, class, 3) {
			bare := expr.Config{}
			for k, v := range cfg {
				if k != "m_entity" {
					bare[k] = v
				}
			}
			ctx := askCtx{classCtx: newClassCtx(), fact: expr.Entity{ID: 7}}
			if got := expr.Evaluate(bare, ctx); got != nil {
				t.Fatalf("%s %s: no m_entity gave %v", class, hero, got)
			}
		}
	}
	for hero, cfg := range harvest(t, stuname.STUConfigVarGetEntityPosition, 3) {
		withVec := expr.Config{}
		for k, v := range cfg {
			withVec[k] = v
		}
		ctx := askCtx{classCtx: newClassCtx(), fact: 3}
		withVec["m_entity"] = map[string]any{"$": "STUConfigVarVec3", "m_value": map[string]any{"x": 1.0, "y": 2.0, "z": 3.0}}
		if got := expr.Evaluate(withVec, ctx); got != (expr.Vec3{X: 1, Y: 2, Z: 3}) {
			t.Fatalf("%s: a vector m_entity gave %v", hero, got)
		}
		withVec["m_entity"] = map[string]any{"$": "STUConfigVarVec3", "m_value": map[string]any{"x": 0.0, "y": 0.0, "z": 0.0}}
		if got := expr.Evaluate(withVec, ctx); got != nil {
			t.Fatalf("%s: a zero vector m_entity gave %v", hero, got)
		}
	}
}

// Catches (dq9): STUConfigVarArrayContains with a value that does not evaluate matched null items; stock answers false.
func TestListHoldsWithoutAValueIsFalse(t *testing.T) {
	for hero, cfg := range harvest(t, stuname.STUConfigVarArrayContains, 2) {
		if cfg["m_key"] != nil {
			t.Fatalf("%s: m_key set; the m_key path is not modelled", hero)
		}
		bare := expr.Config{"$": stuname.STUConfigVarArrayContains, stuname.M_array: cfg[stuname.M_array]}
		if got := expr.Evaluate(bare, newClassCtx()); got != false {
			t.Fatalf("%s: no m_value gave %v", hero, got)
		}
	}
}

// Catches: the int literal classes of the client's evaluator (the dword at +0x10 as an int) left unanswered: every
// real instance of the enum/uint literals in the graphs gives its field's number, absent = 0.
func TestIntLiteralClassesGiveTheirField(t *testing.T) {
	cases := map[string]string{stuname.STUConfigVarUsableUnlockSlot: "m_value", stuname.STUConfigVarUsableUnlockType: "m_value", stuname.STUConfigVarAISampleFrequency: stuname.M_frequency,
		stuname.STUConfigVarAITeamGoal: stuname.M_goal, stuname.STUConfigVarAbilityStatus: stuname.M_status, stuname.STUConfigVarUnlockType: stuname.M_unlockType}
	ctx := newClassCtx()
	for class, field := range cases {
		for _, o := range instancesOf(t, class) {
			got := expr.Evaluate(o, ctx)
			if want := data.Int(o[field]); got != want {
				t.Fatalf("%s %v: got %v, want %d", class, o, got, want)
			}
		}
	}
}

// TestEnumerationGivesTheStockWord: every Enumeration (STUConfigVarEnumeration) instance of the graphs gives the enumeration word of the
// client's evaluator, (m_type & 0xFFFF) << 16 | (m_id & 0xFFFF) as an id; one without m_id is the first option of
// its enum, 0 in this context, which reads no enumeration record.
// TestAnEnumerationWithoutAnIdIsItsTypesFirstOption and gamedata's TestTheGraphDataKeepsTheEnumerations read the records.
func TestEnumerationGivesTheStockWord(t *testing.T) {
	ctx := newClassCtx()
	seen, noID, named := 0, 0, map[uint64]int{}
	for _, o := range instancesOf(t, stuname.STUConfigVarEnumeration) {
		ty, id := data.GUID(o["m_type"]), data.GUID(o["m_id"])
		var want expr.Value = expr.Asset{GUID: (ty&0xFFFF)<<16 | id&0xFFFF}
		if id == 0 {
			noID++
			want = expr.Asset{GUID: 0}
			if ty != 0 {
				named[ty]++
			}
		}
		if got := expr.Evaluate(o, ctx); got != want {
			t.Fatalf("%v: got %v, want %v", o, got, want)
		}
		seen++
	}
	t.Logf("enumerations %d, without m_id %d, of them naming an enum %v", seen, noID, named)
}

// Catches (dq16): an entity fact with its entity field unset fell to Native, which asked the asking entity; stock reads
// the null id, its lookup fails and the evaluator answers nothing,
// except the classes that answer the null entity anyway (expr.NoEntityAnswer: the health sums, whose helpers test the null
// id before any lookup, among them).
func TestEntityFactsOfNoEntityFollowStock(t *testing.T) {
	cases := []struct {
		class, field string
		heroes       int
		want         expr.Value
	}{
		{"STUConfigVarGetEntityYaw", "m_entity", 3, nil},
		{"STUConfigVarGetEntityPitch", "m_entity", 3, nil},
		{"STUConfigVarGetEntityHeadPos", "m_entity", 3, nil},
		// the sums of the health lists write 0 for the null id and succeed: @ (mov al, 1; mov
		// dword [r9], 0), @
		{"STUConfigVarGetEntityCombinedMaxHealth", "m_entity", 3, 0.0},
		{"STUConfigVarGetEntityCombinedHealth", "m_entity", 3, 0.0},
		{"STUConfigVarGetEntityPassesFilter", "m_entity", 3, false},
		{"STUConfigVarGetTeam", "m_target", 3, -1},
		{"STUConfigVarGetPetMaster", "m_petEntity", 1, expr.Entity{}},
		{"STUConfigVarGetPrimaryPossessorEntity", "m_entity", 1, expr.Entity{}},
		{"STUConfigVarAIIsPathFollowing", "m_entity", 1, false},
	}
	for _, c := range cases {
		for hero, cfg := range harvest(t, c.class, c.heroes) {
			bare := expr.Config{}
			for k, v := range cfg {
				if k != c.field {
					bare[k] = v
				}
			}
			ctx := askCtx{classCtx: newClassCtx(), fact: expr.Entity{ID: 7}}
			if got := expr.Evaluate(bare, ctx); got != c.want {
				t.Errorf("%s %s: no %s gave %#v, want %#v", c.class, hero, c.field, got, c.want)
			}
			if v, ok := expr.NoEntityAnswer(c.class); !ok || v != c.want {
				t.Errorf("%s: NoEntityAnswer %#v, want %#v", c.class, v, c.want)
			}
		}
	}
}

// TestTextConstantWithoutText: STUConfigVarString (graph 0B8B's InstanceEvent m_eventTypeString has m_value null) is the empty string, as
// the client's evaluator hands a string on both paths and succeeds (al=1); with a value it is that text.
func TestTextConstantWithoutText(t *testing.T) {
	if got := expr.Evaluate(expr.Config{"$": stuname.STUConfigVarString, stuname.M_jitPtr: 0, "m_value": nil}, newClassCtx()); got != "" {
		t.Errorf("empty text constant: got %#v, want the empty string", got)
	}
	if got := expr.Evaluate(expr.Config{"$": stuname.STUConfigVarString, "m_value": "A"}, newClassCtx()); got != "A" {
		t.Errorf("text constant: got %#v, want \"A\"", got)
	}
}

// nativeCountCtx counts the world's config var questions.
type nativeCountCtx struct {
	*classCtx
	asked *[]string
}

func (c nativeCountCtx) Native(cfg expr.Config) expr.Value {
	class, _ := cfg["$"].(string)
	*c.asked = append(*c.asked, class)
	return nil
}

// Catches (rg1): 322596db asked the world for every empty resource config var, so each empty AnimCategory/Texture read warned
// "no answer" and went on the poll list. Their stock evaluator never asks the world; a class
// with its own evaluator still does.
func TestAnEmptyGatedLiteralNeverAsksTheWorld(t *testing.T) {
	var asked []string
	ctx := nativeCountCtx{classCtx: newClassCtx(), asked: &asked}
	for _, cfg := range []expr.Config{
		{"$": "STUConfigVarAnimCategory", "m_category": nil, "m_resourceKey": nil},
		{"$": "STUConfigVarTexture", "m_texture": nil, "m_resourceKey": nil},
		{"$": stuname.STUConfigVarUXScreen, stuname.M_screen_C21DB248: nil, "m_resourceKey": nil},
	} {
		if got := expr.Evaluate(cfg, ctx); got != (expr.Asset{}) {
			t.Errorf("%v: got %v, want the null reference", cfg["$"], got)
		}
	}
	if len(asked) != 0 {
		t.Errorf("the shared evaluator asked the world for %v", asked)
	}
	expr.Evaluate(expr.Config{"$": stuname.STUConfigVarGetEquippedEmoteAnimBlendTreeSet, "m_entity": nil, "m_resourceKey": nil}, ctx)
	if len(asked) != 1 {
		t.Errorf("an own-evaluator class asked the world %d times, want 1", len(asked))
	}
}

// Catches: STUConfigVarGetHeroGameplayEntityDef answering nothing (the computer's re-pick filter, 0x265F n22, then never passes), or answering for an
// asset that is no hero record.
func TestClass94AED9DCAnswersForAHeroRecordOnly(t *testing.T) {
	t.Parallel()
	cfg := expr.Config{"$": stuname.STUConfigVarGetHeroGameplayEntityDef, "m_hero": expr.Config{"$": stuname.STUConfigVarGetOwner}}
	for _, tc := range []struct {
		owner expr.Value
		want  expr.Value
	}{
		{expr.Asset{GUID: guidname.HeroTracer}, true},         // Tracer (type 0x075)
		{expr.Asset{GUID: guidname.MessageAlmostEnough}, nil}, // a game message
		{nil, nil},
	} {
		c := newClassCtx()
		c.owner = tc.owner
		if got := expr.Evaluate(cfg, c); got != tc.want {
			t.Errorf("owner %v: %v, want %v", tc.owner, got, tc.want)
		}
	}
}

// Catches (382A5949): STUConfigVarGetTeamFromCGLogicTeam left unanswered. The client's answers 0 for the identifier 0x0D80000000004D4F, 1
// for 0x0D80000000004D50 (an asset, or the first item of a list) and -1 for anything else, no value included.
func TestClass382A5949IndexesTwoIdentifiers(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		value any
		want  int
	}{
		{expr.Asset{GUID: guidname.IdentifierWorkshopTeam1}, 0},
		{expr.Asset{GUID: guidname.IdentifierWorkshopTeam2}, 1},
		{expr.Array{expr.Asset{GUID: guidname.IdentifierWorkshopTeam2}, expr.Asset{GUID: guidname.IdentifierWorkshopTeam1}}, 1},
		{expr.Asset{GUID: 0x0D80000000004D51}, -1},
		{nil, -1},
		{1.0, -1},
	} {
		got := expr.Evaluate(expr.Config{"$": expr.IdentifierIndexClass, "m_cGLogicTeam": c.value}, newClassCtx())
		if got != c.want {
			t.Errorf("m_cGLogicTeam %v: %v, want %d", c.value, got, c.want)
		}
	}
}

// Catches (354B9F6B, 9C54C383): the key binding labels
// answered with no value: with no binding table the client still succeeds, with the id 0 and the empty string
func TestKeyBindingLabelsWithNoBindingTable(t *testing.T) {
	t.Parallel()
	if got := expr.Evaluate(expr.Config{"$": expr.KeyBindingLabelClass}, newClassCtx()); got != (expr.Asset{}) {
		t.Errorf("the key binding label is %#v, want Asset(0)", got)
	}
	if got := expr.Evaluate(expr.Config{"$": expr.KeyLabelTextClass}, newClassCtx()); got != "" {
		t.Errorf("the key label text is %#v, want the empty string", got)
	}
}

// Catches (3BC4322A): STUConfigVarBoolRandom left unanswered or not a chance. The client's answers draw < m_chance with a
// draw in [0, 1): a chance of 0 is never true, of 1 always, of 0.25 about a quarter of the time.
func TestClass3BC4322AIsARandomChance(t *testing.T) {
	t.Parallel()
	ctx := newClassCtx()
	count := func(p float64) int {
		n := 0
		for range 4000 {
			if v, ok := expr.Evaluate(expr.Config{"$": expr.RandomChanceClass, "m_chance": p}, ctx).(bool); !ok {
				t.Fatalf("chance %v gave %v, want a bool", p, v)
			} else if v {
				n++
			}
		}
		return n
	}
	if n := count(0); n != 0 {
		t.Errorf("chance 0 was true %d times", n)
	}
	if n := count(1); n != 4000 {
		t.Errorf("chance 1 was true %d of 4000 times", n)
	}
	if n := count(0.25); n < 850 || n > 1150 {
		t.Errorf("chance 0.25 was true %d of 4000 times", n)
	}
}

// musicCtx knows one map header's m_musicTease.
type musicCtx struct{ *classCtx }

func (musicCtx) MapHeaderMusic(header uint64) (uint64, bool) {
	if header == 0x0790000000000A2C {
		return 0x0610000000001234, true
	}
	return 0, false
}

// Catches (20E022FD): STUConfigVarGetMapTease not the m_musicTease of the map's header. The client's makes the header's GUID (type
// 0x790) from the low 32 bits of m_map (an asset, or a list's first item), and answers Asset(0) for anything it cannot load.
func TestClass20E022FDIsTheMapHeadersMusic(t *testing.T) {
	t.Parallel()
	ctx := musicCtx{newClassCtx()}
	for _, c := range []struct {
		m    any
		want expr.Asset
	}{
		{expr.Asset{GUID: 0x0800000000000A2C}, expr.Asset{GUID: 0x0610000000001234}},
		{expr.Array{expr.Asset{GUID: 0x0800000000000A2C}}, expr.Asset{GUID: 0x0610000000001234}},
		{expr.Asset{GUID: 0x0800000000000A2D}, expr.Asset{}},
		{nil, expr.Asset{}},
	} {
		if got := expr.Evaluate(expr.Config{"$": expr.MapMusicClass, "m_map": c.m}, ctx); got != c.want {
			t.Errorf("m_map %v: %v, want %v", c.m, got, c.want)
		}
	}
	if got := expr.Evaluate(expr.Config{"$": expr.MapMusicClass, "m_map": expr.Asset{GUID: 0x0800000000000A2C}}, newClassCtx()); got != (expr.Asset{}) {
		t.Errorf("a context without map headers: %v, want Asset(0)", got)
	}
}

// Catches: STUConfigVarCustomGameLogicEnabled (: the low byte of the client global, which the settings initializer
// sets to 0x101 and nothing in.text writes again) answering anything but true, the role table's
// native_default.custom_game_logic with the client constant natives.custom_game_logic.
func TestClass98E9109BIsTheClientsSettingByte(t *testing.T) {
	t.Parallel()
	cfgs := instancesOf(t, "STUConfigVarCustomGameLogicEnabled")
	if len(cfgs) == 0 {
		t.Fatal("no STUConfigVarCustomGameLogicEnabled instance")
	}
	for _, cfg := range cfgs {
		if got := expr.Evaluate(cfg, newClassCtx()); got != true {
			t.Fatalf("STUConfigVarCustomGameLogicEnabled: %#v, want true", got)
		}
	}
}
