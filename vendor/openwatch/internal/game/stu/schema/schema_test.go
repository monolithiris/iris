// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package schema

import (
	"testing"

	"openwatch/internal/game/stu/stuname"
)

// Catches: a regenerated or replaced type table that loses expected field definitions (types, array flags, and float
// defaults), causing a graph node to read a field as absent or with the wrong type.
func TestPCReflectionCorrectionsSurviveSchemaRegeneration(t *testing.T) {
	t.Parallel()
	r, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	// Verify expected schema field types, array flags, and default values.
	for _, want := range []struct {
		class, hash uint32
		typ         string
		array       bool
		def         any
	}{
		{stuname.STUStatescriptStateAttachHash, stuname.M_attachFromCurrentPositionHash, "STUConfigVar", false, nil},
		{stuname.STUUnlockHash, stuname.M_productIdHash, "long", false, nil},
		{stuname.STUUnlockHash, stuname.M_licenseIdHash, "long", false, nil},
		{stuname.STUAnimCreatePostProcessIK_FootHash, stuname.M_clampFootAngleHash, "float", false, float64(45)},
		{stuname.STUSoundHash, stuname.M_whizByMillisecondsToPositionHash, "float", false, float64(150)},
		{stuname.STUSoundHash, stuname.M_loadWEMModeHash, "STUSoundWEMLoadMode", false, float64(0)},
		{stuname.STURulesetQueueHash, stuname.M_secondaryUpdateRatingsHash, "teStructuredDataAssetRef<" + stuname.STUExtendedRankData + ">", true, nil},
	} {
		c, ok := r.ByHash(want.class)
		if !ok {
			t.Fatalf("missing PC class %08X", want.class)
		}
		found := false
		for _, f := range r.Fields(c) {
			if f.Hash != want.hash {
				continue
			}
			found = true
			if f.Type != want.typ || f.Array != want.array || f.Default != want.def {
				t.Errorf("%s.%08X: type=%s array=%v default=%v", c.Name, f.Hash, f.Type, f.Array, f.Default)
			}
		}
		if !found {
			t.Errorf("missing PC field %08X.%08X", want.class, want.hash)
		}
	}
}
