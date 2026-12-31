// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"slices"
	"strings"
	"unicode"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/services"
)

// The word filter of text chat and whispers (#741). A line with a blocked word (a slur) reaches nobody, and its sender is told so. A
// starred word (a curse word) is shown as asterisks to each player whose "Text Profanity Filters" option for that chat is on, as the
// game's default is. The operator adds words to a list with its switch and takes words out of it with a minus sign.
const (
	// ChatBlockSwitch and ChatStarSwitch change the two lists (chatwordlist.go): words separated by commas or spaces, "-word" to take
	// one out.
	ChatBlockSwitch = "OW174_CHAT_BLOCK"
	ChatStarSwitch  = "OW174_CHAT_STAR"
)

const wordRefused = "Your message was not sent: it contains a word that is not allowed on this server."

var blockedWords, starredWords, fineWords = entriesOf(blockedText), entriesOf(starredText), entriesOf(fineText)

// The option's bytes in the saved Social block (22202, docs/CUSTOM-GAMES.md), one for each kind of chat.
var profanityByte = map[uint64]string{
	services.ChannelGeneral: "+0x9", services.ChannelMatch: "+0xA", services.ChannelTeam: "+0xB", services.ChannelGroup: "+0xC",
	services.ChannelSystemMessage: "+0x9", // the Staff room has no option of its own: General's
}

const profanityWhisper = "+0xD"

// starsFor reports whether the player's option at key hides curse words: 0 On, 1 HateSpeechOnly, 2 Off. INFERRED: the values are
// those of the client's enum PPlayerProfanitySettingChoice; a player who never saved the block has 0.
func starsFor(p *accounts.Profile, key string) bool {
	block, _ := p.Settings["+0x10D"].(jamcodec.Message)
	return jamcodec.UintAt(block, key) == 0
}

// lookalikes are the characters written for a letter, by letter.
var lookalikes = func() map[rune]rune {
	out := map[rune]rune{}
	for letter, runes := range map[rune]string{
		'a': "@4àáâãäåāаα", 'b': "8в", 'c': "çćčс", 'e': "3èéêëēеε", 'g': "9ğ", 'h': "н", 'i': "1!|ìíîïīіι", 'k': "кκ", 'l': "łľĺ", 'n': "ñńη",
		'o': "0òóôõöøōоο", 'p': "р", 's': "5$śšşѕß", 't': "7+т", 'u': "ùúûüūυ", 'x': "х", 'y': "ýÿу", 'z': "żźž",
	} {
		for _, r := range runes {
			out[r] = letter
		}
	}
	return out
}()

// letterOf is the letter that r is or stands for, in lower case, or 0. plain is false for a sign that is a letter only within a word.
func letterOf(r rune) (letter rune, plain bool) {
	if r > 0xFF00 && r < 0xFF5F { // the full-width form of an ASCII character
		r -= 0xFEE0
	}
	r = unicode.ToLower(r)
	if letter = lookalikes[r]; letter == 0 && unicode.IsLetter(r) {
		letter = r
	}
	return letter, unicode.IsLetter(r)
}

// wordEntry is a word or phrase of a list. text is how the list has it.
type wordEntry struct {
	text  string
	parts []wordPart
}

type wordPart struct {
	letters          []rune
	anyFront, anyEnd bool
}

func entriesOf(text string) []wordEntry {
	var out []wordEntry
	for _, field := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		entry := wordEntry{text: strings.ToLower(field)}
		for _, word := range strings.Split(entry.text, "_") {
			var part wordPart
			word, part.anyEnd = strings.CutSuffix(word, "*")
			word, part.anyFront = strings.CutPrefix(word, "*")
			for _, r := range word {
				if letter, _ := letterOf(r); letter != 0 {
					part.letters = append(part.letters, letter)
				}
			}
			if len(part.letters) > 0 {
				entry.parts = append(entry.parts, part)
			}
		}
		if len(entry.parts) > 0 {
			out = append(out, entry)
		}
	}
	return out
}

// chatWord is a word of a line: its letters, the runes [from, to) they stand in and which run of letters it is.
type chatWord struct {
	letters  []rune
	from, to int
	run      int
}

