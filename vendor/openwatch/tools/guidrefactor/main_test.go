package main

import (
	"testing"

	"openwatch/internal/casc"
)

// Catches: the generator's copy of casc.AssetType drifting from casc's, which would file rows under the wrong kind.
func TestAssetTypeIsCascs(t *testing.T) {
	for typ := uint16(1); typ <= 0xFFF; typ++ {
		guid := casc.AssetGUID(typ, 0x1234)
		if got, want := assetType(guid), casc.AssetType(guid); got != want {
			t.Fatalf("assetType(%016X) = %03X, casc.AssetType = %03X", guid, got, want)
		}
	}
}
