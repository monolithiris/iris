// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"strings"
)

const (
	logTailBytes = 1 << 20 // how much of the file's end is read
	logTextMax   = 1000    // characters of a line that are shown
)

var (
	logTime = regexp.MustCompile(`^(\d\d:\d\d:\d\d(?:\.\d{3})?) `)
	longHex = regexp.MustCompile(`[0-9A-Fa-f]{32,}`)
)

type logLine struct {
	Time  string `json:"time"`
	Level string `json:"level"` // info or warn
	Text  string `json:"text"`
}

func (srv *Server) logTail(args map[string]string) (any, error) {
	limit, err := limitArg(args["limit"])
	if err != nil {
		return nil, err
	}
	level := word(args["level"])
	if level != "" && level != "info" && level != "warn" {
		return nil, fmt.Errorf("level is %q, not info or warn", args["level"])
	}
	end, err := fileEnd(srv.logFile, logTailBytes)
	if err != nil {
		return nil, fmt.Errorf("the server's log: %w", err)
	}
	return map[string][]logLine{"lines": logLines(end, limit, level == "warn")}, nil
}

// fileEnd is the end of a file in whole lines, at most most bytes; nothing for a file that is not there.
func fileEnd(path string, most int64) ([]byte, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) || path == "" {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	from := max(0, info.Size()-most)
	end, err := io.ReadAll(io.NewSectionReader(f, from, most))
	if err != nil {
		return nil, err
	}
	if from > 0 { // the first line began before the part that was read
		_, end, _ = bytes.Cut(end, []byte("\n"))
	}
	return end, nil
}

// logLines are the last limit lines of a log, or of its warnings, oldest first.
func logLines(log []byte, limit int, warnings bool) []logLine {
	lines := []logLine{}
	if len(log) == 0 {
		return lines
	}
	for raw := range strings.SplitSeq(strings.TrimSuffix(string(log), "\n"), "\n") {
		line := logLine{Level: "info", Text: strings.TrimSuffix(raw, "\r")}
		if at := logTime.FindStringSubmatch(line.Text); at != nil {
			line.Time, line.Text = at[1], line.Text[len(at[0]):]
		}
		if text, warned := strings.CutPrefix(line.Text, "! "); warned {
			line.Level, line.Text = "warn", text
		}
		if warnings && line.Level != "warn" {
			continue
		}
		lines = append(lines, line)
	}
	lines = lines[max(0, len(lines)-limit):]
	for i := range lines {
		text := longHex.ReplaceAllString(lines[i].Text, "[hidden]") // before the cut, which could leave a part of a key
		if runes := []rune(text); len(runes) > logTextMax {
			text = string(runes[:logTextMax]) + "..."
		}
		lines[i].Text = text
	}
	return lines
}
