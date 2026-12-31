// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stats

import "testing"

const (
	testRatioBest uint64 = 0x0860000000000378
	testRatio     uint64 = 0x0860000000000218
	testHits      uint64 = 0x0860000000000216
	testShots     uint64 = 0x0860000000000217
)

type testRatioSource struct{ testSource }

func (testRatioSource) StatRatioBests() map[uint64]uint64 {
	return map[uint64]uint64{testRatioBest: testRatio}
}

func (testRatioSource) Derivation(stat uint64) (int, uint64, uint64, bool) {
	return 1, testHits, testShots, stat == testRatio
}

func TestRatioBestDoesNotSaveARawHitCount(t *testing.T) {
	source := testRatioSource{careerSource()}
	source.kinds[testRatioBest] = [2]int{1, 2}
	r := NewRecordOf(NewTable(source))
	r.Add(testRatioBest, 69)
	_, bests, _ := r.Career()
	if got, ok := bests[testRatioBest]; ok {
		t.Errorf("saved a raw hit count as a best ratio: %v", got)
	}
}

func TestRatioBestUsesEachHerosPrimaryAndSecondarySamples(t *testing.T) {
	source := testRatioSource{careerSource()}
	source.kinds[testRatioBest] = [2]int{1, 2}
	const first, second = 1, 2
	r := NewRecordOf(NewTable(source))
	r.PlayAs(first)
	r.Add(testRatioBest, 3)
	r.AddSecondary(testRatioBest, 5)
	r.AddSecondary(testRatioBest, -1)

	r.PlayAs(second)
	r.AddSecondary(testRatioBest, 2)
	r.Add(testRatioBest, 1)
	r.Add(testRatioBest, -1)

	for _, test := range []struct {
		record *Record
		want   float64
	}{
		{r.OfHero(first), 0.75},
		{r.OfHero(second), 0},
		{r, 0.5},
	} {
		_, bests, _ := test.record.Career()
		if got, ok := bests[testRatioBest]; !ok || got != test.want {
			t.Errorf("best ratio = %v (present %v), want %v", got, ok, test.want)
		}
	}
}

func TestRatioBestCanUseTheAuthoredTotalWhenNoRatioSamplesWereTracked(t *testing.T) {
	source := testRatioSource{careerSource()}
	source.kinds[testRatioBest] = [2]int{1, 2}
	r := NewRecordOf(NewTable(source))
	r.Add(testHits, 2)
	r.Add(testShots, 5)
	_, bests, _ := r.Career()
	if got := bests[testRatioBest]; got != 0.4 {
		t.Errorf("best ratio = %v, want 0.4", got)
	}
}
