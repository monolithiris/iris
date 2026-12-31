// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"slices"
	"strings"
	"unicode"

	"openwatch/internal/lobby"
)

// insideText are the words of the filter that count inside an account name's other letters too ("xXbitchesXx"). The others are part of
// ordinary names ("Nigel", "Monique", "Charlotte") and count only as a word of their own.
const insideText = `*nigger* *nigga* *niglet* *faggot* *retard* *tranny* *shemale* *wetback* *beaner* *towelhead* *raghead* *chingchong* *killyourself*
	*killurself* *heilhitler* *siegheil* *hitler* *hitlar* *himmler* *netanyahu* *goebbels* *mengele* *gestapo* *auschwitz* *holocaust* *meinkampf*
	*meinfuhrer* *meinfuehrer* *whitepower* *kukluxklan* *xnazi* *adolfh* *binladen* *josephstalin* *josefstalin* *gasthejew* *maricon* *schwuchtel*
	*shithead* *bullshit* *cunts* *whore* *asshole* *dickhead* *bigdick* *pussy* *penis* *vagina* *cocksuck* *bigcock* *cumshot* *cumslut* *jizz*
	*blowjob* *handjob* *rimjob* *gangbang* *creampie* *dildo* *hentai* *porno* *pornhub* *masturbat* *bastard* *motherf* *titties* *boobies*
	*rapist* *pedophil* *molester* *goatse* *childporn* *cunt*
	*mierda* *pendejo* *pendeja* *cabron* *hijodeputa* *gilipollas* *caralho* *putain* *connard* *encule* *hurensohn* *arschloch* *fotze*
	*wichser* *schlampe* *cazzo* *stronzo* *vaffanculo* *kurwa* *pierdol* *blyat* *orospu* *siktir* *пидор* *пидар* *хуй* *пизд* *씨발* *병신*
	*nigge* *niggr* *niggah* *nibba* *nignog* ngr ngrs nggr* ngga* reggin reggins *faggo* *faglord* *fagboy* *fagslay* *fagkill* *fagface* *killfag* *hatefag* *toggaf*
	*trannies* *trannys* *killtrans* *hatetrans* *killgay* *hategay* *killblack* *hateblack* *killmuslim* *killkike* *killjew* *kiljew* *hatejew* gasjew *gasjews* burnjew *burnjews* *ovenjew*
	*jewslay* *jewkill* *jewhat* *jewburn* *jewgas* *jewhunt* *jewoven* *antisemit* *whitepride* *whitesuprem* racewar* *sigheil* *ziegheil* *heilhit* *thirdreich* *waffenss*
	*swastika* *hakenkreuz* *kuklux* kkk *polpot* *maozedong* *maotsetung* *mussolini* *saddamhus* *osamabin* *kimjongun* *kimjongil* *xijinping* *vladimirput* *donaldtrump* *joebiden*
	*khomeini* *khamenei* *taliban* *alqaeda* *hezbollah* *bokoharam* *freepalest* *freegaza* *georgefloyd* *charliekirk* *charlykirk* *andrewtate* *tedbundy* dahmer *jeffdahm* *jeffreydahm* *andersbreiv*
	*columbine* *sandyhook* uvalde *schoolshoot* *shootschool* *nineeleven* *jeffreyepst* *jeffepst* *epsteinis* diddy *pdiddy* *diddyparty* *diddler* *diddledkid* *diddlekid*
	*kidtouch* *touchkid* *kidlover* *kidfuck* *kiddyfid* *kiddiddl* *molestkid* *molestme* *childmolest* *pedobear* *pedofil* pedolov* *lolicon* *shotacon* *jailbait*
	rapeme* rapeyou* rapeher* rapekid* rapelord* iraped* *justkys* *gokys* *plskys* kysnow* kyskid* *hangyourself* *hangurself* *endyourself* *slityour* *selfharm*
	*cocaine* *fentanyl* fent *fentfr* *fentking* *percocet* *ketamine* *crackhead* *methhead* *cracksmok* *smokecrack* *smokemeth* *xanax*
	*pornking* *pornlord* *pornadd* *pornlov* *pornstar* *pornvid* *pornsite* *xvideos* *onlyfans* *miakhalifa* *lanarhoades* *johnnysins* *sashagrey* *bonnieblue* *stepsis* *stepmom* clit* *bigclit* *cervix* *vulva* *schlong* *scrotum* *testicle*
	*ballsack* *nutsack* *buttplug* *buttsex* *butthole* *buttfuck* *analsex* *analbead* *analplug* *prolapse* *deepthroat* *dickrid* *dicksuck* *dicklick* *dickeat* *suckmy* *suckdick*
	*sucksdick* *ridemydick* *eatmyass* eatass* asseat* asslick* lickmy* *milf* *cumdump* *cumbucket* *cumguzz* *cumlord* *cumslurp* *cuminme* *jerkoff* *jerkingoff*
	*fapping* wanker* *bukkake* *futanari* *femdom* *bdsm* pegme *pegmepl* *pegmeda* *pegging* *fingerer* *fingerme* *fingerbl* *breedme* *breedingtoy* *breedable* gooning* *goonedon* *gooncave*
	*spreadmy* *sexslave* *sexdoll* *sextoy* *hornyfor* *nutinme* *nutonme* pisson* *shitter* *shitstain* *slutty* *slutboy* *slutgirl* *whor3*
	*hijueputa* *malparido* *chupamela* *chupapija* *putaria* *filhodaputa* *buceta* *piroca* *punheta* *fodase* *arrombado* *viadinho* salope* *niquetamere* *filsdepute* petasse*
	*missgeburt* *scheisse* *arschgeige* *wixxer* *puttana* *porcodio* *diocane* *dioporco* *skurwysyn* *jebac* cyka* *pidoras* *dolboeb* mudak* *ebanat*
	*blyad* блять* *блядь* *ебан* ебать* *мудак* *долбоеб* *гандон* хуес* хуев* *ниггер* *гитлер* путин* *владимирпут* сталин*`

