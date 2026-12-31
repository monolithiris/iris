// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"bytes"
	"compress/flate"
	"io"
	"runtime"
	"sync"
)

// packRecords replaces each record's JSON with its compressed form (a graph's JSON is read again only when the graph is
// first asked for, and flate takes it to a tenth).
func packRecords[K comparable](records map[K][]byte) error {
	type item struct {
		index K
		text  []byte
	}
	jobs := make(chan item)
	var mu sync.Mutex
	var first error
	var wg sync.WaitGroup
	for w := 0; w < min(runtime.NumCPU(), 8); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var buf bytes.Buffer
			fw, _ := flate.NewWriter(&buf, flate.BestSpeed)
			for j := range jobs {
				buf.Reset()
				fw.Reset(&buf)
				_, err := fw.Write(j.text)
				if err == nil {
					err = fw.Close()
				}
				mu.Lock()
				if err != nil && first == nil {
					first = err
				}
				records[j.index] = bytes.Clone(buf.Bytes())
				mu.Unlock()
			}
		}()
	}
	work := make([]item, 0, len(records))
	for index, text := range records {
		work = append(work, item{index, text})
	}
	for _, j := range work {
		jobs <- j
	}
	close(jobs)
	wg.Wait()
	return first
}

func unpackRecord(packed []byte) ([]byte, error) {
	return io.ReadAll(flate.NewReader(bytes.NewReader(packed)))
}
