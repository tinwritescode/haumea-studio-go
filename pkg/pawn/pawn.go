package pawn

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/tinwritescode/haumea-studio-go/pkg/gta"
	"github.com/tinwritescode/haumea-studio-go/pkg/mapcheck"
	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
	"github.com/tinwritescode/haumea-studio-go/pkg/scene"
)

// PawnImportReport summarizes the outcome of importing a Pawn/MTA/IPL map file.
type PawnImportReport struct {
	ObjectsImported   int      `json:"objects_imported"`
	MaterialsImported int      `json:"materials_imported"`
	RemovalsImported  int      `json:"removals_imported"`
	UnreadableCalls   int      `json:"unreadable_calls"`
	SkippedCalls      []string `json:"skipped_calls"`
}

// ParseMapFile dispatches by extension (.map -> MTA, .ipl -> IPL, else -> Pawn).
func ParseMapFile(path, source string) (*scene.MapDocument, PawnImportReport) {
	base := filepath.Base(path)
	ext := strings.ToLower(filepath.Ext(base))
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if stem == "" {
		stem = "imported_map"
	}
	var (
		doc *scene.MapDocument
		rep PawnImportReport
	)
	switch ext {
	case ".map":
		doc, rep = ParseMTAMap(stem, source)
	case ".ipl":
		doc, rep = ParseIPLAsDocument(stem, source)
	default:
		doc, rep = ParsePawn(stem, source)
	}
	p := path
	doc.Path = &p
	return doc, rep
}

func xmlAttr(line, attr string) (string, bool) {
	key := attr + `="`
	idx := strings.Index(line, key)
	if idx < 0 {
		return "", false
	}
	rest := line[idx+len(key):]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		return "", false
	}
	return rest[:end], true
}

func xmlFloat(line, attr string, def float64) float64 {
	if s, ok := xmlAttr(line, attr); ok {
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return f
		}
	}
	return def
}

func xmlInt(line, attr string, def int32) int32 {
	if s, ok := xmlAttr(line, attr); ok {
		if n, err := strconv.ParseInt(s, 10, 32); err == nil {
			return int32(n)
		}
	}
	return def
}

// ParseMTAMap imports MTA:SA XML .map object, vehicle, and removeWorldObject tags.
func ParseMTAMap(mapName, source string) (*scene.MapDocument, PawnImportReport) {
	doc := scene.NewMapDocument(mapName, scene.PawnFormatStreamer)
	rep := PawnImportReport{SkippedCalls: []string{}}
	for _, raw := range strings.Split(source, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(line, "<object "):
			mStr, okM := xmlAttr(line, "model")
			pxStr, okX := xmlAttr(line, "posX")
			pyStr, okY := xmlAttr(line, "posY")
			pzStr, okZ := xmlAttr(line, "posZ")
			if !okM || !okX || !okY || !okZ {
				continue
			}
			mid, errM := strconv.ParseInt(mStr, 10, 32)
			px, errX := strconv.ParseFloat(pxStr, 64)
			py, errY := strconv.ParseFloat(pyStr, 64)
			pz, errZ := strconv.ParseFloat(pzStr, 64)
			if errM != nil || errX != nil || errY != nil || errZ != nil {
				continue
			}
			rx, ry, rz := xmlFloat(line, "rotX", 0), xmlFloat(line, "rotY", 0), xmlFloat(line, "rotZ", 0)
			sd := [3]float64{rx, ry, rz}
			var lbl *string
			if id, ok := xmlAttr(line, "id"); ok && id != "" {
				lbl = &id
			}
			doc.InsertImportedObject(scene.PlacedObject{
				Kind: scene.KindObject, ModelID: int32(mid),
				Position: math3d.Vec3{X: px, Y: py, Z: pz}, Rotation: math3d.RotationDegrees{X: rx, Y: ry, Z: rz},
				SourceDegrees: &sd, DrawDistance: 300, StreamDistance: 300,
				WorldID: xmlInt(line, "dimension", -1), InteriorID: xmlInt(line, "interior", -1), Label: lbl,
			})
			rep.ObjectsImported++
		case strings.HasPrefix(line, "<vehicle "):
			mStr, okM := xmlAttr(line, "model")
			pxStr, okX := xmlAttr(line, "posX")
			pyStr, okY := xmlAttr(line, "posY")
			pzStr, okZ := xmlAttr(line, "posZ")
			if !okM || !okX || !okY || !okZ {
				continue
			}
			mid, errM := strconv.ParseInt(mStr, 10, 32)
			px, errX := strconv.ParseFloat(pxStr, 64)
			py, errY := strconv.ParseFloat(pyStr, 64)
			pz, errZ := strconv.ParseFloat(pzStr, 64)
			if errM != nil || errX != nil || errY != nil || errZ != nil {
				continue
			}
			rz := xmlFloat(line, "rotZ", 0)
			sd := [3]float64{0, 0, rz}
			var lbl *string
			if id, ok := xmlAttr(line, "id"); ok && id != "" {
				lbl = &id
			}
			doc.InsertImportedObject(scene.PlacedObject{
				Kind: scene.KindVehicle, ModelID: int32(mid),
				Position: math3d.Vec3{X: px, Y: py, Z: pz}, Rotation: math3d.RotationDegrees{Z: rz},
				SourceDegrees: &sd, DrawDistance: 300, StreamDistance: 300,
				WorldID: -1, InteriorID: 0, Label: lbl,
			})
			rep.ObjectsImported++
		case strings.HasPrefix(line, "<removeWorldObject "):
			mStr, okM := xmlAttr(line, "model")
			pxStr, okX := xmlAttr(line, "posX")
			pyStr, okY := xmlAttr(line, "posY")
			pzStr, okZ := xmlAttr(line, "posZ")
			rStr, okR := xmlAttr(line, "radius")
			if !okM || !okX || !okY || !okZ || !okR {
				continue
			}
			mid, errM := strconv.ParseInt(mStr, 10, 32)
			px, errX := strconv.ParseFloat(pxStr, 64)
			py, errY := strconv.ParseFloat(pyStr, 64)
			pz, errZ := strconv.ParseFloat(pzStr, 64)
			rad, errR := strconv.ParseFloat(rStr, 32)
			if errM != nil || errX != nil || errY != nil || errZ != nil || errR != nil {
				continue
			}
			doc.InsertImportedRemoval(int32(mid), math3d.Vec3{X: px, Y: py, Z: pz}, float32(rad))
			rep.RemovalsImported++
		}
	}
	return doc, rep
}

// ParseIPLAsDocument imports text IPL `inst` entries into a MapDocument.
func ParseIPLAsDocument(mapName, source string) (*scene.MapDocument, PawnImportReport) {
	doc := scene.NewMapDocument(mapName, scene.PawnFormatStreamer)
	rep := PawnImportReport{SkippedCalls: []string{}}
	for _, inst := range gta.ParseTextIPL(source) {
		var lbl *string
		if inst.ModelName != "" {
			s := inst.ModelName
			lbl = &s
		}
		doc.InsertImportedObject(scene.PlacedObject{
			Kind: scene.KindObject, ModelID: inst.ModelID,
			Position: inst.Position, Rotation: math3d.RwQuatToRotationDegrees(inst.Rotation),
			DrawDistance: 300, StreamDistance: 300, WorldID: -1, InteriorID: inst.Interior, Label: lbl,
		})
		rep.ObjectsImported++
	}
	return doc, rep
}