// wordsOf are the words a line may be read as: each run of letters, with and without the signs at its ends ("fuck!"), and letters
// written one by one ("f u c k").
func wordsOf(line []rune) []chatWord {
	var out []chatWord
	var spaced chatWord   // the single letters so far
	var spacedText []rune // and how they are written
	runs := 0
	endSpaced := func() {
		if len(spaced.letters) > 2 && !isNumber(spacedText) {
			out = append(out, spaced)
		}
		spaced, spacedText = chatWord{}, nil
	}
	for i := 0; i < len(line); {
		if letter, _ := letterOf(line[i]); letter == 0 {
			i++
			continue
		}
		run := chatWord{from: i, run: runs}
		runs++
		var letters []rune
		first, last, firstAt, lastAt := -1, -1, 0, 0 // the first and last plain letters
		for ; i < len(line); i++ {
			letter, plain := letterOf(line[i])
			if letter == 0 {
				if unicode.In(line[i], unicode.Mn, unicode.Cf) { // an accent of its own or an invisible character
					continue
				}
				break
			}
			if plain {
				if first < 0 {
					first, firstAt = len(letters), i
				}
				last, lastAt = len(letters), i
			}
			letters = append(letters, letter)
		}
		run.letters, run.to = letters, i
		number := isNumber(line[run.from:run.to])
		if number {
			run.letters = nil // it still stands between the words of a phrase
		}
		out = append(out, run)
		if !number && first >= 0 && last-first+1 < len(letters) {
			out = append(out, chatWord{letters[first : last+1], firstAt, lastAt + 1, run.run})
		}
		if len(letters) > 1 {
			endSpaced()
			continue
		}
		if len(spaced.letters) == 0 {
			spaced.from = run.from
		} else if run.from-spaced.to > 3 {
			endSpaced()
			spaced.from = run.from
		}
		spaced.letters = append(spaced.letters, letters...)
		spacedText = append(spacedText, line[run.from:run.to]...)
		spaced.to, spaced.run = run.to, -1
	}
	endSpaced()
	return out
}

// isNumber reports whether a word is a number and no letters written with digits: it has a digit and no letter, or one or
// two letters after two or more digits, a unit ("455", "900k", "944nd", "717!").
func isNumber(word []rune) bool {
	digits, letters := 0, 0
	for _, r := range word {
		switch {
		case unicode.IsDigit(r) && letters > 0:
			return false
		case unicode.IsDigit(r):
			digits++
		case unicode.IsLetter(r):
			letters++
		}
	}
	return letters == 0 && digits > 0 || letters <= 2 && digits > 1
}

// is reports whether letters are the part. A letter may be written more often than the part has it ("fuuuck"), never less ("Niger" is
// no slur).
func (p wordPart) is(letters []rune) bool {
	for from := range letters {
		if at := p.lengthIn(letters[from:]); at >= 0 && (p.anyEnd || from+at == len(letters)) {
			return true
		}
		if !p.anyFront {
			break
		}
	}
	return false
}

// lengthIn is how many of letters the part at their start takes, or -1.
func (p wordPart) lengthIn(letters []rune) int {
	at := 0
	for i := 0; i < len(p.letters); {
		letter, want, have := p.letters[i], 1, 0
		for i+want < len(p.letters) && p.letters[i+want] == letter {
			want++
		}
		for at+have < len(letters) && letters[at+have] == letter {
			have++
		}
		if have < want {
			return -1
		}
		i, at = i+want, at+have
	}
	return at
}

// find is where the entry stands in the line whose words these are: from the word at index i on.
func (e wordEntry) find(words []chatWord, i int) (from, to int, ok bool) {
	if !e.parts[0].is(words[i].letters) {
		return 0, 0, false
	}
	from, to = words[i].from, words[i].to
	run := words[i].run
	if len(e.parts) > 1 && run < 0 {
		return 0, 0, false
	}
	for _, part := range e.parts[1:] {
		run++
		next := slices.IndexFunc(words, func(w chatWord) bool { return w.run == run && part.is(w.letters) })
		if next < 0 {
			return 0, 0, false
		}
		to = words[next].to
	}
	return from, to, true
}

// listOf is a list with its switch's changes.
func listOf(s *lobby.Server, base []wordEntry, name string) []wordEntry {
	if s.Switches == nil || s.Switches(name) == "" {
		return base
	}
	list := slices.Clone(base)
	for _, entry := range entriesOf(s.Switches(name)) {
		if out, minus := strings.CutPrefix(entry.text, "-"); minus {
			list = slices.DeleteFunc(list, func(have wordEntry) bool { return strings.Trim(have.text, "*") == strings.Trim(out, "*") })
		} else {
			list = append(list, entry)
		}
	}
	return list
}

