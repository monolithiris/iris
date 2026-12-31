// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"slices"
	"testing"
)

// Catches: the Ok / Cancel dialog STUStatescriptStateUXDialogBoxPresenter left
// unmodelled, or modelled other than as a presenter child keeping the handle in m_out_ViewModelHandle.
func TestTheOkCancelDialogIsAPresenterChild(t *testing.T) {
	t.Parallel()
	if !slices.Contains(uxPresenterChildren, "STUStatescriptStateUXDialogBoxPresenter") {
		t.Fatal("STUStatescriptStateUXDialogBoxPresenter is not a presenter child")
	}
	reg := New()
	if !reg.Models("STUStatescriptStateUXDialogBoxPresenter") {
		t.Fatal("STUStatescriptStateUXDialogBoxPresenter has no model")
	}
}