var streamerMarkers = []string{
	"CreateDynamicObject", "SetDynamicObjectMaterial", "CreateDynamicCP", "CreateDynamicRaceCP",
	"CreateDynamicPickup", "CreateDynamicActor", "CreateDynamic3DTextLabel", "CreateDynamicMapIcon",
	"CreateDynamicCircle", "CreateDynamicCylinder", "CreateDynamicSphere", "CreateDynamicRectangle",
	"CreateDynamicCuboid", "CreateDynamicCube", "#include <streamer>",
}

func detectStreamer(source string) scene.PawnFormat {
	for _, m := range streamerMarkers {
		if strings.Contains(source, m) {
			return scene.PawnFormatStreamer
		}
	}
	return scene.PawnFormatNative
}

func splitLineComment(line string) (string, string) {
	inStr, esc := false, false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if esc {
			esc = false
			continue
		}
		if inStr {
			if c == '\\' {
				esc = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
		} else if c == '/' && i+1 < len(line) && line[i+1] == '/' {
			return line[:i], strings.TrimSpace(line[i+2:])
		}
	}
	return line, ""
}

func parseCallStatement(code string) (lhs, fn string, args []string, ok bool) {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(code), ";"))
	open := strings.IndexByte(s, '(')
	close := strings.LastIndexByte(s, ')')
	if open <= 0 || close <= open {
		return "", "", nil, false
	}
	prefix := strings.TrimSpace(s[:open])
	if eq := strings.LastIndexByte(prefix, '='); eq >= 0 {
		left := strings.Fields(prefix[:eq])
		if len(left) > 0 {
			tok := left[len(left)-1]
			if colon := strings.LastIndexByte(tok, ':'); colon >= 0 {
				tok = tok[colon+1:]
			}
			lhs = tok
		}
		fn = strings.TrimSpace(prefix[eq+1:])
	} else {
		fn = prefix
	}
	return lhs, fn, splitCallArgs(s[open+1 : close]), fn != ""
}

func splitCallArgs(raw string) []string {
	var args []string
	var cur strings.Builder
	depth, inStr, esc := 0, false, false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if esc {
			cur.WriteByte(c)
			esc = false
			continue
		}
		if inStr {
			cur.WriteByte(c)
			if c == '\\' {
				esc = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
			cur.WriteByte(c)
		case '(', '{', '[':
			depth++
			cur.WriteByte(c)
		case ')', '}', ']':
			depth--
			cur.WriteByte(c)
		case ',':
			if depth == 0 {
				args = append(args, strings.TrimSpace(cur.String()))
				cur.Reset()
				continue
			}
			cur.WriteByte(c)
		default:
			cur.WriteByte(c)
		}
	}
	if last := strings.TrimSpace(cur.String()); last != "" || len(args) > 0 {
		args = append(args, last)
	}
	return args
}

func parsePawnString(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return "", false
	}
	inner := s[1 : len(s)-1]
	var sb strings.Builder
	for i := 0; i < len(inner); i++ {
		if inner[i] == '\\' && i+1 < len(inner) {
			i++
			switch inner[i] {
			case 'n':
				sb.WriteByte('\n')
			case 'r':
				sb.WriteByte('\r')
			case 't':
				sb.WriteByte('\t')
			case '"':
				sb.WriteByte('"')
			case '\\':
				sb.WriteByte('\\')
			default:
				sb.WriteByte('\\')
				sb.WriteByte(inner[i])
			}
		} else {
			sb.WriteByte(inner[i])
		}
	}
	return sb.String(), true
}

func parseI32(s string) (int32, bool) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		u, err := strconv.ParseUint(s[2:], 16, 32)
		return int32(u), err == nil
	}
	n, err := strconv.ParseInt(s, 10, 32)
	return int32(n), err == nil
}

func parseU32(s string) (uint32, bool) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		u, err := strconv.ParseUint(s[2:], 16, 32)
		return uint32(u), err == nil
	}
	if u, err := strconv.ParseUint(s, 10, 32); err == nil {
		return uint32(u), true
	}
	n, err := strconv.ParseInt(s, 10, 32)
	return uint32(n), err == nil
}

func parseF64(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	switch s {
	case "STREAMER_OBJECT_SD":
		return 300.0, true
	case "STREAMER_OBJECT_DD":
		return 0.0, true
	case "STREAMER_PICKUP_SD", "STREAMER_CP_SD", "STREAMER_RACE_CP_SD",
		"STREAMER_MAP_ICON_SD", "STREAMER_3D_TEXT_LABEL_SD", "STREAMER_ACTOR_SD":
		return 200.0, true
	}
	if strings.HasPrefix(s, "STREAMER_") {
		return 300.0, true
	}
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil
}

func optI32(args []string, idx int, def int32) int32 {
	if idx < len(args) {
		if v, ok := parseI32(args[idx]); ok {
			return v
		}
	}
	return def
}

func optU32(args []string, idx int, def uint32) uint32 {
	if idx < len(args) {
		if v, ok := parseU32(args[idx]); ok {
			return v
		}
	}
	return def
}

func optF64(args []string, idx int, def float64) float64 {
	if idx < len(args) {
		if v, ok := parseF64(args[idx]); ok {
			return v
		}
	}
	return def
}

func parseCommentMeta(comment string) (label *string, group *string) {
	if comment == "" {
		return nil, nil
	}
	if idx := strings.Index(comment, "@group("); idx >= 0 {
		rest := comment[idx+len("@group("):]
		if end := strings.IndexByte(rest, ')'); end >= 0 {
			if g, ok := parsePawnString(rest[:end]); ok && g != "" {
				group = &g
			}
		}
	}
	beforeAt := comment
	if at := strings.IndexByte(comment, '@'); at >= 0 {
		beforeAt = comment[:at]
	}
	if trimmed := strings.TrimSpace(beforeAt); trimmed != "" {
		label = &trimmed
	}
	return label, group
}

