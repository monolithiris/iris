// Command chunkdump prints the raw view of a map chunk asset (0DD): its header (map placeable data header: u32 count,
// u32 instance data offset, u32 placeable offset, u32 unknown) and every statescript graph (058...) and entity definition
// (040...) GUID in its bytes, with the byte offset it sits at.
//
//	chunkdump <guid|TTT:IDX> [hex [offset-hex]] one asset; "hex" adds a hex dump (768 bytes) from the placeable offset or
//	                                              the given offset
//	chunkdump -kind K every map chunk of kind K (hex, the GUID's bits 32..47): size, header,
//	                                              graph and entity counts
//	chunkdump -maps every asset of type 0x800 with the u64 at its offset 0xF0
//
// Run from the repository root: python tools/go.py run ./tools/chunkdump ARGS. Needs an install (OW_INSTALL or
// OW_CLIENT_EXE).
package main

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"

	"openwatch/internal/casc"
	"openwatch/internal/game/gamedata"
	"openwatch/tools/internal/gameload"
)

func refs(raw []byte) (g, e []string) {
	for i := 0; i+8 <= len(raw); i++ {
		v := binary.LittleEndian.Uint64(raw[i:])
		switch v >> 48 {
		case 0x0580:
			if v>>32 != 0x05800000 || v&0xFFFFFFFF == 0 {
				continue
			}
			g = append(g, fmt.Sprintf("@%X:%016X", i, v))
		case 0x0400:
			if v&0xFFFFFFFF != 0 && v>>32 == 0x04000000 {
				e = append(e, fmt.Sprintf("@%X:%016X", i, v))
			}
		}
	}
	return
}

func main() {
	a := os.Args[1:]
	if len(a) == 0 {
		fmt.Println("usage: chunkdump <guid|TTT:IDX> [hex [off]] | -kind K | -maps")
		return
	}
	src, err := gameload.Source()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	switch {
	case len(a) == 1 && a[0] == "-maps":
		maps(src)
	case len(a) == 2 && a[0] == "-kind":
		kind(src, a[1])
	default:
		one(src, a)
	}
}

func maps(src *gamedata.Source) {
	for _, g := range src.OfType(0x800) {
		raw, err := src.Open(g)
		if err != nil || len(raw) < 0xF8 {
			continue
		}
		fmt.Printf("%016X %016X\n", g, binary.LittleEndian.Uint64(raw[0xF0:]))
	}
}

func kind(src *gamedata.Source, arg string) {
	k, _ := strconv.ParseUint(arg, 16, 16)
	for _, g := range src.OfType(0xDD0) {
		if g>>32&0xFFFF != k {
			continue
		}
		raw, err := src.Open(g)
		if err != nil || len(raw) < 16 {
			fmt.Printf("%016X err %v\n", g, err)
			continue
		}
		gr, en := refs(raw)
		fmt.Printf("%016X size %d count %d inst %X plc %X graphs %d ents %d\n", g, len(raw), binary.LittleEndian.Uint32(raw), binary.LittleEndian.Uint32(raw[4:]), binary.LittleEndian.Uint32(raw[8:]), len(gr), len(en))
	}
}

func one(src *gamedata.Source, a []string) {
	g, err := gameload.ResolveGUID(src, a[0])
	if err != nil {
		fmt.Println(a[0], "error:", err)
		return
	}
	raw, err := src.Open(g)
	if err != nil {
		fmt.Println(a[0], "error: not found:", err)
		return
	}
	if len(raw) < 16 {
		fmt.Printf("%016X is only %d bytes (type %03X): no chunk header\n", g, len(raw), casc.AssetType(g))
		return
	}
	gr, en := refs(raw)
	fmt.Printf("size %d count %d inst %X plc %X unk %X\ngraphs %v\nents %v\n", len(raw), binary.LittleEndian.Uint32(raw), binary.LittleEndian.Uint32(raw[4:]), binary.LittleEndian.Uint32(raw[8:]), binary.LittleEndian.Uint32(raw[12:]), gr, en)
	if len(a) > 1 {
		off := int(binary.LittleEndian.Uint32(raw[8:]))
		if len(a) > 2 {
			o, _ := strconv.ParseUint(a[2], 16, 32)
			off = int(o)
		}
		if off < 0 || off > len(raw) {
			fmt.Printf("offset %X is outside the %d bytes\n", off, len(raw))
			return
		}
		n := len(raw) - off
		if n > 768 {
			n = 768
		}
		fmt.Print(hex.Dump(raw[off : off+n]))
	}
}
