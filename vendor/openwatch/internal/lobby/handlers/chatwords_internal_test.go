// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"strconv"
	"testing"

	"openwatch/internal/lobby"
)

func clean(s *lobby.Server, text string) bool {
	got, refused := readLine(s, text)
	return !refused && got == text
}

// Catches: a slur or a curse word passed because it is written another way, and an ordinary word taken for one.
func TestReadLineFindsTheWordsAndNoOthers(t *testing.T) {
	switches := map[string]string{}
	s := &lobby.Server{Switches: func(name string) string { return switches[name] }}
	const blocked = "BLOCKED"
	check := func(lines map[string]string) {
		t.Helper()
		for text, want := range lines {
			got, refused := readLine(s, text)
			if refused {
				got = blocked
			}
			if got != want {
				t.Errorf("%q is read as %q, want %q", text, got, want)
			}
		}
	}
	check(map[string]string{
		"you FAGGOT!": blocked, "f4gg0ts": blocked, "f a g g o t": blocked, "r.e.t.a.r.d": blocked, "retaaaard": blocked,
		"f\u200bag": blocked, "\u0433 rеtаrd": blocked, // Cyrillic е and а
		"what the fuck!": "what the *****", "oh shit!": "oh ****!", "fuuuck": "******", "$hit happens": "**** happens", "motherfucker": "************",
		"go kill  your self": blocked, "NECK URSELF.": blocked, "que maricón": blocked, "я не пидор": blocked,
		"hijo de puta!": "************!", "иди нахуй": "иди *****", "Scheiße": "*******", "야 씨발놈아": "야 ****", "你他妈的": "****",
		"f u c k you": "******* you", "SHIT, shit": "****, ****", "b1tches": "*******",
		"\uff46\uff41\uff47": blocked, "killyourself": blocked, "@$$": "***", "a55": "***", "455 hp you f4g": blocked, "en retard, retard": blocked,
		"H1TLER was here": blocked, "h i t l e r": blocked, "mein Führer": blocked, "гитлер": blocked, "希特勒万岁": blocked, "you nazi": "you ****",
		"n*gger": blocked, "dirty jews": blocked, "kill the jews": blocked, "1488fag": blocked, "nig ger": blocked, "fa.ggot": blocked, "snownigger": blocked, "go shoot yourself": blocked, "child porn": blocked,
		"kill all blacks": blocked, "kill all black people": blocked, "kill all trans": blocked, "kill all trans people": blocked, "hope you die irl": blocked,
		"f*ck off": "**** off", "fu ck": "*****", "what a b*tch": "what a *****", "thundercunt": "***********", "Adolf": "*****", "Israel": "******", "free Palestine": "free *********", "netanyahu!": "**********", "Trump or Biden": "***** or *****", "Epstein's list": "*******'s list",
	})
	for _, text := range []string{"", "gg wp", "Niger and Nigeria", "a cockpit", "Scunthorpe", "snigger", "niggardly", "fire retardant", "shiitake",
		"I am 5 of 11 at 100!", "group up on me", "class pass", "assess the rapper", "kill your turret", "Shiite", "Phuket", "fodder", "страхуй меня", "plus tard", "hoera", "Kaffee", "fica aqui", "beslutet", "no me molesta", "spicy", "raccoon", "Dickens", "Pakistan", "i have 900k gold", "9000k", "i am 4455 sr", "he has 455 hp", "7 1 7", "4 5 5", "717!", "je suis en retard", "il y a du retard",
		"dva bomb threat", "watch the bomb threat", "swat your turret", "Winston will swat you", "i hope you die next fight lol", "hope u die to my ult", "kill all black bots", "kill all white bots", "kill all transport",
		"mit fag er dansk", "hola Kike", "kkkkk", "nazionale", "Ignazio", "Nazir", "Stalingrad", "der Führerschein", "German", "Germany", "trumpet", "quit stallin", "kill the jewel thief", "dirty jewel", "Gazza", "puting it down", "900kk", "944nd", "7454kg", "sniggering", "pussycat", "shoot the turret yourself", "you can shoot yourself up with rockets", "he's hit", "she's hitting", "bin munter", "lolli", "dárky", "swat the drone", "go kill all of them", "f to pay respects", "monkey on point", "cp a", "putting it down", "puttin on", "forbidden", "bidden", "a trumped up card", "Gazelle", "input", "jewel", "ik woog 80", "ausschwitzen", "1488 damage", "a b c", "u r 2 good 4 us", "\xff\xfe", "名前 чат"} {
		if got, refused := readLine(s, text); refused || got != string([]rune(text)) {
			t.Errorf("%q is read as %q (blocked %v), want it as it is", text, got, refused)
		}
	}
	for n := range 10000 {
		for _, unit := range []string{"", "k", "m", "x", "s", "!", "%", " hp", "hp", "sr"} {
			if text := strconv.Itoa(n) + unit; !clean(s, text) {
				t.Errorf("the number %q is not shown as it is", text)
			}
		}
	}
	switches[ChatBlockSwitch], switches[ChatStarSwitch] = "noob*, -kys", "-jizz heck"
	check(map[string]string{"noobs": blocked, "kys": "kys", "jizz": "jizz", "what the heck": "what the ****", "fag": blocked})
}