// ParsePawn imports SA-MP / open.mp Native or Streamer Pawn code into a MapDocument.
func ParsePawn(mapName, source string) (*scene.MapDocument, PawnImportReport) {
	doc := scene.NewMapDocument(mapName, detectStreamer(source))
	rep := PawnImportReport{SkippedCalls: []string{}}
	varBindings := map[string]uint64{}
	pathNames := map[string]string{}

	for _, raw := range strings.Split(source, "\n") {
		code, comment := splitLineComment(raw)
		trimmed := strings.TrimSpace(code)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "stock ") {
			continue
		}
		lhs, fn, args, ok := parseCallStatement(trimmed)
		if !ok {
			continue
		}
		lbl, grp := parseCommentMeta(comment)
		var addedID uint64

		switch fn {
		case "CreateObject", "CreatePlayerObject":
			off := 0
			if fn == "CreatePlayerObject" {
				off = 1
			}
			if len(args) >= off+7 {
				mid, ok0 := parseI32(args[off])
				x, ok1 := parseF64(args[off+1])
				y, ok2 := parseF64(args[off+2])
				z, ok3 := parseF64(args[off+3])
				rx, ok4 := parseF64(args[off+4])
				ry, ok5 := parseF64(args[off+5])
				rz, ok6 := parseF64(args[off+6])
				if ok0 && ok1 && ok2 && ok3 && ok4 && ok5 && ok6 {
					dd := float32(optF64(args, off+7, 300.0))
					sd := [3]float64{rx, ry, rz}
					addedID = doc.InsertImportedObject(scene.PlacedObject{
						Kind: scene.KindObject, ModelID: mid,
						Position: math3d.Vec3{X: x, Y: y, Z: z}, Rotation: math3d.RotationDegrees{X: rx, Y: ry, Z: rz},
						SourceDegrees: &sd, DrawDistance: dd, StreamDistance: dd,
						WorldID: -1, InteriorID: -1, Label: lbl, Group: grp,
					})
					rep.ObjectsImported++
				}
			}

		case "CreateDynamicObject", "CreateDynamicObjectEx":
			if len(args) >= 7 {
				mid, ok0 := parseI32(args[0])
				x, ok1 := parseF64(args[1])
				y, ok2 := parseF64(args[2])
				z, ok3 := parseF64(args[3])
				rx, ok4 := parseF64(args[4])
				ry, ok5 := parseF64(args[5])
				rz, ok6 := parseF64(args[6])
				if ok0 && ok1 && ok2 && ok3 && ok4 && ok5 && ok6 {
					vw, interior := int32(-1), int32(-1)
					sdVal, ddVal := float32(300.0), float32(300.0)
					if fn == "CreateDynamicObject" {
						vw = optI32(args, 7, -1)
						interior = optI32(args, 8, -1)
						sdVal = float32(optF64(args, 10, 300.0))
						ddVal = float32(optF64(args, 11, 300.0))
					} else {
						sdVal = float32(optF64(args, 7, 300.0))
						ddVal = float32(optF64(args, 8, 300.0))
					}
					sd := [3]float64{rx, ry, rz}
					addedID = doc.InsertImportedObject(scene.PlacedObject{
						Kind: scene.KindObject, ModelID: mid,
						Position: math3d.Vec3{X: x, Y: y, Z: z}, Rotation: math3d.RotationDegrees{X: rx, Y: ry, Z: rz},
						SourceDegrees: &sd, DrawDistance: ddVal, StreamDistance: sdVal,
						WorldID: vw, InteriorID: interior, Label: lbl, Group: grp,
					})
					rep.ObjectsImported++
				}
			}

		case "SetObjectMaterial", "SetDynamicObjectMaterial", "SetPlayerObjectMaterial":
			off := 0
			if fn == "SetPlayerObjectMaterial" {
				off = 1
			}
			if len(args) >= off+5 {
				if id, exists := varBindings[args[off]]; exists {
					slot, okS := parseI32(args[off+1])
					srcM, okM := parseI32(args[off+2])
					txd, okT := parsePawnString(args[off+3])
					tex, okX := parsePawnString(args[off+4])
					if okS && okM && okT && okX && slot >= 0 && slot < scene.MaxMaterialSlots {
						col := optU32(args, off+5, 0)
						applyImportedMaterial(doc, id, scene.MaterialOverride{
							Kind: "texture", Slot: uint8(slot), SourceModel: srcM, TxdName: txd, TextureName: tex, ColorARGB: col,
						})
						rep.MaterialsImported++
					}
				}
			}

		case "SetObjectMaterialText", "SetPlayerObjectMaterialText", "SetDynamicObjectMaterialText":
			off := 0
			if fn == "SetPlayerObjectMaterialText" {
				off = 1
			}
			if len(args) >= off+3 {
				if id, exists := varBindings[args[off]]; exists {
					var (
						txt  string
						slot int32
						okT  bool
						okS  bool
					)
					if fn == "SetDynamicObjectMaterialText" {
						slot, okS = parseI32(args[off+1])
						txt, okT = parsePawnString(args[off+2])
					} else {
						txt, okT = parsePawnString(args[off+1])
						slot, okS = parseI32(args[off+2])
					}
					if okT && okS && slot >= 0 && slot < scene.MaxMaterialSlots {
						font := "Arial"
						if off+4 < len(args) {
							if f, ok := parsePawnString(args[off+4]); ok {
								font = f
							}
						}
						applyImportedMaterial(doc, id, scene.MaterialOverride{
							Kind:          "text",
							Slot:          uint8(slot),
							Text:          txt,
							MaterialSize:  uint8(optI32(args, off+3, 90)),
							FontFace:      font,
							FontSize:      uint8(optI32(args, off+5, 24)),
							Bold:          optI32(args, off+6, 1) != 0,
							FontColorARGB: optU32(args, off+7, 0xFFFFFFFF),
							BackColorARGB: optU32(args, off+8, 0),
							Alignment:     uint8(optI32(args, off+9, 0)),
						})
						rep.MaterialsImported++
					}
				}
			}

		case "RemoveBuildingForPlayer":
			if len(args) >= 6 {
				mid, ok0 := parseI32(args[1])
				x, ok1 := parseF64(args[2])
				y, ok2 := parseF64(args[3])
				z, ok3 := parseF64(args[4])
				rad, ok4 := parseF64(args[5])
				if ok0 && ok1 && ok2 && ok3 && ok4 {
					doc.InsertImportedRemoval(mid, math3d.Vec3{X: x, Y: y, Z: z}, float32(rad))
					rep.RemovalsImported++
				}
			}

		case "AddStaticVehicle", "AddStaticVehicleEx", "CreateVehicle":
			if len(args) >= 7 {
				mid, ok0 := parseI32(args[0])
				x, ok1 := parseF64(args[1])
				y, ok2 := parseF64(args[2])
				z, ok3 := parseF64(args[3])
				ang, ok4 := parseF64(args[4])
				if ok0 && ok1 && ok2 && ok3 && ok4 {
					ext := map[string]string{"color1": args[5], "color2": args[6]}
					if len(args) >= 8 {
						ext["respawn_delay"] = args[7]
					}
					sd := [3]float64{0, 0, ang}
					addedID = doc.InsertImportedObject(scene.PlacedObject{
						Kind: scene.KindVehicle, ModelID: mid,
						Position: math3d.Vec3{X: x, Y: y, Z: z}, Rotation: math3d.RotationDegrees{Z: ang},
						SourceDegrees: &sd, DrawDistance: 300, StreamDistance: 300,
						WorldID: 0, InteriorID: 0, Label: lbl, Group: grp, Extra: ext,
					})
					rep.ObjectsImported++
				}
			}

		case "LinkVehicleToInterior":
			if len(args) >= 2 {
				if id, ok := varBindings[args[0]]; ok {
					if o, ok := doc.GetObject(id); ok {
						o.InteriorID = optI32(args, 1, o.InteriorID)
					}
				}
			}
		case "SetVehicleVirtualWorld":
			if len(args) >= 2 {
				if id, ok := varBindings[args[0]]; ok {
					if o, ok := doc.GetObject(id); ok {
						o.WorldID = optI32(args, 1, o.WorldID)
					}
				}
			}
		case "SetVehicleNumberPlate":
			if len(args) >= 2 {
				if id, ok := varBindings[args[0]]; ok {
					if o, ok := doc.GetObject(id); ok {
						if p, ok := parsePawnString(args[1]); ok {
							o.Extra["plate"] = p
						}
					}
				}
			}

		case "CreatePickup", "AddStaticPickup", "CreateDynamicPickup":
			if len(args) >= 5 {
				mid, ok0 := parseI32(args[0])
				x, ok2 := parseF64(args[2])
				y, ok3 := parseF64(args[3])
				z, ok4 := parseF64(args[4])
				if ok0 && ok2 && ok3 && ok4 {
					vw := optI32(args, 5, -1)
					interior := int32(-1)
					sd := float32(100.0)
					if fn == "CreateDynamicPickup" {
						interior = optI32(args, 6, -1)
						sd = float32(optF64(args, 8, 200.0))
					}
					addedID = doc.InsertImportedObject(scene.PlacedObject{
						Kind: scene.KindPickup, ModelID: mid,
						Position: math3d.Vec3{X: x, Y: y, Z: z}, DrawDistance: sd, StreamDistance: sd,
						WorldID: vw, InteriorID: interior, Label: lbl, Group: grp,
						Extra: map[string]string{"pickup_type": args[1]},
					})
					rep.ObjectsImported++
				}
			}

		case "Create3DTextLabel", "CreateDynamic3DTextLabel":
			if len(args) >= 6 {
				txt, ok0 := parsePawnString(args[0])
				col, ok1 := parseU32(args[1])
				x, ok2 := parseF64(args[2])
				y, ok3 := parseF64(args[3])
				z, ok4 := parseF64(args[4])
				dd, ok5 := parseF64(args[5])
				if ok0 && ok1 && ok2 && ok3 && ok4 && ok5 {
					vw, interior, sd := int32(-1), int32(-1), float32(dd)
					if fn == "CreateDynamic3DTextLabel" {
						vw = optI32(args, 9, -1)
						interior = optI32(args, 10, -1)
						sd = float32(optF64(args, 12, 200.0))
					} else {
						vw = optI32(args, 6, -1)
					}
					addedID = doc.InsertImportedObject(scene.PlacedObject{
						Kind: scene.KindLabel, ModelID: 1239,
						Position: math3d.Vec3{X: x, Y: y, Z: z}, DrawDistance: float32(dd), StreamDistance: sd,
						WorldID: vw, InteriorID: interior, Label: lbl, Group: grp,
						Extra: map[string]string{"text": txt, "color": fmt.Sprintf("0x%08X", col)},
					})
					rep.ObjectsImported++
				}
			}

		case "CreateActor", "CreateDynamicActor":
			if len(args) >= 5 {
				skin, ok0 := parseI32(args[0])
				x, ok1 := parseF64(args[1])
				y, ok2 := parseF64(args[2])
				z, ok3 := parseF64(args[3])
				ang, ok4 := parseF64(args[4])
				if ok0 && ok1 && ok2 && ok3 && ok4 {
					vw, interior, sd := int32(0), int32(-1), float32(200.0)
					if fn == "CreateDynamicActor" {
						vw = optI32(args, 7, -1)
						interior = optI32(args, 8, -1)
						sd = float32(optF64(args, 10, 200.0))
					}
					sdeg := [3]float64{0, 0, ang}
					addedID = doc.InsertImportedObject(scene.PlacedObject{
						Kind: scene.KindActor, ModelID: skin,
						Position: math3d.Vec3{X: x, Y: y, Z: z}, Rotation: math3d.RotationDegrees{Z: ang},
						SourceDegrees: &sdeg, DrawDistance: sd, StreamDistance: sd,
						WorldID: vw, InteriorID: interior, Label: lbl, Group: grp,
						Extra: map[string]string{"skin": strconv.Itoa(int(skin))},
					})
					rep.ObjectsImported++
				}
			}

		case "SetActorVirtualWorld":
			if len(args) >= 2 {
				if id, ok := varBindings[args[0]]; ok {
					if o, ok := doc.GetObject(id); ok {
						o.WorldID = optI32(args, 1, o.WorldID)
					}
				}
			}
		case "ApplyActorAnimation", "ApplyDynamicActorAnimation":
			if len(args) >= 3 {
				if id, ok := varBindings[args[0]]; ok {
					if o, ok := doc.GetObject(id); ok {
						if lib, okL := parsePawnString(args[1]); okL {
							if name, okN := parsePawnString(args[2]); okN {
								o.Extra["anim_lib"] = lib
								o.Extra["anim_name"] = name
							}
						}
					}
				}
			}

		case "AddPlayerClass", "AddPlayerClassEx":
			off := 0
			if fn == "AddPlayerClassEx" {
				off = 1
			}
			if len(args) >= off+5 {
				skin, ok0 := parseI32(args[off])
				x, ok1 := parseF64(args[off+1])
				y, ok2 := parseF64(args[off+2])
				z, ok3 := parseF64(args[off+3])
				ang, ok4 := parseF64(args[off+4])
				if ok0 && ok1 && ok2 && ok3 && ok4 {
					ext := map[string]string{"skin": strconv.Itoa(int(skin))}
					if off == 1 {
						ext["team"] = args[0]
					}
					sdeg := [3]float64{0, 0, ang}
					addedID = doc.InsertImportedObject(scene.PlacedObject{
						Kind: scene.KindClass, ModelID: skin,
						Position: math3d.Vec3{X: x, Y: y, Z: z}, Rotation: math3d.RotationDegrees{Z: ang},
						SourceDegrees: &sdeg, WorldID: 0, InteriorID: 0, Label: lbl, Group: grp, Extra: ext,
					})
					rep.ObjectsImported++
				}
			}

		case "GangZoneCreate":
			if len(args) >= 4 {
				minX, ok0 := parseF64(args[0])
				minY, ok1 := parseF64(args[1])
				maxX, ok2 := parseF64(args[2])
				maxY, ok3 := parseF64(args[3])
				if ok0 && ok1 && ok2 && ok3 {
					if lbl == nil && lhs != "" {
						s := lhs
						lbl = &s
					}
					addedID = doc.InsertImportedObject(scene.PlacedObject{
						Kind: scene.KindGangzone, Position: math3d.Vec3{X: (minX + maxX) / 2, Y: (minY + maxY) / 2},
						WorldID: -1, InteriorID: -1, Label: lbl, Group: grp,
						Extra: map[string]string{
							"min_x": fmt.Sprintf("%.6f", minX), "min_y": fmt.Sprintf("%.6f", minY),
							"max_x": fmt.Sprintf("%.6f", maxX), "max_y": fmt.Sprintf("%.6f", maxY),
						},
					})
					rep.ObjectsImported++
				}
			}

		case "GangZoneShowForPlayer", "GangZoneShowForAll":
			gzIdx, colIdx := 1, 2
			if fn == "GangZoneShowForAll" {
				gzIdx, colIdx = 0, 1
			}
			if len(args) > colIdx {
				if id, ok := varBindings[args[gzIdx]]; ok {
					if o, ok := doc.GetObject(id); ok {
						if col, ok := parseU32(args[colIdx]); ok {
							o.Extra["color"] = fmt.Sprintf("0x%08X", col)
						}
					}
				}
			}

		case "SetPlayerMapIcon", "CreateDynamicMapIcon":
			xi, ti := 0, 3
			if fn == "SetPlayerMapIcon" {
				xi, ti = 2, 5
			}
			if len(args) > ti {
				x, okX := parseF64(args[xi])
				y, okY := parseF64(args[xi+1])
				z, okZ := parseF64(args[xi+2])
				iconType, okT := parseI32(args[ti])
				if okX && okY && okZ && okT {
					ext := map[string]string{"icon_type": strconv.Itoa(int(iconType))}
					if ti+1 < len(args) {
						if col, ok := parseU32(args[ti+1]); ok {
							ext["color"] = fmt.Sprintf("0x%08X", col)
						}
					}
					vw, interior, sd := int32(-1), int32(-1), float32(200.0)
					if fn == "CreateDynamicMapIcon" {
						vw = optI32(args, 5, -1)
						interior = optI32(args, 6, -1)
						sd = float32(optF64(args, 8, 200.0))
					}
					addedID = doc.InsertImportedObject(scene.PlacedObject{
						Kind: scene.KindMapicon, ModelID: iconType,
						Position: math3d.Vec3{X: x, Y: y, Z: z}, DrawDistance: sd, StreamDistance: sd,
						WorldID: vw, InteriorID: interior, Label: lbl, Group: grp, Extra: ext,
					})
					rep.ObjectsImported++
				}
			}

		case "CreateDynamicCP", "CreateDynamicRaceCP":
			if fn == "CreateDynamicCP" && len(args) >= 4 {
				x, ok0 := parseF64(args[0])
				y, ok1 := parseF64(args[1])
				z, ok2 := parseF64(args[2])
				sz, ok3 := parseF64(args[3])
				if ok0 && ok1 && ok2 && ok3 {
					if lbl == nil && lhs != "" {
						s := lhs
						lbl = &s
					}
					addedID = doc.InsertImportedObject(scene.PlacedObject{
						Kind: scene.KindCheckpoint, ModelID: 1317,
						Position: math3d.Vec3{X: x, Y: y, Z: z}, StreamDistance: float32(optF64(args, 7, 200.0)),
						WorldID: optI32(args, 4, -1), InteriorID: optI32(args, 5, -1), Label: lbl, Group: grp,
						Extra: map[string]string{"checkpoint_kind": "normal", "size": fmt.Sprintf("%.2f", sz)},
					})
					rep.ObjectsImported++
				}
			} else if fn == "CreateDynamicRaceCP" && len(args) >= 8 {
				x, ok1 := parseF64(args[1])
				y, ok2 := parseF64(args[2])
				z, ok3 := parseF64(args[3])
				nx, ok4 := parseF64(args[4])
				ny, ok5 := parseF64(args[5])
				nz, ok6 := parseF64(args[6])
				sz, ok7 := parseF64(args[7])
				if ok1 && ok2 && ok3 && ok4 && ok5 && ok6 && ok7 {
					if lbl == nil && lhs != "" {
						s := lhs
						lbl = &s
					}
					addedID = doc.InsertImportedObject(scene.PlacedObject{
						Kind: scene.KindCheckpoint, ModelID: 1317,
						Position: math3d.Vec3{X: x, Y: y, Z: z}, StreamDistance: float32(optF64(args, 11, 200.0)),
						WorldID: optI32(args, 8, -1), InteriorID: optI32(args, 9, -1), Label: lbl, Group: grp,
						Extra: map[string]string{
							"checkpoint_kind": "race", "race_type": args[0],
							"next_x": fmt.Sprintf("%.6f", nx), "next_y": fmt.Sprintf("%.6f", ny), "next_z": fmt.Sprintf("%.6f", nz),
							"size": fmt.Sprintf("%.2f", sz),
						},
					})
					rep.ObjectsImported++
				}
			}

		case "PlayAudioStreamForPlayer":
			if len(args) >= 6 {
				url, ok1 := parsePawnString(args[1])
				x, ok2 := parseF64(args[2])
				y, ok3 := parseF64(args[3])
				z, ok4 := parseF64(args[4])
				dist, ok5 := parseF64(args[5])
				if ok1 && ok2 && ok3 && ok4 && ok5 {
					addedID = doc.InsertImportedObject(scene.PlacedObject{
						Kind: scene.KindSound, ModelID: 2232,
						Position: math3d.Vec3{X: x, Y: y, Z: z}, WorldID: -1, InteriorID: -1, Label: lbl, Group: grp,
						Extra: map[string]string{"url": url, "radius": fmt.Sprintf("%.2f", dist)},
					})
					rep.ObjectsImported++
				}
			}

		case "NPC_CreatePath":
			if lhs != "" {
				pathNames[lhs] = lhs
			}
		case "NPC_AddPointToPath":
			if len(args) >= 4 {
				x, ok1 := parseF64(args[1])
				y, ok2 := parseF64(args[2])
				z, ok3 := parseF64(args[3])
				if ok1 && ok2 && ok3 {
					pName := args[0]
					if mapped, ok := pathNames[pName]; ok {
						pName = mapped
					}
					ext := map[string]string{"path": pName}
					if len(args) >= 5 {
						ext["stop_range"] = args[4]
					}
					addedID = doc.InsertImportedObject(scene.PlacedObject{
						Kind: scene.KindPathpoint, ModelID: 1318,
						Position: math3d.Vec3{X: x, Y: y, Z: z}, WorldID: -1, InteriorID: -1, Label: lbl, Group: grp, Extra: ext,
					})
					rep.ObjectsImported++
				}
			}

		case "NPC_Create":
			if len(args) >= 1 {
				if name, ok := parsePawnString(args[0]); ok {
					n := name
					addedID = doc.InsertImportedObject(scene.PlacedObject{
						Kind: scene.KindNpc, WorldID: 0, InteriorID: 0, Label: &n, Group: grp,
						Extra: map[string]string{"npc_name": name},
					})
					rep.ObjectsImported++
				}
			}
		case "NPC_SetSkin":
			if len(args) >= 2 {
				if id, ok := varBindings[args[0]]; ok {
					if o, ok := doc.GetObject(id); ok {
						if s, ok := parseI32(args[1]); ok {
							o.ModelID = s
							o.Extra["skin"] = strconv.Itoa(int(s))
						}
					}
				}
			}
		case "NPC_SetPos":
			if len(args) >= 4 {
				if id, ok := varBindings[args[0]]; ok {
					if o, ok := doc.GetObject(id); ok {
						if x, ok1 := parseF64(args[1]); ok1 {
							if y, ok2 := parseF64(args[2]); ok2 {
								if z, ok3 := parseF64(args[3]); ok3 {
									o.Position = math3d.Vec3{X: x, Y: y, Z: z}
								}
							}
						}
					}
				}
			}
		case "NPC_SetFacingAngle":
			if len(args) >= 2 {
				if id, ok := varBindings[args[0]]; ok {
					if o, ok := doc.GetObject(id); ok {
						if ang, ok := parseF64(args[1]); ok {
							o.Rotation.Z = ang
						}
					}
				}
			}
		case "NPC_ApplyAnimation":
			if len(args) >= 3 {
				if id, ok := varBindings[args[0]]; ok {
					if o, ok := doc.GetObject(id); ok {
						if lib, okL := parsePawnString(args[1]); okL {
							if name, okN := parsePawnString(args[2]); okN {
								o.Extra["anim_lib"] = lib
								o.Extra["anim_name"] = name
							}
						}
					}
				}
			}
		case "NPC_SetVirtualWorld":
			if len(args) >= 2 {
				if id, ok := varBindings[args[0]]; ok {
					if o, ok := doc.GetObject(id); ok {
						o.WorldID = optI32(args, 1, o.WorldID)
					}
				}
			}
		case "NPC_SetInterior":
			if len(args) >= 2 {
				if id, ok := varBindings[args[0]]; ok {
					if o, ok := doc.GetObject(id); ok {
						o.InteriorID = optI32(args, 1, o.InteriorID)
					}
				}
			}

		case "CreateDynamicCircle", "CreateDynamicCylinder", "CreateDynamicSphere",
			"CreateDynamicRectangle", "CreateDynamicCuboid", "CreateDynamicCube":
			if len(args) >= 3 {
				x, ok0 := parseF64(args[0])
				y, ok1 := parseF64(args[1])
				if ok0 && ok1 {
					z := 0.0
					if fn != "CreateDynamicCircle" && fn != "CreateDynamicRectangle" {
						z = optF64(args, 2, 0.0)
					}
					if lbl == nil && lhs != "" {
						s := lhs
						lbl = &s
					}
					addedID = doc.InsertImportedObject(scene.PlacedObject{
						Kind: scene.KindArea, Position: math3d.Vec3{X: x, Y: y, Z: z},
						WorldID: -1, InteriorID: -1, Label: lbl, Group: grp,
						Extra: map[string]string{"area_shape": fn},
					})
					rep.ObjectsImported++
				}
			}

		default:
			if strings.HasPrefix(fn, "Create") || strings.HasPrefix(fn, "AddStatic") || strings.HasPrefix(fn, "AddPlayer") || strings.HasPrefix(fn, "GangZone") {
				rep.SkippedCalls = append(rep.SkippedCalls, fn)
			}
		}

		if addedID != 0 {
			if lhs != "" {
				varBindings[lhs] = addedID
			}
			if strings.Contains(comment, "@float") {
				if o, ok := doc.GetObject(addedID); ok {
					o.Extra["allow_floating"] = "1"
				}
			}
		}
	}
	return doc, rep
}

