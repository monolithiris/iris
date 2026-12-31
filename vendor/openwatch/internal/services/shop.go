// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package services is the lobby's game logic: the shop, loot boxes and the social side (friends, parties,
// groups). Each service works on profiles and leaves saving them and telling the client to its caller.
package services

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
)

// The cosmetic shop.
//
// Prices are the list entries' +0x14 field (+0x10 is an unlock level, not a price). League items cost league
// tokens, golden weapons cost competitive points, everything else costs credits. A paired team skin
// comes with its home or away partner. The caller saves the profile and notifies the client.

// ShopError is a rejected request with a stable code and a status.
type ShopError struct {
	Code    string
	Message string
	Status  int
}

func (e *ShopError) Error() string { return e.Message }

func shopErr(code, message string, status int) *ShopError {
	return &ShopError{Code: code, Message: message, Status: status}
}

// Currencies a purchase can be paid in.
const (
	Credits      = "credits"
	CompPoints   = "comp_points"
	LeagueTokens = "league_tokens"
)

func currencyFor(u *catalog.Unlock) string {
	for _, c := range u.Categories {
		if c == "OWL" {
			return LeagueTokens
		}
	}
	if u.Type == "WeaponSkin" {
		return CompPoints
	}
	return Credits
}

// Product is the shop's offer for an item.
type Product struct {
	GUID     string `json:"guid"`
	Hero     string `json:"hero"`
	Type     string `json:"type"`
	Rarity   string `json:"rarity"`
	Price    int    `json:"price"`
	Currency string `json:"currency"`

	guid uint64
}

// Receipt says what a purchase cost and what came with it: "Also" lists the other skin of a team skin pair.
type Receipt struct {
	GUID     string   `json:"guid"`
	Price    int      `json:"price"`
	Currency string   `json:"currency"`
	Also     []string `json:"also"`
}

// ShopService sells items.
type ShopService struct {
	collection *content.Collection
	items      *catalog.ItemDB
	mu         sync.Mutex // one purchase at a time
	products   map[uint64]*Product
}

// NewShopService reads the products from the collection's store entries.
func NewShopService(collection *content.Collection, items *catalog.ItemDB) *ShopService {
	s := &ShopService{collection: collection, items: items, products: map[uint64]*Product{}}
	for _, guid := range collection.StoreGUIDs() {
		entry, _ := collection.StoreEntry(guid)
		unlock := items.Get(guid)
		price, isInt := jamcodec.Int(entry["+0x14"])
		if unlock == nil || !isInt || price <= 0 {
			continue
		}
		s.products[guid] = &Product{
			GUID: fmt.Sprintf("0x%016X", guid), Hero: unlock.Hero, Type: unlock.Type,
			Rarity: unlock.Rarity, Price: int(price), Currency: currencyFor(unlock), guid: guid,
		}
	}
	return s
}

// Product is the shop's offer for an item, if any.
func (s *ShopService) Product(guid uint64) (Product, bool) {
	p, ok := s.products[guid]
	if !ok {
		return Product{}, false
	}
	return *p, true
}

func balance(p *accounts.Profile, currency string) *int {
	switch currency {
	case LeagueTokens:
		return &p.LeagueTokens
	case CompPoints:
		return &p.CompPoints
	}
	return &p.Credits
}

// Purchase checks the product, charges its price, and adds it to the profile's unlocks. guid is a number or
// text like "0x0250...". Any error is a *ShopError.
func (s *ShopService) Purchase(p *accounts.Profile, guid any) (Receipt, error) {
	id, err := parseItemGUID(guid)
	if err != nil {
		return Receipt{}, err
	}
	product, ok := s.products[id]
	if !ok {
		return Receipt{}, shopErr("not_purchasable", "This item is not available for purchase.", 400)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.UnlockAll || s.collection.Owns(p, id) {
		return Receipt{}, shopErr("already_owned", "You already have this item.", 409)
	}
	funds := balance(p, product.Currency)
	if *funds < product.Price {
		return Receipt{}, shopErr("insufficient_balance", "Not enough funds.", 409)
	}
	*funds -= product.Price
	also := []string{}
	if pair, ok := s.items.TeamSkinPairs[id]; ok && !s.collection.Owns(p, pair) {
		also = append(also, fmt.Sprintf("0x%016X", pair))
	}
	p.UnlockedItems = append(append([]any(nil), p.UnlockedItems...), product.GUID)
	for _, a := range also {
		p.UnlockedItems = append(p.UnlockedItems, a)
	}
	return Receipt{GUID: product.GUID, Price: product.Price, Currency: product.Currency, Also: also}, nil
}

// AddMissingPairs gives the partners of owned team skins bought before the pairs came with them.
func (s *ShopService) AddMissingPairs(p *accounts.Profile) []uint64 {
	if p.UnlockAll {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	owned := s.collection.OwnedSet(p)
	have := p.UnlockedGUIDs()
	guids := make([]uint64, 0, len(have))
	for g := range have {
		guids = append(guids, g)
	}
	sort.Slice(guids, func(i, j int) bool { return guids[i] < guids[j] })
	var added []uint64
	for _, guid := range guids {
		if pair, ok := s.items.TeamSkinPairs[guid]; ok && !owned[pair] {
			owned[pair] = true
			added = append(added, pair)
		}
	}
	items := append([]any(nil), p.UnlockedItems...)
	for _, g := range added {
		items = append(items, fmt.Sprintf("0x%016X", g))
	}
	p.UnlockedItems = items
	return added
}

// parseItemGUID reads an item GUID given as a number or as text like "0x0250...".
func parseItemGUID(value any) (uint64, error) {
	invalid := shopErr("invalid_input", "Invalid item identifier.", 400)
	var guid uint64
	switch v := value.(type) {
	case string:
		u, err := strconv.ParseUint(strings.TrimSpace(v), 0, 64)
		if err != nil {
			return 0, invalid
		}
		guid = u
	case json.Number:
		u, err := strconv.ParseUint(v.String(), 10, 64)
		if err != nil {
			return 0, invalid
		}
		guid = u
	case bool, float64, float32, nil:
		return 0, invalid
	default:
		n, ok := jamcodec.Uint(v)
		if !ok {
			return 0, invalid
		}
		guid = n
	}
	if guid == 0 {
		return 0, invalid
	}
	return guid, nil
}