// holdsWord reports whether an entry of the list stands in the line from the word at index i on.
func holdsWord(words []chatWord, i int, list []wordEntry) bool {
	return slices.ContainsFunc(list, func(entry wordEntry) bool { _, _, ok := entry.find(words, i); return ok })
}

// ordinary reports for each word whether it is one of the ordinary words or stands in one of the ordinary phrases of fine.
func ordinary(words []chatWord, fine []wordEntry) []bool {
	out := make([]bool, len(words))
	for i := range words {
		for _, entry := range fine {
			if from, to, ok := entry.find(words, i); ok {
				for k, word := range words {
					out[k] = out[k] || word.from >= from && word.to <= to
				}
			}
		}
	}
	return out
}

// readLine reads a line: blocked when it holds a blocked word, else starred is the line with its curse words as asterisks.
func readLine(s *lobby.Server, text string) (starred string, blocked bool) {
	line := []rune(text)
	words := wordsOf(line)
	block, star := listOf(s, blockedWords, ChatBlockSwitch), listOf(s, starredWords, ChatStarSwitch)
	shown := slices.Clone(line)
	fine := ordinary(words, fineWords)
	for i := range words {
		if fine[i] {
			continue
		}
		if holdsWord(words, i, block) {
			return "", true
		}
		starWord(shown, words, i, star)
	}
	return string(shown), false
}

// starWord writes asterisks over the entries of list that start at words[i].
func starWord(shown []rune, words []chatWord, i int, list []wordEntry) {
	for _, entry := range list {
		if from, to, ok := entry.find(words, i); ok {
			for k := from; k < to; k++ {
				shown[k] = '*'
			}
		}
	}
}

// maskedRunes is the most of a text masked keeps: these texts come with no limit, and they are read under the lobby's lock. HYPOTHESIS:
// a server bound, the client's own limits were not read.
const maskedRunes = 1024

// masked is a text of a custom room or a group with the words of both lists as asterisks (#750). Everyone gets the same text, so no
// player's option counts, and it is not refused: the client shows no answer, and it names each new room after its player.
func masked(s *lobby.Server, text string) string {
	shown := []rune(lobby.CutText(text, maskedRunes))
	words := wordsOf(shown)
	fine := ordinary(words, fineWords)
	list := slices.Concat(listOf(s, blockedWords, ChatBlockSwitch), listOf(s, starredWords, ChatStarSwitch))
	for i := range words {
		if !fine[i] {
			starWord(shown, words, i, list)
		}
	}
	return string(shown)
}

// roomDescription is the field of a room's settings with its description.
const roomDescription = "+0x218"

// maskDescription masks the description in a room's settings.
func maskDescription(s *lobby.Server, settings jamcodec.Message) {
	if text := jamcodec.StringAt(settings, roomDescription); text != "" {
		settings[roomDescription] = masked(s, text)
	}
}

// refuseWords tells the sender of a line with a blocked word that it was not sent. The log has no text.
func refuseWords(sess *lobby.Session, where string) {
	sess.Send(jamgroups.ChatIn, 20400, services.SystemLine(wordRefused))
	sess.Logf("[%s] %s used a blocked word, not delivered", where, sess.Account().Name)
}

// deliverChat sends a player's line to the members of its channel, starred for those whose option says so.
func deliverChat(s *lobby.Server, members []*accounts.Account, channel content.Message, sender *accounts.Account, text, starred string, flags int) {
	key := profanityByte[jamcodec.UintAt(channel, "+0x10")]
	var clear, stars []*accounts.Account
	for _, member := range members {
		if text != starred && starsFor(member.Profile, key) {
			stars = append(stars, member)
		} else {
			clear = append(clear, member)
		}
	}
	send := func(to []*accounts.Account, text string) {
		message := s.Social.ChatMessage(channel, sender, text, flags)
		if sender.Profile.GMMode && isStaff(s, sender) {
			deliverAsGM(s, to, message, sender)
		} else {
			deliver(s, to, message, sender.ID)
		}
	}
	send(clear, text)
	send(stars, starred)
}
