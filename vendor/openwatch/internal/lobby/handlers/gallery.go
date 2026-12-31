// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/rewards"
	"openwatch/internal/services"
)

// RewardsHooks connects the lobby handlers (loot-box auto-refill and the .redeem
// chat command) to the server's non-commercial rewards and economy state.
type RewardsHooks struct {
	// AutoRefill reports whether opening a loot box refills low stock (true in
	// sandbox mode, false in progression mode). Nil defaults to true (sandbox).
	AutoRefill func() bool
	// RedeemCode redeems a code for account and returns the grants to apply.
	// It runs while the lobby server's state lock is already held, so it MUST
	// NOT acquire lobby.Server.LockState().
	RedeemCode func(account, code string) (rewards.Grants, error)
	// RollbackRedeem optionally reverses a redemption if saving the player's
	// profile fails after RedeemCode succeeded.
	RollbackRedeem func(account, code string)
}

var (
	rewardsHooksMu sync.RWMutex
	rewardsHooks   = map[*lobby.Server]RewardsHooks{}
)

// SetRewardsHooks registers rewards and economy hooks for lobby server s.
// Call the returned clear function when stopping s (or in test cleanup).
func SetRewardsHooks(s *lobby.Server, h RewardsHooks) (clear func()) {
	if s == nil {
		return func() {}
	}
	rewardsHooksMu.Lock()
	rewardsHooks[s] = h
	rewardsHooksMu.Unlock()
	return func() {
		rewardsHooksMu.Lock()
		delete(rewardsHooks, s)
		rewardsHooksMu.Unlock()
	}
}

func rewardsHooksOf(s *lobby.Server) RewardsHooks {
	if s == nil {
		return RewardsHooks{}
	}
	rewardsHooksMu.RLock()
	defer rewardsHooksMu.RUnlock()
	return rewardsHooks[s]
}

func autoRefill(s *lobby.Server) bool {
	if fn := rewardsHooksOf(s).AutoRefill; fn != nil {
		return fn()
	}
	return true
}

// Loot boxes, equipping items and buying them.

func registerGallery(s *lobby.Server) {
	r := s.Router
	r.Add(jamgroups.ProgressionOut, 24201, openBox)
	r.Add(jamgroups.ProgressionOut, 24202, boxReported)
	r.AddFanOut(jamgroups.GalleryOut, 24500, equip) // an icon goes to the party and the friends
	r.AddBulk(jamgroups.GalleryOut, 24501, itemSeen)
	r.Add(jamgroups.GalleryOut, 24502, allSeen)
	r.Add(jamgroups.ProgressionOut, 24203, progressionPurchase)
}

// boxReported: at the end of a box's reveal the client reports the box and what it took out of it. Nothing is owed
// back.
func boxReported(sess *lobby.Session, value jamcodec.Message) {
	report := jamcodec.MessageAt(value, "+0x78")
	sess.Logf("[<<<] The client's report of an opened box: %d items", len(jamcodec.ListAt(report, "+0x10")))
}

// allSeen: the gallery marked every item seen. The hero catalog marks every owned item seen, so it goes again.
func allSeen(sess *lobby.Session, _ jamcodec.Message) {
	sess.Send(jamgroups.HeroCatalog, 24900, sess.Server.Content.Collection.HeroCatalog(sess.Profile()))
	sess.Logf("[>>>] Hero catalog again: every owned item seen")
}

func openBox(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	boxID, err := services.BoxIDFromRequest(value)
	if err != nil {
		sess.Logf("[<<<] %v", err)
		return
	}
	profile := sess.Profile()
	opening := s.Loot.Open(boxID, profile, autoRefill(s))
	sess.Save()
	sess.Send(jamgroups.ProgressionIn, 24305, services.BoxResultMessage([2]uint64{boxID, 0}, opening.Drops))
	sess.Send(jamgroups.ProgressionIn, 24307, content.Message{"+0x78": profile.Credits})
	var descriptions []string
	for _, d := range opening.Drops {
		if d.IsCredit {
			descriptions = append(descriptions, fmt.Sprintf("%d credits", d.Amount))
			continue
		}
		description := s.Items.Describe(d.Unlock)
		if d.Duplicate {
			description += fmt.Sprintf(" (dup +%d)", d.Credits)
		}
		descriptions = append(descriptions, description)
	}
	sess.Logf("[>>>] Opened %s box #%d: %s", opening.BoxName, boxID, strings.Join(descriptions, "; "))
	ProfileChanged(s, sess.Account().ID) // its items may make 50 of one hero
}

