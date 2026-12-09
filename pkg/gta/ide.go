package gta

import (
	"encoding/json"
	"strconv"
	"strings"
)

// ModelKind tags an IDE model entry (serialized as nested {"kind":...}).
type ModelKind struct {
	Kind     string `json:"kind"` // object | timed_object | animated_object | vehicle | ped
	TimeOn   uint8  `json:"time_on,omitempty"`
	TimeOff  uint8  `json:"time_off,omitempty"`
	AnimName string `json:"anim_name,omitempty"`
}

func (k ModelKind) MarshalJSON() ([]byte, error) {
	switch k.Kind {
	case "timed_object":
		return json.Marshal(struct {
			Kind    string `json:"kind"`
			TimeOn  uint8  `json:"time_on"`
			TimeOff uint8  `json:"time_off"`
		}{k.Kind, k.TimeOn, k.TimeOff})
	case "animated_object":
		return json.Marshal(struct {
			Kind     string `json:"kind"`
			AnimName string `json:"anim_name"`
		}{k.Kind, k.AnimName})
	default:
		return json.Marshal(struct {
			Kind string `json:"kind"`
		}{k.Kind})
	}
}

// ModelDef is a parsed GTA SA IDE model definition.
type ModelDef struct {
	ID           int32     `json:"id"`
	ModelName    string    `json:"model_name"`
	TxdName      string    `json:"txd_name"`
	DrawDistance float32   `json:"draw_distance"`
	Flags        uint32    `json:"flags"`
	Kind         ModelKind `json:"kind"`
}

// TxdParent records a child->parent TXD inheritance link from an IDE txdp section.
type TxdParent struct {
	Child  string
	Parent string
}

// IdeFile holds models and TXD parent relations parsed from a single IDE file.
type IdeFile struct {
	Models     []ModelDef
	TxdParents []TxdParent
}

// ParseIDE parses a GTA SA IDE text file.
func ParseIDE(source string) IdeFile {
	var out IdeFile
	section := ""
	for _, raw := range strings.Split(source, "\n") {
		if idx := strings.IndexByte(raw, '#'); idx >= 0 {
			raw = raw[:idx]
		}
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if lower == "end" {
			section = ""
			continue
		}
		if section == "" {
			switch lower {
			case "objs", "tobj", "anim", "cars", "peds", "txdp":
				section = lower
			default:
				section = "other"
			}
			continue
		}
		if section == "other" {
			continue
		}
		fields := splitCSVFields(line)
		switch section {
		case "objs", "tobj":
			if m, ok := parseObjLine(fields, section == "tobj"); ok {
				out.Models = append(out.Models, m)
			}
		case "anim":
			if len(fields) >= 6 {
				if id, err := strconv.ParseInt(fields[0], 10, 32); err == nil {
					dd := parseFloat32Or(fields[4], 100.0)
					flags := parseUint32Or(fields[5], 0)
					out.Models = append(out.Models, ModelDef{
						ID: int32(id), ModelName: fields[1], TxdName: fields[2],
						DrawDistance: dd, Flags: flags,
						Kind: ModelKind{Kind: "animated_object", AnimName: fields[3]},
					})
				}
			}
		case "cars", "peds":
			if len(fields) >= 3 {
				if id, err := strconv.ParseInt(fields[0], 10, 32); err == nil {
					kind := "vehicle"
					if section == "peds" {
						kind = "ped"
					}
					out.Models = append(out.Models, ModelDef{
						ID: int32(id), ModelName: fields[1], TxdName: fields[2],
						DrawDistance: 150.0, Kind: ModelKind{Kind: kind},
					})
				}
			}
		case "txdp":
			if len(fields) >= 2 {
				out.TxdParents = append(out.TxdParents, TxdParent{Child: fields[0], Parent: fields[1]})
			}
		}
	}
	return out
}

func parseObjLine(fields []string, timed bool) (ModelDef, bool) {
	if len(fields) < 5 {
		return ModelDef{}, false
	}
	id, err := strconv.ParseInt(fields[0], 10, 32)
	if err != nil {
		return ModelDef{}, false
	}
	minTail := 1
	if timed {
		minTail = 3
	}
	dd := parseFloat32Or(fields[3], 100.0)
	flagsIdx := 4
	if len(fields) >= 5+minTail {
		if meshCount, err := strconv.Atoi(fields[3]); err == nil && meshCount >= 1 && meshCount <= 4 && len(fields) >= 4+meshCount+minTail {
			dd = parseFloat32Or(fields[4], 100.0)
			flagsIdx = 4 + meshCount
		}
	}
	flags := uint32(0)
	if flagsIdx < len(fields) {
		flags = parseUint32Or(fields[flagsIdx], 0)
	}
	kind := ModelKind{Kind: "object"}
	if timed {
		var on, off uint8
		if flagsIdx+1 < len(fields) {
			on = uint8(parseUint32Or(fields[flagsIdx+1], 0))
		}
		if flagsIdx+2 < len(fields) {
			off = uint8(parseUint32Or(fields[flagsIdx+2], 0))
		}
		kind = ModelKind{Kind: "timed_object", TimeOn: on, TimeOff: off}
	}
	return ModelDef{
		ID: int32(id), ModelName: fields[1], TxdName: fields[2],
		DrawDistance: dd, Flags: flags, Kind: kind,
	}, true
}

func splitCSVFields(line string) []string {
	parts := strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == '\t' })
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func parseFloat32Or(s string, def float32) float32 {
	if f, err := strconv.ParseFloat(s, 32); err == nil {
		return float32(f)
	}
	return def
}

func parseUint32Or(s string, def uint32) uint32 {
	if u, err := strconv.ParseUint(s, 10, 32); err == nil {
		return uint32(u)
	}
	return def
}