// nameWords are words of the lists that are mild enough for a name ("HellFire"), or first names.
var nameWords = []string{"hell", "damn*", "israel*", "isis", "loli"}

// insideFine are ordinary words that hold one of them.
const insideFine = `*scunthorpe* *therapist* *trappist* *snigge* *retardant* pussycat* pussywillow* *скипидар* *страхуй* milford* *heraclit* *coniglie* einigge* clitemn* clithero* cliteur* clitunno* frappement*
	*emilf* *kamilf* milfred* whittier* tahitier* rummenigge* knigge* niggeman* niggemei* niggemey* икебан* небанал* сталинград*
	nggak nggaka* nggakb* nggakj* nggakm* nggakp* nggaks* nggakt* nggaku*`

var insideWords, insideFineWords = entriesOf(insideText), entriesOf(insideFine)

// foldedWords and foldedFineWords are the longer ones with i written for l, for a name that writes one for the other ("KlLLJEWS"). In a
// shorter one the two letters meet by chance ("facilitate" would hold a word of four letters).
var foldedWords, foldedFineWords = slices.DeleteFunc(entriesOf(foldL(insideText)), func(e wordEntry) bool { return len(e.parts[0].letters) < 6 }), entriesOf(foldL(insideFine))

func foldL(text string) string { return strings.ReplaceAll(text, "l", "i") }

// disguised writes the letters of a name that stand for others: v for u, 6 for g.
var disguised = strings.NewReplacer("v", "u", "V", "U", "6", "g")

// plainLetters writes a name's letters with a mark as the plain ones, next to those of lookalikes. For names alone: in chat they would
// star ordinary words ("după", "hůře"). The Greek capitals are read as the Latin letter they are written for ("NIGGΔ").
var plainLetters = func() *strings.Replacer {
	var pairs []string
	for letter, runes := range map[string]string{
		"a": "ăąǎǟǡǻȁȃȧɑạảấầẩẫậắằẳẵặΔΛ", "b": "ƀɓḅ", "c": "ĉċƈ", "d": "ďđɗɖḍ", "e": "ĕėęěȅȇɛǝəẹẻẽếềểễệΣΞ", "f": "ƒ", "g": "ğĝġģǥǧǵɠɡḡ",
		"h": "ĥħȟḥ", "i": "ĩĭįǐǃǀɩɨỉị", "j": "ĵǰ", "k": "ķƙǩḳ", "l": "ļŀƖ", "n": "ņňŋǹɲƞṇ", "o": "ŏőơǒǫǭǿȍȏȯọỏốồổỗộớờởỡợΘΦΩ", "p": "ƥΠ",
		"r": "ŕŗřȑȓṛ", "s": "ŝșʂṣ", "t": "ţťŧƫƭțṭ", "u": "ũŭůűųưǔȕȗʉụủứừửữự", "w": "ŵ", "y": "ŷƴȳỳỵỷỹΨ", "z": "ƶȥẓ",
	} {
		for _, r := range runes {
			if pairs = append(pairs, string(r), letter); unicode.ToUpper(r) != r {
				pairs = append(pairs, string(unicode.ToUpper(r)), strings.ToUpper(letter))
			}
		}
	}
	return strings.NewReplacer(pairs...)
}()