func equip(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	hero := jamcodec.UintAt(value, "+0x78")
	guid := jamcodec.UintAt(value, "+0x80")
	slot := int(jamcodec.IntAt(value, "+0x88"))
	profile := sess.Profile()
	if !s.Content.Collection.Equip(profile, hero, guid, slot) {
		sess.Logf("[<<<] Equip %s on 0x%X slot %d: unknown slot", s.Items.Describe(guid), hero, slot)
		return
	}
	sess.SaveLater()
	sess.Send(jamgroups.HeroCatalog, 24902, content.Message{"+0x78": hero, "+0x80": guid, "+0x88": slot})
	if hero == 0 || isIcon(s, guid) {
		CardChanged(s, sess.Account())
	}
	target := "account"
	if hero != 0 {
		target = s.Items.HeroName(hero)
	}
	sess.Logf("[>>>] Equipped %s (%s, slot %d)", s.Items.Describe(guid), target, slot)
	if hero != 0 && s.Game != nil {
		// In a match the hero select's skin button equips through here and picks nothing again.
		ctx, cancel := hostContext(sess.Server)
		defer cancel()
		skin := s.Content.Collection.Skin(profile, hero)
		if _, err := s.Game.SkinChanged(ctx, sess.Account().ID, hero, skin); err != nil {
			sess.Warnf("[!] The game server did not take the skin: %v", err)
		}
	}
}

// CardChanged shows a player's card (its icon, border, level and name) again to its own client, its party and its friends. The caller
// holds the state lock.
func CardChanged(s *lobby.Server, account *accounts.Account) {
	if sess := s.SessionOf(account.ID); sess != nil && sess.LoggedIn() {
		record := s.Content.Player.Record(account.Profile, sess.Ident())
		sess.Send(jamgroups.InConnect, 20502, content.Message{"+0x78": record})
	}
	if party := s.Social.PartyIfAny(account); party != nil { // an offline player has none
		s.NotifyParty(party)
	}
	s.NotifyFriends(account)
}

func isIcon(s *lobby.Server, guid uint64) bool {
	item := s.Items.Get(guid)
	return item != nil && item.Type == "Icon"
}

// itemSeen: the player looked at an item marked new. The client clears the mark itself and needs no answer; it
// sends these in bursts of hundreds when a gallery page opens. They count against the bulk bucket (AddBulk): on the
// request bound, a few gallery pages dropped 2,000 and closed the connection (live 2026-11-27).
func itemSeen(*lobby.Session, jamcodec.Message) {}

func progressionPurchase(sess *lobby.Session, value jamcodec.Message) {
	Purchase(sess, jamcodec.UintAt(value, "+0x78"))
}

// Purchase buys an item: it charges the profile, saves it, and tells the client the new state.
func Purchase(sess *lobby.Session, guid uint64) {
	s := sess.Server
	account := sess.Account()
	profile := account.Profile.Clone() // a refused purchase must not touch the live profile
	receipt, err := s.Shop.Purchase(profile, guid)
	if err != nil {
		var refused *services.ShopError
		if errors.As(err, &refused) {
			sess.Logf("[<<<] Purchase %s refused: %v", s.Items.Describe(guid), err)
		} else {
			sess.Warnf("[!] Purchase failed: %v", err)
		}
		return
	}
	account.Profile = profile
	sess.Save()

	var also []uint64
	for _, pair := range receipt.Also { // the other skin of a team skin pair
		if n, ok := parseGUIDText(pair); ok {
			also = append(also, n)
		}
	}
	c := s.Content.Collection
	sess.SendMsg(c.UnlockBought(guid))
	for _, pair := range also {
		sess.SendMsg(c.UnlockGranted(pair))
	}
	// 24300 carries all three balances. A credits-only update would leave the league token and competitive point
	// counters stale.
	sess.Send(jamgroups.ProgressionIn, 24300, c.Progression(profile))
	balance := map[string]int{services.Credits: profile.Credits, services.CompPoints: profile.CompPoints, services.LeagueTokens: profile.LeagueTokens}[receipt.Currency]
	sess.Logf("[>>>] Purchased %s for %d %s, balance %d", s.Items.Describe(guid), receipt.Price, receipt.Currency, balance)
	for _, pair := range also {
		sess.Logf("[>>>] Came with it: %s", s.Items.Describe(pair))
	}
	ProfileChanged(s, account.ID) // the item may make 50 of one hero
}

func parseGUIDText(text string) (uint64, bool) {
	n, err := parseHex(strings.TrimPrefix(text, "0x"))
	return n, err == nil
}

// parseHex reads a hexadecimal number written without a prefix.
func parseHex(text string) (uint64, error) { return strconv.ParseUint(text, 16, 64) }