func applyImportedMaterial(doc *scene.MapDocument, id uint64, mat scene.MaterialOverride) {
	o, ok := doc.GetObject(id)
	if !ok {
		return
	}
	filtered := make([]scene.MaterialOverride, 0, len(o.Materials)+1)
	for _, m := range o.Materials {
		if m.Slot != mat.Slot {
			filtered = append(filtered, m)
		}
	}
	filtered = append(filtered, mat)
	for i := 1; i < len(filtered); i++ {
		for j := i; j > 0 && filtered[j-1].Slot > filtered[j].Slot; j-- {
			filtered[j-1], filtered[j] = filtered[j], filtered[j-1]
		}
	}
	o.Materials = filtered
}

func sanitizeIdent(name string) string {
	var sb strings.Builder
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	out := sb.String()
	if out == "" || unicode.IsDigit(rune(out[0])) {
		return "map_" + out
	}
	return out
}

func EscapePawnString(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			sb.WriteString(`\\`)
		case '"':
			sb.WriteString(`\"`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		default:
			sb.WriteByte(s[i])
		}
	}
	return sb.String()
}

func formatObjectComment(obj *scene.PlacedObject) string {
	var parts []string
	if obj.Label != nil {
		clean := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(*obj.Label, "\r", ""), "\n", ""))
		if clean != "" {
			parts = append(parts, clean)
		}
	}
	if obj.Group != nil && *obj.Group != "" {
		parts = append(parts, fmt.Sprintf(`@group("%s")`, EscapePawnString(*obj.Group)))
	}
	if mapcheck.IsExplicitlyFloating(obj) {
		parts = append(parts, "@float")
	}
	if len(parts) == 0 {
		return ""
	}
	return " // " + strings.Join(parts, " ")
}

