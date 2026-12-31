// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package launcher

import (
	"debug/pe"
	"encoding/binary"
	"fmt"
)

const imageFileDLL = 0x2000

// ExportRVA is the offset from the image base of the named export of a 64-bit PE DLL file. The file is only read; the
// function's address in the game is the DLL's base address there plus this offset.
func ExportRVA(path, name string) (uint32, error) {
	f, err := pe.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	oh, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok || f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		return 0, fmt.Errorf("%s is not a 64-bit image", path)
	}
	if f.Characteristics&imageFileDLL == 0 {
		return 0, fmt.Errorf("%s is not a DLL", path)
	}
	dir := oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_EXPORT]
	if dir.VirtualAddress == 0 || dir.Size < 40 {
		return 0, fmt.Errorf("%s exports nothing", path)
	}
	// Each table of the export directory is read from the section it lies in.
	sections := make([][]byte, len(f.Sections))
	for i, s := range f.Sections {
		if sections[i], err = s.Data(); err != nil {
			return 0, err
		}
	}
	at := func(rva, n uint32) ([]byte, bool) {
		for i, s := range f.Sections {
			if rva >= s.VirtualAddress {
				off := rva - s.VirtualAddress
				if uint64(off)+uint64(n) <= uint64(len(sections[i])) {
					return sections[i][off : off+n], true
				}
			}
		}
		return nil, false
	}
	table, ok := at(dir.VirtualAddress, 40)
	if !ok {
		return 0, fmt.Errorf("%s: the export directory is not in the file", path)
	}
	names := binary.LittleEndian.Uint32(table[24:])
	functions := binary.LittleEndian.Uint32(table[28:])
	nameTable := binary.LittleEndian.Uint32(table[32:])
	ordinalTable := binary.LittleEndian.Uint32(table[36:])
	if names > 1<<16 {
		return 0, fmt.Errorf("%s: %d export names", path, names)
	}
	for i := uint32(0); i < names; i++ {
		pointer, ok := at(nameTable+4*i, 4)
		if !ok {
			return 0, fmt.Errorf("%s: the export name table is cut short", path)
		}
		text, ok := cString(at, binary.LittleEndian.Uint32(pointer), 256)
		if !ok || text != name {
			continue
		}
		ordinal, ok := at(ordinalTable+2*i, 2)
		if !ok {
			return 0, fmt.Errorf("%s: the export ordinal table is cut short", path)
		}
		function, ok := at(functions+4*uint32(binary.LittleEndian.Uint16(ordinal)), 4)
		if !ok {
			return 0, fmt.Errorf("%s: the export address table is cut short", path)
		}
		rva := binary.LittleEndian.Uint32(function)
		if rva >= dir.VirtualAddress && rva < dir.VirtualAddress+dir.Size {
			return 0, fmt.Errorf("%s: %s is forwarded to another DLL", path, name)
		}
		return rva, nil
	}
	return 0, fmt.Errorf("%s does not export %s", path, name)
}

// cString reads a NUL-terminated string of at most max bytes, one byte at a time through at.
func cString(at func(rva, n uint32) ([]byte, bool), rva uint32, max int) (string, bool) {
	var out []byte
	for i := 0; i < max; i++ {
		b, ok := at(rva+uint32(i), 1)
		if !ok {
			return "", false
		}
		if b[0] == 0 {
			return string(out), true
		}
		out = append(out, b[0])
	}
	return "", false
}