// styledGreek are the Greek capitals that look like no Latin letter ("Ωmega", "TeamΔ").
const styledGreek = "ΔΘΛΞΠΣΦΨΩ"

// mixesAlphabets reports a name with Latin and Cyrillic or Greek letters: letters that look the same, taken to copy another name.
func mixesAlphabets(name string) bool {
	has := func(table *unicode.RangeTable) bool {
		return strings.ContainsFunc(name, func(r rune) bool { return unicode.Is(table, r) && !strings.ContainsRune(styledGreek, r) })
	}
	return has(unicode.Latin) && (has(unicode.Cyrillic) || has(unicode.Greek))
}

// BadName reports whether an account name holds a word of the chat filter's two lists (#744) or mixes alphabets. A name has no spaces,
// so its words are told by its digits and capitals ("FagKiller99"), and some words count anywhere in it (insideText), also when the
// name writes other letters for theirs (#765).
func BadName(s *lobby.Server, name string) bool {
	if mixesAlphabets(name) {
		return true
	}
	name = plainLetters.Replace(name)
	if holdsInside(disguised.Replace(name), insideWords, insideFineWords) ||
		holdsInside(foldL(strings.ToLower(name)), foldedWords, foldedFineWords) {
		return true
	}
	runes := []rune(name)
	var split, letters []rune // the name with its words apart, and without its digits
	for i, r := range runes {
		if i > 0 && (unicode.IsDigit(r) != unicode.IsDigit(runes[i-1]) || unicode.IsUpper(r) && unicode.IsLower(runes[i-1])) {
			split = append(split, ' ')
		}
		split = append(split, r)
		if !unicode.IsDigit(r) {
			letters = append(letters, r)
		}
	}
	readings := [][]chatWord{wordsOf(runes), wordsOf(split), wordsOf(letters), slices.DeleteFunc(wordsOf(capitalsApart(runes)), func(w chatWord) bool { return len(w.letters) < 3 })}
	lists := slices.DeleteFunc(slices.Concat(listOf(s, blockedWords, ChatBlockSwitch), listOf(s, starredWords, ChatStarSwitch), insideWords), func(e wordEntry) bool {
		return slices.Contains(nameWords, e.text)
	})
	for _, words := range readings {
		fine, fineInside := ordinary(words, fineWords), ordinary(words, insideFineWords)
		for i := range words {
			if !fine[i] && !fineInside[i] && holdsWord(words, i, lists) {
				return true
			}
		}
	}
	return false
}

// holdsInside reports whether one of words stands in the name and is no part of an ordinary word of fine.
func holdsInside(name string, list, fine []wordEntry) bool {
	words := wordsOf([]rune(name))
	spared, sparedInChat := ordinary(words, fine), ordinary(words, fineWords)
	for i := range words {
		if !spared[i] && !sparedInChat[i] && holdsWord(words, i, list) {
			return true
		}
	}
	return false
}

// capitalsApart is a name with a new word at the last capital of a run ("BIGFagKiller" is BIG Fag Killer).
func capitalsApart(name []rune) []rune {
	var out []rune
	for i, r := range name {
		if i > 0 && unicode.IsUpper(r) && (unicode.IsLower(name[i-1]) || i+1 < len(name) && unicode.IsLower(name[i+1])) {
			out = append(out, ' ')
		}
		out = append(out, r)
	}
	return out
}