func extraOr(m map[string]string, k, def string) string {
	if v, ok := m[k]; ok && v != "" {
		return v
	}
	return def
}

// ExportPawn renders a MapDocument to deterministic Native or Streamer Pawn code.
func ExportPawn(doc *scene.MapDocument) string {
	ident := sanitizeIdent(doc.MapName)
	var sb strings.Builder
	sb.WriteString("// Generated by Haumea Studio (Go core)\n")
	sb.WriteString("#tryinclude <open.mp>\n")
	sb.WriteString("#if !defined _INC_open_mp\n")
	sb.WriteString("    #include <a_samp>\n")
	sb.WriteString("#endif\n")
	if doc.Format == scene.PawnFormatStreamer {
		sb.WriteString("#include <streamer>\n")
	}
	sb.WriteByte('\n')

	if len(doc.Removals) > 0 {
		fmt.Fprintf(&sb, "stock Haumea_%s_RemoveWorldObjectsForPlayer(playerid)\n{\n", ident)
		for _, r := range doc.Removals {
			fmt.Fprintf(&sb, "\tRemoveBuildingForPlayer(playerid, %d, %.6f, %.6f, %.6f, %.2f);\n",
				r.ModelID, r.Position.X, r.Position.Y, r.Position.Z, r.Radius)
		}
		sb.WriteString("}\n\n")
	}

	fmt.Fprintf(&sb, "stock Haumea_%s_CreateObjects()\n{\n", ident)
	hasMatObj := false
	for i := range doc.Objects {
		if doc.Objects[i].Kind == scene.KindObject && len(doc.Objects[i].Materials) > 0 {
			hasMatObj = true
			break
		}
	}
	if hasMatObj {
		if doc.Format == scene.PawnFormatStreamer {
			sb.WriteString("\tnew STREAMER_TAG_OBJECT:tmpobjid;\n")
		} else {
			sb.WriteString("\tnew tmpobjid;\n")
		}
	}

	npcCounter := 0
	pathVars := map[string]string{}

	for i := range doc.Objects {
		o := &doc.Objects[i]
		comment := formatObjectComment(o)
		isStreamer := doc.Format == scene.PawnFormatStreamer

		switch o.Kind {
		case scene.KindObject:
			rot := [3]float64{o.Rotation.X, o.Rotation.Y, o.Rotation.Z}
			if o.SourceDegrees != nil {
				rot = *o.SourceDegrees
			}
			assign := ""
			if len(o.Materials) > 0 {
				assign = "tmpobjid = "
			}
			if isStreamer {
				fmt.Fprintf(&sb, "\t%sCreateDynamicObject(%d, %.6f, %.6f, %.6f, %.6f, %.6f, %.6f, %d, %d, -1, %.2f, %.2f);%s\n",
					assign, o.ModelID, o.Position.X, o.Position.Y, o.Position.Z, rot[0], rot[1], rot[2],
					o.WorldID, o.InteriorID, o.StreamDistance, o.DrawDistance, comment)
			} else if absDiff(float64(o.DrawDistance), 0.0) > 1e-3 && absDiff(float64(o.DrawDistance), 300.0) > 1e-3 {
				fmt.Fprintf(&sb, "\t%sCreateObject(%d, %.6f, %.6f, %.6f, %.6f, %.6f, %.6f, %.2f);%s\n",
					assign, o.ModelID, o.Position.X, o.Position.Y, o.Position.Z, rot[0], rot[1], rot[2], o.DrawDistance, comment)
			} else {
				fmt.Fprintf(&sb, "\t%sCreateObject(%d, %.6f, %.6f, %.6f, %.6f, %.6f, %.6f);%s\n",
					assign, o.ModelID, o.Position.X, o.Position.Y, o.Position.Z, rot[0], rot[1], rot[2], comment)
			}
			for _, m := range o.Materials {
				if m.Kind == "text" {
					bold := 0
					if m.Bold {
						bold = 1
					}
					if isStreamer {
						fmt.Fprintf(&sb, "\tSetDynamicObjectMaterialText(tmpobjid, %d, \"%s\", %d, \"%s\", %d, %d, 0x%08X, 0x%08X, %d);\n",
							m.Slot, EscapePawnString(m.Text), m.MaterialSize, EscapePawnString(m.FontFace), m.FontSize, bold, m.FontColorARGB, m.BackColorARGB, m.Alignment)
					} else {
						fmt.Fprintf(&sb, "\tSetObjectMaterialText(tmpobjid, \"%s\", %d, %d, \"%s\", %d, %d, 0x%08X, 0x%08X, %d);\n",
							EscapePawnString(m.Text), m.Slot, m.MaterialSize, EscapePawnString(m.FontFace), m.FontSize, bold, m.FontColorARGB, m.BackColorARGB, m.Alignment)
					}
				} else {
					if isStreamer {
						fmt.Fprintf(&sb, "\tSetDynamicObjectMaterial(tmpobjid, %d, %d, \"%s\", \"%s\", 0x%08X);\n",
							m.Slot, m.SourceModel, EscapePawnString(m.TxdName), EscapePawnString(m.TextureName), m.ColorARGB)
					} else {
						fmt.Fprintf(&sb, "\tSetObjectMaterial(tmpobjid, %d, %d, \"%s\", \"%s\", 0x%08X);\n",
							m.Slot, m.SourceModel, EscapePawnString(m.TxdName), EscapePawnString(m.TextureName), m.ColorARGB)
					}
				}
			}

		case scene.KindVehicle:
			c1 := extraOr(o.Extra, "color1", "-1")
			c2 := extraOr(o.Extra, "color2", "-1")
			respawn := extraOr(o.Extra, "respawn_delay", "-1")
			plate := o.Extra["plate"]
			if o.InteriorID > 0 || o.WorldID > 0 || plate != "" {
				fmt.Fprintf(&sb, "\t{ new tmpveh = CreateVehicle(%d, %.6f, %.6f, %.6f, %.6f, %s, %s, %s);%s\n",
					o.ModelID, o.Position.X, o.Position.Y, o.Position.Z, o.Rotation.Z, c1, c2, respawn, comment)
				if o.InteriorID > 0 {
					fmt.Fprintf(&sb, "\t  LinkVehicleToInterior(tmpveh, %d);\n", o.InteriorID)
				}
				if o.WorldID > 0 {
					fmt.Fprintf(&sb, "\t  SetVehicleVirtualWorld(tmpveh, %d);\n", o.WorldID)
				}
				if plate != "" {
					fmt.Fprintf(&sb, "\t  SetVehicleNumberPlate(tmpveh, \"%s\");\n", EscapePawnString(plate))
				}
				sb.WriteString("\t}\n")
			} else {
				fmt.Fprintf(&sb, "\tCreateVehicle(%d, %.6f, %.6f, %.6f, %.6f, %s, %s, %s);%s\n",
					o.ModelID, o.Position.X, o.Position.Y, o.Position.Z, o.Rotation.Z, c1, c2, respawn, comment)
			}

		case scene.KindPickup:
			ptype := extraOr(o.Extra, "pickup_type", "2")
			sd := o.StreamDistance
			if sd <= 0 {
				sd = 200.0
			}
			if isStreamer {
				fmt.Fprintf(&sb, "\tCreateDynamicPickup(%d, %s, %.6f, %.6f, %.6f, %d, %d, -1, %.2f);%s\n",
					o.ModelID, ptype, o.Position.X, o.Position.Y, o.Position.Z, o.WorldID, o.InteriorID, sd, comment)
			} else {
				fmt.Fprintf(&sb, "\tCreatePickup(%d, %s, %.6f, %.6f, %.6f, %d);%s\n",
					o.ModelID, ptype, o.Position.X, o.Position.Y, o.Position.Z, o.WorldID, comment)
			}

		case scene.KindLabel:
			txt := extraOr(o.Extra, "text", "Label")
			col := extraOr(o.Extra, "color", "0xFFFFFFFF")
			dd := o.DrawDistance
			if dd <= 0 {
				dd = 25.0
			}
			sd := o.StreamDistance
			if sd <= 0 {
				sd = max(dd, float32(20.0))
			}
			if isStreamer {
				fmt.Fprintf(&sb, "\tCreateDynamic3DTextLabel(\"%s\", %s, %.6f, %.6f, %.6f, %.2f, INVALID_PLAYER_ID, INVALID_VEHICLE_ID, 1, %d, %d, -1, %.2f);%s\n",
					EscapePawnString(txt), col, o.Position.X, o.Position.Y, o.Position.Z, dd, o.WorldID, o.InteriorID, sd, comment)
			} else {
				fmt.Fprintf(&sb, "\tCreate3DTextLabel(\"%s\", %s, %.6f, %.6f, %.6f, %.2f, %d, 1);%s\n",
					EscapePawnString(txt), col, o.Position.X, o.Position.Y, o.Position.Z, dd, o.WorldID, comment)
			}

		case scene.KindActor:
			lib, name := o.Extra["anim_lib"], o.Extra["anim_name"]
			hasAnim := lib != "" && name != ""
			sd := o.StreamDistance
			if sd <= 0 {
				sd = 200.0
			}
			if isStreamer {
				if hasAnim {
					fmt.Fprintf(&sb, "\t{ new STREAMER_TAG_ACTOR:tmpact = CreateDynamicActor(%d, %.6f, %.6f, %.6f, %.6f, 1, 100.00, %d, %d, -1, %.2f);%s\n",
						o.ModelID, o.Position.X, o.Position.Y, o.Position.Z, o.Rotation.Z, o.WorldID, o.InteriorID, sd, comment)
					fmt.Fprintf(&sb, "\t  ApplyDynamicActorAnimation(tmpact, \"%s\", \"%s\", 4.10, 1, 0, 0, 0, 0); }\n",
						EscapePawnString(lib), EscapePawnString(name))
				} else {
					fmt.Fprintf(&sb, "\tCreateDynamicActor(%d, %.6f, %.6f, %.6f, %.6f, 1, 100.00, %d, %d, -1, %.2f);%s\n",
						o.ModelID, o.Position.X, o.Position.Y, o.Position.Z, o.Rotation.Z, o.WorldID, o.InteriorID, sd, comment)
				}
			} else if hasAnim || o.WorldID > 0 {
				fmt.Fprintf(&sb, "\t{ new tmpact = CreateActor(%d, %.6f, %.6f, %.6f, %.6f);%s\n",
					o.ModelID, o.Position.X, o.Position.Y, o.Position.Z, o.Rotation.Z, comment)
				if o.WorldID > 0 {
					fmt.Fprintf(&sb, "\t  SetActorVirtualWorld(tmpact, %d);\n", o.WorldID)
				}
				if hasAnim {
					fmt.Fprintf(&sb, "\t  ApplyActorAnimation(tmpact, \"%s\", \"%s\", 4.10, 1, 0, 0, 0, 0);\n",
						EscapePawnString(lib), EscapePawnString(name))
				}
				sb.WriteString("\t}\n")
			} else {
				fmt.Fprintf(&sb, "\tCreateActor(%d, %.6f, %.6f, %.6f, %.6f);%s\n",
					o.ModelID, o.Position.X, o.Position.Y, o.Position.Z, o.Rotation.Z, comment)
			}

		case scene.KindClass:
			fmt.Fprintf(&sb, "\tAddPlayerClass(%d, %.6f, %.6f, %.6f, %.6f, 0, 0, 0, 0, 0, 0);%s\n",
				o.ModelID, o.Position.X, o.Position.Y, o.Position.Z, o.Rotation.Z, comment)

		case scene.KindGangzone:
			minX := parseOrF64(o.Extra["min_x"], o.Position.X-10)
			minY := parseOrF64(o.Extra["min_y"], o.Position.Y-10)
			maxX := parseOrF64(o.Extra["max_x"], o.Position.X+10)
			maxY := parseOrF64(o.Extra["max_y"], o.Position.Y+10)
			if col := o.Extra["color"]; col != "" {
				fmt.Fprintf(&sb, "\t{ new tmpgz = GangZoneCreate(%.6f, %.6f, %.6f, %.6f);%s\n\t  GangZoneShowForAll(tmpgz, %s);\n\t}\n",
					minX, minY, maxX, maxY, comment, col)
			} else {
				fmt.Fprintf(&sb, "\tGangZoneCreate(%.6f, %.6f, %.6f, %.6f);%s\n", minX, minY, maxX, maxY, comment)
			}

		case scene.KindMapicon:
			iconType := extraOr(o.Extra, "icon_type", strconv.Itoa(int(o.ModelID)))
			col := extraOr(o.Extra, "color", "0x00000000")
			if isStreamer {
				sd := o.StreamDistance
				if sd <= 0 {
					sd = 200.0
				}
				fmt.Fprintf(&sb, "\tCreateDynamicMapIcon(%.6f, %.6f, %.6f, %s, %s, %d, %d, -1, %.2f);%s\n",
					o.Position.X, o.Position.Y, o.Position.Z, iconType, col, o.WorldID, o.InteriorID, sd, comment)
			} else {
				fmt.Fprintf(&sb, "\tSetPlayerMapIcon(0, %d, %.6f, %.6f, %.6f, %s, %s, MAPICON_LOCAL);%s\n",
					o.ID%100, o.Position.X, o.Position.Y, o.Position.Z, iconType, col, comment)
			}

		case scene.KindCheckpoint:
			sz := extraOr(o.Extra, "size", "3.00")
			sd := o.StreamDistance
			if sd <= 0 {
				sd = 200.0
			}
			if o.Extra["checkpoint_kind"] == "race" {
				fmt.Fprintf(&sb, "\tCreateDynamicRaceCP(%s, %.6f, %.6f, %.6f, %s, %s, %s, %s, %d, %d, -1, %.2f);%s\n",
					extraOr(o.Extra, "race_type", "0"), o.Position.X, o.Position.Y, o.Position.Z,
					extraOr(o.Extra, "next_x", "0.0"), extraOr(o.Extra, "next_y", "0.0"), extraOr(o.Extra, "next_z", "0.0"),
					sz, o.WorldID, o.InteriorID, sd, comment)
			} else {
				fmt.Fprintf(&sb, "\tCreateDynamicCP(%.6f, %.6f, %.6f, %s, %d, %d, -1, %.2f);%s\n",
					o.Position.X, o.Position.Y, o.Position.Z, sz, o.WorldID, o.InteriorID, sd, comment)
			}

		case scene.KindNpc:
			npcName := o.Extra["npc_name"]
			if npcName == "" && o.Label != nil {
				npcName = *o.Label
			}
			if npcName == "" {
				npcName = "Bot"
			}
			vName := fmt.Sprintf("npc_%d", npcCounter)
			npcCounter++
			floatTag := ""
			if mapcheck.IsExplicitlyFloating(o) {
				floatTag = " // @float"
			}
			fmt.Fprintf(&sb, "\tnew %s = NPC_Create(\"%s\");%s\n", vName, EscapePawnString(npcName), floatTag)
			fmt.Fprintf(&sb, "\tNPC_Spawn(%s);\n", vName)
			fmt.Fprintf(&sb, "\tNPC_SetSkin(%s, %d);\n", vName, o.ModelID)
			fmt.Fprintf(&sb, "\tNPC_SetPos(%s, %.6f, %.6f, %.6f);\n", vName, o.Position.X, o.Position.Y, o.Position.Z)
			fmt.Fprintf(&sb, "\tNPC_SetFacingAngle(%s, %.6f);\n", vName, o.Rotation.Z)
			if o.WorldID > 0 {
				fmt.Fprintf(&sb, "\tNPC_SetVirtualWorld(%s, %d);\n", vName, o.WorldID)
			}
			if o.InteriorID > 0 {
				fmt.Fprintf(&sb, "\tNPC_SetInterior(%s, %d);\n", vName, o.InteriorID)
			}
			if lib, name := o.Extra["anim_lib"], o.Extra["anim_name"]; lib != "" && name != "" {
				fmt.Fprintf(&sb, "\tNPC_ApplyAnimation(%s, \"%s\", \"%s\", 4.1, true, false, false, false, 0);\n",
					vName, EscapePawnString(lib), EscapePawnString(name))
			}

		case scene.KindPathpoint:
			pkey := extraOr(o.Extra, "path", "path_0")
			pvar, ok := pathVars[pkey]
			if !ok {
				pvar = fmt.Sprintf("npc_path_%d", len(pathVars))
				pathVars[pkey] = pvar
				fmt.Fprintf(&sb, "\tnew %s = NPC_CreatePath();\n", pvar)
			}
			fmt.Fprintf(&sb, "\tNPC_AddPointToPath(%s, %.6f, %.6f, %.6f, %s);\n",
				pvar, o.Position.X, o.Position.Y, o.Position.Z, extraOr(o.Extra, "stop_range", "0.50"))

		case scene.KindSound:
			fmt.Fprintf(&sb, "\tPlayAudioStreamForPlayer(0, \"%s\", %.6f, %.6f, %.6f, %s, true);%s\n",
				EscapePawnString(extraOr(o.Extra, "url", "http://example.com/audio.mp3")),
				o.Position.X, o.Position.Y, o.Position.Z, extraOr(o.Extra, "radius", "40.00"), comment)

		case scene.KindArea:
			rad := extraOr(o.Extra, "radius", "10.00")
			if isStreamer {
				fmt.Fprintf(&sb, "\tCreateDynamicSphere(%.6f, %.6f, %.6f, %s, %d, %d);%s\n",
					o.Position.X, o.Position.Y, o.Position.Z, rad, o.WorldID, o.InteriorID, comment)
			} else {
				fmt.Fprintf(&sb, "\t// Area at %.6f, %.6f, %.6f (r=%s)%s\n",
					o.Position.X, o.Position.Y, o.Position.Z, rad, comment)
			}
		}
	}
	sb.WriteString("}\n")
	return sb.String()
}

func absDiff(a, b float64) float64 {
	if a > b {
		return a - b
	}
	return b - a
}

func parseOrF64(s string, def float64) float64 {
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f
	}
	return def
}
