package gta

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	SectorSize   = 2048
	miniLZOMagic = 0x67A3A1CE
)

var (
	ErrInvalidImgHeader       = errors.New("invalid IMG archive header")
	ErrImgOutOfBounds         = errors.New("IMG entry out of bounds")
	ErrUnsupportedCompression = errors.New("unsupported miniLZO compressed IMG entry")
)

// ImgEntry describes a single archived file inside a GTA IMG v1/v2 archive.
type ImgEntry struct {
	Name          string
	OffsetSectors uint32
	SizeSectors   uint32
}

// ImgArchive provides O(1) case-insensitive lookup over a GTA IMG v1/v2 archive.
type ImgArchive struct {
	data    []byte
	entries []ImgEntry
	index   map[string]int
}

// OpenImgArchive opens a VER2 or v1 (.dir + .img) archive from disk.
func OpenImgArchive(path string) (*ImgArchive, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) >= 4 && string(data[:4]) == "VER2" {
		return ParseImgBytes(data)
	}
	dirPath := strings.TrimSuffix(path, filepath.Ext(path)) + ".dir"
	dirBytes, err := os.ReadFile(dirPath)
	if err != nil {
		return nil, fmt.Errorf("%w: missing VER2 magic and sibling .dir", ErrInvalidImgHeader)
	}
	return parseImgV1(data, dirBytes), nil
}

// ParseImgBytes parses an in-memory VER2 IMG archive.
func ParseImgBytes(data []byte) (*ImgArchive, error) {
	if len(data) < 8 || string(data[:4]) != "VER2" {
		return nil, ErrInvalidImgHeader
	}
	count := uint64(binary.LittleEndian.Uint32(data[4:8]))
	headerEnd := 8 + count*32
	if count > uint64(len(data))/32 || headerEnd > uint64(len(data)) {
		return nil, ErrImgOutOfBounds
	}
	entries := make([]ImgEntry, 0, count)
	idx := make(map[string]int, count)
	for i := uint64(0); i < count; i++ {
		off := 8 + i*32
		offsetSec := binary.LittleEndian.Uint32(data[off : off+4])
		streamSz := uint32(binary.LittleEndian.Uint16(data[off+4 : off+6]))
		archSz := uint32(binary.LittleEndian.Uint16(data[off+6 : off+8]))
		sizeSec := streamSz
		if sizeSec == 0 {
			sizeSec = archSz
		}
		name := readCStr(data[off+8 : off+32])
		idx[strings.ToLower(name)] = len(entries)
		entries = append(entries, ImgEntry{Name: name, OffsetSectors: offsetSec, SizeSectors: sizeSec})
	}
	return &ImgArchive{data: data, entries: entries, index: idx}, nil
}

func parseImgV1(imgData, dirBytes []byte) *ImgArchive {
	count := len(dirBytes) / 32
	entries := make([]ImgEntry, 0, count)
	idx := make(map[string]int, count)
	for i := 0; i < count; i++ {
		off := i * 32
		offsetSec := binary.LittleEndian.Uint32(dirBytes[off : off+4])
		sizeSec := binary.LittleEndian.Uint32(dirBytes[off+4 : off+8])
		name := readCStr(dirBytes[off+8 : off+32])
		idx[strings.ToLower(name)] = len(entries)
		entries = append(entries, ImgEntry{Name: name, OffsetSectors: offsetSec, SizeSectors: sizeSec})
	}
	return &ImgArchive{data: imgData, entries: entries, index: idx}
}

func (a *ImgArchive) Entries() []ImgEntry { return a.entries }

// Get returns a copy of the archived file's bytes, or (nil, nil) if not found.
func (a *ImgArchive) Get(name string) ([]byte, error) {
	pos, ok := a.index[strings.ToLower(name)]
	if !ok {
		return nil, nil
	}
	e := a.entries[pos]
	start := uint64(e.OffsetSectors) * SectorSize
	length := uint64(e.SizeSectors) * SectorSize
	end := start + length
	if end < start || end > uint64(len(a.data)) {
		return nil, ErrImgOutOfBounds
	}
	buf := a.data[start:end]
	if len(buf) >= 4 && binary.LittleEndian.Uint32(buf[:4]) == miniLZOMagic {
		return nil, ErrUnsupportedCompression
	}
	out := make([]byte, len(buf))
	copy(out, buf)
	return out, nil
}

func readCStr(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return strings.TrimSpace(string(b[:i]))
		}
	}
	return strings.TrimSpace(string(b))
}
