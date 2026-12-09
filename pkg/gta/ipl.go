package gta

import (
	"encoding/binary"
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
)

var ErrInvalidBinaryIPL = errors.New("invalid binary IPL")

// IplInstance represents a single world placement from text or binary IPL.
type IplInstance struct {
	ModelID   int32         `json:"model_id"`
	ModelName string        `json:"model_name"`
	Interior  int32         `json:"interior"`
	Position  math3d.Vec3   `json:"position"`
	Rotation  math3d.RwQuat `json:"rotation"`
	LodIndex  int32         `json:"lod_index"`
}

// InteriorEntry represents an enex interior warp point from a text IPL.
type InteriorEntry struct {
	Index    int         `json:"index"`
	Interior int32       `json:"interior"`
	Name     string      `json:"name"`
	Key      string      `json:"key"`
	Position math3d.Vec3 `json:"position"`
	Angle    float64     `json:"angle"`
}

// ParseTextIPL parses all `inst` entries from a GTA SA text IPL file.
func ParseTextIPL(source string) []IplInstance {
	var out []IplInstance
	inInst := false
	for _, raw := range strings.Split(source, "\n") {
		if idx := strings.IndexByte(raw, '#'); idx >= 0 {
			raw = raw[:idx]
		}
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if lower == "inst" {
			inInst = true
			continue
		}
		if lower == "end" {
			inInst = false
			continue
		}
		if !inInst {
			continue
		}
		f := splitCSVFields(line)
		if len(f) < 10 {
			continue
		}
		modelID, err0 := strconv.ParseInt(f[0], 10, 32)
		interior, err2 := strconv.ParseInt(f[2], 10, 32)
		px, err3 := strconv.ParseFloat(f[3], 64)
		py, err4 := strconv.ParseFloat(f[4], 64)
		pz, err5 := strconv.ParseFloat(f[5], 64)
		qx, err6 := strconv.ParseFloat(f[6], 64)
		qy, err7 := strconv.ParseFloat(f[7], 64)
		qz, err8 := strconv.ParseFloat(f[8], 64)
		qw, err9 := strconv.ParseFloat(f[9], 64)
		if err0 != nil || err2 != nil || err3 != nil || err4 != nil || err5 != nil || err6 != nil || err7 != nil || err8 != nil || err9 != nil {
			continue
		}
		lod := int32(-1)
		if len(f) >= 11 {
			if v, err := strconv.ParseInt(f[10], 10, 32); err == nil {
				lod = int32(v)
			}
		}
		out = append(out, IplInstance{
			ModelID:   int32(modelID),
			ModelName: f[1],
			Interior:  int32(interior),
			Position:  math3d.Vec3{X: px, Y: py, Z: pz},
			Rotation:  math3d.RwQuat{X: qx, Y: qy, Z: qz, W: qw},
			LodIndex:  lod,
		})
	}
	return out
}

// ParseIPLEnex parses `enex` interior markers from a GTA SA text IPL file.
func ParseIPLEnex(source string, startIndex int) []InteriorEntry {
	var out []InteriorEntry
	inEnex := false
	for _, raw := range strings.Split(source, "\n") {
		if idx := strings.IndexByte(raw, '#'); idx >= 0 {
			raw = raw[:idx]
		}
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if lower == "enex" {
			inEnex = true
			continue
		}
		if lower == "end" {
			inEnex = false
			continue
		}
		if !inEnex {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 14 {
			continue
		}
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		ex, err7 := strconv.ParseFloat(parts[7], 64)
		ey, err8 := strconv.ParseFloat(parts[8], 64)
		ez, err9 := strconv.ParseFloat(parts[9], 64)
		ang, err10 := strconv.ParseFloat(parts[10], 64)
		interior, err11 := strconv.ParseInt(parts[11], 10, 32)
		if err7 != nil || err8 != nil || err9 != nil || err10 != nil || err11 != nil {
			continue
		}
		key := strings.Trim(parts[13], `"`)
		out = append(out, InteriorEntry{
			Index:    startIndex + len(out),
			Interior: int32(interior),
			Name:     key,
			Key:      key,
			Position: math3d.Vec3{X: ex, Y: ey, Z: ez},
			Angle:    ang,
		})
	}
	return out
}

// ParseBinaryIPL parses a GTA SA binary (`bnry`) IPL stream.
func ParseBinaryIPL(b []byte) ([]IplInstance, error) {
	if len(b) < 32 || string(b[:4]) != "bnry" {
		return nil, ErrInvalidBinaryIPL
	}
	numInsts := int32(binary.LittleEndian.Uint32(b[4:8]))
	instOffset := uint64(binary.LittleEndian.Uint32(b[0x1C:0x20]))
	if numInsts < 0 || instOffset+uint64(numInsts)*40 > uint64(len(b)) {
		return nil, ErrInvalidBinaryIPL
	}
	out := make([]IplInstance, 0, numInsts)
	for i := int32(0); i < numInsts; i++ {
		off := int(instOffset) + int(i)*40
		f32 := func(at int) float64 {
			return float64(math.Float32frombits(binary.LittleEndian.Uint32(b[at : at+4])))
		}
		out = append(out, IplInstance{
			Position: math3d.Vec3{X: f32(off), Y: f32(off + 4), Z: f32(off + 8)},
			Rotation: math3d.RwQuat{X: f32(off + 12), Y: f32(off + 16), Z: f32(off + 20), W: f32(off + 24)},
			ModelID:  int32(binary.LittleEndian.Uint32(b[off+28 : off+32])),
			Interior: int32(binary.LittleEndian.Uint32(b[off+32 : off+36])),
			LodIndex: int32(binary.LittleEndian.Uint32(b[off+36 : off+40])),
		})
	}
	return out, nil
}
