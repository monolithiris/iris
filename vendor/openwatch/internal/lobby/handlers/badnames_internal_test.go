// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"fmt"
	"testing"

	"openwatch/internal/lobby"
)

// Catches: a bad word in an account name passed because it is joined to other words or digits, and an ordinary name refused.
func TestBadNameFindsJoinedWordsAndSparesOrdinaryNames(t *testing.T) {
	switches := map[string]string{}
	s := &lobby.Server{Switches: func(name string) string { return switches[name] }}
	for _, name := range []string{"Nigga", "xXn1ggerXx", "nig7ger", "FagKiller", "fag420", "KYS", "kysNow", "Killyourself", "BigCock69", "cum", "xbitchesx",
		"fuckow2", "Shitlord", "ScatmanAss", "ElMaricon", "Пидор", "Hitler88", "xxAdolfHitlerxx", "xXNaziXx", "NaziKiller", "nazi1939", "Adolf", "MeinKampf", "JosephStalin", "BinLaden", "xcuntx", "SchoolShooter", "SnowNigger", "Netanyahu", "xnetanyahux", "FreePalestine", "Trump2028", "FatRapist", "damnnigger", "HellNigga",
		// #765: joined words, runs of capitals, letters written as others, more names and words, mixed alphabets
		"jewslayer", "KillJews88", "pornstarxx", "BIGFagKiller", "IMAFag", "KlLLJEWS", "sikkcvnt", "Fa6Slayer", "NÏĞĞĒR", "DIĊKRIDER", "ngrKiller", "xXniggletXx",
		"MaoZedongg", "LMAOZEDONG", "OsamaBinL", "Ch4rl1eK1rk", "GeorgeFloyd", "DiddyFister", "EpsteinIsle1", "FentFrank125", "KetamineKen", "percocetpete",
		"CervixPoundr", "DUDEFINGERER", "BreedingToy", "PORNSTARRAIL", "GetGoonedOn", "M1AKH4L1FA", "YouStepSis46", "PegMePls", "goKYS", "ВладимирПутин", "Путин",
		"enеrgy", "ukiyо", "Irеlia", "Αlpha",
		// the review of #768
		"Něgro", "Nǐgga", "Fạggot", "NIGGΔ", "PornKing", "pornaddict", "PornStar", "MILFHunter", "Niggerman", "nggaKiller", "Сталин"} {
		if !BadName(s, name) {
			t.Errorf("%q can be a name", name)
		}
	}
	for _, name := range []string{"Nigel", "Dickson", "Dickens", "Charlotte", "Monique", "Dominique", "Therapist2", "Cassandra", "Bassline", "Hancock",
		"Peacock", "Scunthorpe", "Assassin", "Grape", "Pakistan", "Cumberland", "Spicy", "Raccoon", "Japan", "Titan", "Kysha", "Phuket", "Sniggers",
		"Reaper", "Junkrat76", "Hammond", "Echo", "Zenyatta", "名前", "Montenegro", "Kaffee", "Analog", "Shiite", "Ignazio", "Nazir", "Nazia", "Rudolf", "Isis", "Loli", "Gazelle", "Israel", "IsraelGarcia", "Trumpet", "Kristalin", "Germany", "German", "Player1488", "Alex88", "A1", "777", "HellFire", "DamnSon", "damnson", "Alex455", "Player717", "Tim4455", "Reaper8008",
		"Rasputin", "Распутин", "Coniglietto", "Clitheroe", "Clitemnestra", "Einiggehen", "Frappements", "Facilitate", "Snigger", "Milford", "Heraclitus",
		"Reggina", "Edebiyat", "Барсук", "Влюбляться", "Энергия", "Ενέργεια", "Énergie", "Łukasz", "Jörg", "Işık", "Osama", "Valve", "Vulcan", "Havoc6", "Kevin66",
		"DJKhaled", "MCHammer", "TheGOAT", "USAgent", "JFKennedy", "Analyst", "Buttercup", "Clinton", "Maomao", "Kimchi", "Epsilon", "Fentress", "Kyson",
		"skysniper", "SkySniper", "greatassassin", "GrapeLord", "grapehero", "clickmyhead", "graceward", "KimJongMin", "glasseater", "swanker",
		// the review of #768
		"Pornchai", "Pornthip", "Pornsak", "Porntip", "EmilFTW", "KamilFTW", "EmilFischer", "Milfred", "Whittier", "Tahitier", "Икебана", "Небанальный",
		"Rummenigge", "Knigge", "Niggemann", "NggakTau", "nggak", "Сталинград", "Stalingrad", "Ωmega", "TeamΔ", "Σigma", "Phạm", "Nguyễn", "Đức"} {
		if BadName(s, name) {
			t.Errorf("%q is refused", name)
		}
	}
	for n := range 10000 {
		if name := fmt.Sprint("Player", n); BadName(s, name) {
			t.Errorf("%q is refused", name)
		}
	}
	switches[ChatBlockSwitch], switches[ChatStarSwitch] = "noob", "-cum"
	if !BadName(s, "NoobSlayer") || BadName(s, "cum") {
		t.Error("the filter's switches do not reach the names")
	}
}

// Catches (review of #768): the letters a name may hide behind read in chat too, where they star or stop ordinary words.
func TestTheNamesLettersStarNothingInChat(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"după", "puțin", "mușchi", "hůře", "proň", "pępek", "spásť", "pāķis", "ρακι"} {
		if shown, blocked := readLine(&lobby.Server{}, line); blocked || shown != line {
			t.Errorf("%q is shown as %q, blocked %v", line, shown, blocked)
		}
	}
}
