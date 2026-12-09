package ipc

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/tinwritescode/haumea-studio-go/pkg/gta"
	"github.com/tinwritescode/haumea-studio-go/pkg/mapcheck"
	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
	"github.com/tinwritescode/haumea-studio-go/pkg/pawn"
	"github.com/tinwritescode/haumea-studio-go/pkg/render"
	"github.com/tinwritescode/haumea-studio-go/pkg/scene"
)

const WorldInstanceBaseID = uint64(1_000_000)

var SupportedCommands = []string{
	"ping", "capabilities", "editor_info", "multiplayer_status",
	"map_status", "map_new", "map_open", "map_merge", "save", "pawn_code", "export",
	"session_begin", "session_status", "session_commit", "session_rollback", "scene",
	"list", "list_page", "scene_bounds", "inspect_zone", "inspect_zone_page",
	"camera_context", "camera", "camera_move", "camera_back", "capture", "capture_screen", "capture_pose", "screen_grid",
	"place", "place_element", "batch", "transform", "transform3d", "properties",
	"material", "material_text", "material_clear", "delete", "clear", "undo", "redo", "history",
	"select", "selection", "clipboard", "selection_sets", "maptool", "suppress_world_models",
	"map_check", "validate", "validate_zone", "catalog", "asset_detail", "asset_probe", "asset_preview",
	"model_filter", "model_meta", "texture_search", "favourites",
	"raycast_segment", "screen_to_world", "surface_grid", "analyze_placement", "resolve_placement", "fit_terrain",
	"environment", "world", "interiors", "coordinate_pin", "workspace", "view",
	"textdraws", "textdraw_add", "textdraw_delete", "textdraw_set", "textdraw_new", "textdraw_open", "textdraw_save",
	"prefab_list", "prefab_place", "prefab_save", "nodes_status", "nodes", "nodes_add", "radar_layers",
	"mission_publish", "mission_get", "mission_clear", "filterscript_export", "filterscript_import",
	"scene_architecture", "play_start", "play_stop", "play_step", "play_state", "playtest_run", "record_video",
}

var elementKindsPublic = []string{
	"object", "vehicle", "pickup", "label", "actor", "class",
	"gangzone", "mapicon", "npc", "pathpoint", "sound", "checkpoint",
}

func fieldAt(fields []string, idx int) string {
	if idx < len(fields) {
		return fields[idx]
	}
	return ""
}

func parseF64Arg(fields []string, idx int, def float64) float64 {
	if idx < len(fields) && fields[idx] != "" {
		if f, err := strconv.ParseFloat(fields[idx], 64); err == nil {
			return f
		}
	}
	return def
}

func parseIntArg(fields []string, idx, def int) int {
	if idx < len(fields) && fields[idx] != "" {
		if n, err := strconv.Atoi(fields[idx]); err == nil {
			return n
		}
	}
	return def
}

func parseU64Arg(fields []string, idx int) (uint64, error) {
	if idx >= len(fields) {
		return 0, errors.New("missing instance_id")
	}
	return strconv.ParseUint(strings.TrimSpace(fields[idx]), 10, 64)
}

func parseU64CSV(s string) []uint64 {
	var out []uint64
	for _, p := range strings.Split(s, ",") {
		if id, err := strconv.ParseUint(strings.TrimSpace(p), 10, 64); err == nil {
			out = append(out, id)
		}
	}
	return out
}

func parseI32CSV(s string) []int32 {
	var out []int32
	for _, p := range strings.Split(s, ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(p), 10, 32); err == nil {
			out = append(out, int32(id))
		}
	}
	return out
}

func parseVec3CSV(s string) (math3d.Vec3, bool) {
	parts := strings.Split(s, ",")
	if len(parts) < 3 {
		return math3d.Vec3{}, false
	}
	x, e0 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	y, e1 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	z, e2 := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
	if e0 != nil || e1 != nil || e2 != nil {
		return math3d.Vec3{}, false
	}
	return math3d.Vec3{X: x, Y: y, Z: z}, true
}

func parseU32Color(s string, def uint32) uint32 {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		if v, err := strconv.ParseUint(s[2:], 16, 32); err == nil {
			return uint32(v)
		}
	}
	if v, err := strconv.ParseUint(s, 10, 32); err == nil {
		return uint32(v)
	}
	return def
}

func requireSession(doc *scene.MapDocument, agent string) error {
	if _, ok := doc.HasSession(agent); !ok {
		return errors.New("begin a scratch session before mutating the scene")
	}
	return nil
}

func mapStatusJSON(state *EngineState) map[string]any {
	doc := state.Document
	pathStr := ""
	if doc.Path != nil {
		pathStr = *doc.Path
	}
	areaRemovals := make([]map[string]any, 0, len(doc.Removals))
	for _, r := range doc.Removals {
		areaRemovals = append(areaRemovals, map[string]any{
			"position": r.Position.Array(),
			"radius":   r.Radius,
		})
	}
	return map[string]any{
		"path":            pathStr,
		"untitled":        doc.Path == nil,
		"format":          doc.Format,
		"text_encoding":   doc.TextEncoding,
		"unsaved_changes": doc.Dirty,
		"changed_on_disk": false,
		"agent_scope":     state.AgentScope,
		"elements":        len(doc.Objects),
		"area_removals":   areaRemovals,
	}
}

func instanceJSON(o *scene.PlacedObject, game *gta.GameMount, withAgentFlag bool) map[string]any {
	name := fmt.Sprintf("model_%d", o.ModelID)
	if o.Label != nil && *o.Label != "" {
		name = *o.Label
	} else if game != nil {
		if def, ok := game.GetModel(o.ModelID); ok {
			name = def.ModelName
		}
	}
	props := map[string]any{
		"world":           o.WorldID,
		"interior":        o.InteriorID,
		"draw_distance":   o.DrawDistance,
		"stream_distance": o.StreamDistance,
	}
	if o.Label != nil {
		props["name"] = *o.Label
	}
	if o.Group != nil {
		props["group"] = *o.Group
	}
	for k, v := range o.Extra {
		props[k] = v
	}
	m := map[string]any{
		"instance_id": o.ID,
		"object_key":  fmt.Sprintf("runtime:%d", o.ID),
		"model_id":    o.ModelID,
		"name":        name,
		"position":    o.Position.Array(),
		"rotation":    o.Rotation.Array(),
		"kind":        o.Kind,
		"properties":  props,
	}
	if withAgentFlag {
		m["agent_scene"] = true
	}
	if len(o.Materials) > 0 {
		mats := make([]map[string]any, 0, len(o.Materials))
		for _, mat := range o.Materials {
			if mat.Kind == "text" {
				mats = append(mats, map[string]any{
					"slot":             mat.Slot,
					"kind":             "text",
					"material_size":    mat.MaterialSize,
					"font_size":        mat.FontSize,
					"bold":             mat.Bold,
					"text_color":       fmt.Sprintf("0x%08X", mat.FontColorARGB),
					"background_color": fmt.Sprintf("0x%08X", mat.BackColorARGB),
					"alignment":        mat.Alignment,
					"font":             mat.FontFace,
					"text":             mat.Text,
				})
			} else {
				mats = append(mats, map[string]any{
					"slot":     mat.Slot,
					"kind":     "texture",
					"model_id": mat.SourceModel,
					"color":    fmt.Sprintf("0x%08X", mat.ColorARGB),
					"txd":      mat.TxdName,
					"texture":  mat.TextureName,
				})
			}
		}
		m["materials"] = mats
	}
	return m
}

func worldInstanceJSON(idx int, inst gta.IplInstance, game *gta.GameMount) map[string]any {
	name := inst.ModelName
	if name == "" && game != nil {
		if def, ok := game.GetModel(inst.ModelID); ok {
			name = def.ModelName
		}
	}
	rot := math3d.RwQuatToRotationDegrees(inst.Rotation)
	return map[string]any{
		"instance_id": WorldInstanceBaseID + uint64(idx),
		"object_key":  fmt.Sprintf("world:%d", idx),
		"model_id":    inst.ModelID,
		"name":        name,
		"position":    inst.Position.Array(),
		"rotation":    rot.Array(),
		"agent_scene": false,
		"kind":        "object",
		"properties":  map[string]any{"interior": inst.Interior},
	}
}

func pageMeta(offset, limit, returned, total int) map[string]any {
	var next any
	if offset+returned < total {
		next = offset + returned
	}
	return map[string]any{
		"offset":      offset,
		"limit":       limit,
		"returned":    returned,
		"total":       total,
		"next_offset": next,
	}
}

func supportEvalJSON(profile string, grid int, ev mapcheck.GroundSupportEval) map[string]any {
	valid := ev.Status == mapcheck.GroundGrounded || ev.Status == mapcheck.GroundExempt
	return map[string]any{
		"contract":               "terrain-support-v1",
		"profile":                profile,
		"sample_grid":            grid,
		"max_floating_clearance": mapcheck.FloatingThresholdM,
		"max_penetration":        -mapcheck.BuriedThresholdM,
		"max_support_relief":     0.40,
		"analyzed":               true,
		"valid":                  valid,
		"floating":               ev.Status == mapcheck.GroundFloating,
		"embedded":               ev.Status == mapcheck.GroundBuried,
		"allow_floating":         ev.ExplicitlyFloating,
		"unsupported_relief":     false,
		"missing_support":        ev.Status == mapcheck.GroundNoGroundBelow,
		"min_clearance":          ev.Clearance,
		"max_clearance":          ev.Clearance,
		"support_relief":         0.0,
	}
}

func defaultModelForKind(kind scene.ElementKind) int32 {
	switch kind {
	case scene.KindVehicle:
		return 411
	case scene.KindPickup:
		return 1240
	case scene.KindActor, scene.KindClass, scene.KindNpc:
		return 0
	case scene.KindCheckpoint:
		return 1317
	case scene.KindPathpoint:
		return 1318
	case scene.KindSound:
		return 2232
	case scene.KindLabel:
		return 1239
	default:
		return 19353
	}
}

func resolveModelField(raw string, game *gta.GameMount, fallback int32) int32 {
	if raw == "" {
		return fallback
	}
	if n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 32); err == nil {
		return int32(n)
	}
	if game != nil {
		if def, ok := game.ResolveModelQuery(raw); ok {
			return def.ID
		}
	}
	return fallback
}

// HandleCommand dispatches any of the 99 HAUMEA_IPC/1 commands against state.
func HandleCommand(state *EngineState, transportName, agent, cmd string, fields []string) (body map[string]any, errExtra map[string]any, mutated bool, err error) {
	switch cmd {
	case "mission_publish", "mission_get", "mission_clear", "filterscript_export", "filterscript_import",
		"scene_architecture", "play_start", "play_stop", "play_step", "play_state", "playtest_run", "record_video":
		b, mut, e := handleMissionCommand(state, cmd, fields)
		return b, nil, mut, e
	}

	// Render commands run off-lock after capturing snapshot.
	switch cmd {
	case "capture", "capture_screen", "capture_pose":
		return handleCaptureCommand(state, cmd, fields)
	case "asset_preview":
		return handleAssetPreviewCommand(state, fields)
	}

	state.Mu.Lock()
	defer state.Mu.Unlock()

	switch cmd {
	case "ping":
		return map[string]any{"result": "pong"}, nil, false, nil

	case "capabilities":
		return map[string]any{
			"engine":        "haumea",
			"build_id":      "haumea-go-0.1.0",
			"transport":     transportName,
			"limits":        map[string]any{"max_request_bytes": MaxRequestBytes, "max_response_bytes": MaxResponseBytes, "max_page_items": 256},
			"observation":   []string{"rgb_capture", "screen_ray_depth", "screen_ray_object_id"},
			"identity":      map[string]any{"instance_id": "process_local", "object_key": "checkpoint_manifest"},
			"commands":      SupportedCommands,
			"element_kinds": elementKindsPublic,
		}, nil, false, nil

	case "editor_info":
		gameDir := ""
		if state.Game != nil {
			gameDir = state.Game.GameDir()
		}
		return map[string]any{
			"executable":      state.ExecutablePath,
			"game":            gameDir,
			"data_dir":        state.DataDir,
			"background":      false,
			"can_hide_window": false,
		}, nil, false, nil

	case "multiplayer_status":
		return map[string]any{
			"state": "off", "port": 0, "self": 0, "elements": len(state.Document.Objects),
			"code": "", "session": "", "ipv6": "",
			"upnp":        map[string]any{"state": "off", "external": "", "error": ""},
			"status":      "offline", "accounts": false, "fingerprint": "", "role": "builder", "room": "", "ping": -1,
			"admin_reply": map[string]any{"seq": 0, "ok": false, "text": "", "data": ""},
			"lobby":       []any{}, "peers": []any{},
		}, nil, false, nil

	case "map_status":
		return map[string]any{"map": mapStatusJSON(state)}, nil, false, nil

	case "map_new":
		discard := parseBoolFlag(fieldAt(fields, 0))
		if state.Document.HasAnySession() {
			return nil, nil, false, errors.New("finish active edit session before creating a new map")
		}
		if state.Document.Dirty && !discard {
			return nil, nil, false, errors.New("map has unsaved changes; pass discard=true")
		}
		state.Document = scene.NewMapDocument("untitled", scene.PawnFormatStreamer)
		state.BumpScene()
		return map[string]any{"map": mapStatusJSON(state)}, nil, true, nil

	case "map_open":
		p := fieldAt(fields, 0)
		discard := parseBoolFlag(fieldAt(fields, 1))
		if state.Document.Dirty && !discard {
			return nil, nil, false, errors.New("map has unsaved changes; pass discard=true")
		}
		src, err := gta.ReadTextLossy(p)
		if err != nil {
			return nil, nil, false, err
		}
		doc, rep := pawn.ParseMapFile(p, src)
		state.Document = doc
		state.BumpScene()
		return map[string]any{
			"map": mapStatusJSON(state),
			"import": map[string]any{
				"placed": rep.ObjectsImported, "removed_buildings": rep.RemovalsImported,
				"unreadable_calls": rep.UnreadableCalls, "unknown_model_objects": 0,
				"unmatched_removals": 0, "unresolved_links": 0, "left_out": rep.SkippedCalls,
			},
		}, nil, true, nil

	case "map_merge":
		if err := requireSession(state.Document, agent); err != nil {
			return nil, nil, false, err
		}
		p := fieldAt(fields, 0)
		src, err := gta.ReadTextLossy(p)
		if err != nil {
			return nil, nil, false, err
		}
		mergedDoc, rep := pawn.ParseMapFile(p, src)
		for _, o := range mergedDoc.Objects {
			state.Document.InsertImportedObject(o)
		}
		for _, r := range mergedDoc.Removals {
			state.Document.InsertImportedRemoval(r.ModelID, r.Position, r.Radius)
		}
		state.Document.Dirty = true
		state.BumpScene()
		return map[string]any{
			"map": mapStatusJSON(state), "merged": len(mergedDoc.Objects), "skipped": len(rep.SkippedCalls),
			"import": map[string]any{"placed": rep.ObjectsImported, "removed_buildings": rep.RemovalsImported},
		}, nil, true, nil

	case "save":
		if state.Document.HasAnySession() {
			return nil, nil, false, errors.New("commit or rollback active edit session before saving")
		}
		p := fieldAt(fields, 0)
		if p == "" && state.Document.Path != nil {
			p = *state.Document.Path
		}
		if p == "" {
			return nil, nil, false, errors.New("save path is required for untitled map")
		}
		if fmtArg := fieldAt(fields, 1); fmtArg == "native" || fmtArg == "streamer" {
			state.Document.SetFormat(scene.PawnFormat(fmtArg))
		}
		if enc := fieldAt(fields, 2); enc != "" {
			state.Document.TextEncoding = enc
		}
		code := pawn.ExportPawn(state.Document)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return nil, nil, false, err
		}
		if err := os.WriteFile(p, []byte(code), 0o644); err != nil {
			return nil, nil, false, err
		}
		state.Document.Path = &p
		state.Document.MarkClean()
		return map[string]any{"map": mapStatusJSON(state)}, nil, true, nil

	case "pawn_code":
		op := fieldAt(fields, 0)
		kv := parseKV(fields[min(1, len(fields)):])
		if op == "set" {
			if err := requireSession(state.Document, agent); err != nil {
				return nil, nil, false, err
			}
			doc, _ := pawn.ParsePawn(state.Document.MapName, kv["text"])
			doc.Path = state.Document.Path
			state.Document.Objects = doc.Objects
			state.Document.Removals = doc.Removals
			state.Document.Format = doc.Format
			state.Document.Dirty = true
			state.BumpScene()
		}
		full := pawn.ExportPawn(state.Document)
		off := max(parseIntArg([]string{kv["offset"]}, 0, 0), 0)
		maxB := parseIntArg([]string{kv["max_bytes"]}, 0, len(full))
		sliceText := ""
		if off < len(full) {
			sliceText = full[off:min(off+max(maxB, 0), len(full))]
		}
		pStr := ""
		if state.Document.Path != nil {
			pStr = *state.Document.Path
		}
		return map[string]any{
			"file": pStr, "follows_map": true, "unsaved_changes": state.Document.Dirty,
			"format": state.Document.Format, "encoding": state.Document.TextEncoding,
			"mode": "map", "length": len(full), "offset": off, "text": sliceText,
		}, nil, op == "set", nil

	case "export":
		kv := parseKV(fields)
		p := kv["path"]
		if p != "" {
			code := pawn.ExportPawn(state.Document)
			if err := os.WriteFile(p, []byte(code), 0o644); err != nil {
				return nil, nil, false, err
			}
		}
		return map[string]any{"path": p, "exported": len(state.Document.Objects), "skipped": 0}, nil, false, nil

	case "session_begin":
		sid := fieldAt(fields, 0)
		if sid == "" {
			sid = "session_1"
		}
		n, err := state.Document.BeginSession(agent, sid)
		if err != nil {
			return nil, nil, false, err
		}
		return map[string]any{"session_id": sid, "snapshot_instances": n}, nil, false, nil

	case "session_status":
		sid, active := state.Document.HasSession(agent)
		return map[string]any{
			"active": active, "session_id": sid, "live_instances": len(state.Document.Objects),
			"logical_path": state.LogicalPath, "physical_path": state.PhysicalPath, "map": mapStatusJSON(state),
		}, nil, false, nil

	case "session_commit":
		sid, n, err := state.Document.CommitSession(agent)
		if err != nil {
			return nil, nil, false, err
		}
		return map[string]any{"committed_session": sid, "live_instances": n}, nil, true, nil

	case "session_rollback":
		sid, n, err := state.Document.RollbackSession(agent)
		if err != nil {
			return nil, nil, false, err
		}
		state.BumpScene()
		return map[string]any{"rolled_back_session": sid, "live_instances": n}, nil, true, nil

	case "scene":
		state.LogicalPath = fieldAt(fields, 0)
		state.PhysicalPath = fieldAt(fields, 1)
		state.AgentScope = "scratch_ipl"
		return map[string]any{"logical_path": state.LogicalPath, "physical_path": state.PhysicalPath}, nil, false, nil

	case "list":
		insts := make([]map[string]any, 0, len(state.Document.Objects))
		for i := range state.Document.Objects {
			insts = append(insts, instanceJSON(&state.Document.Objects[i], state.Game, false))
		}
		return map[string]any{"instances": insts}, nil, false, nil

	case "list_page":
		off := max(parseIntArg(fields, 0, 0), 0)
		lim := max(min(parseIntArg(fields, 1, 64), 256), 1)
		hasFilter := len(fields) >= 5 && fields[2] != "" && fields[3] != "" && fields[4] != ""
		cx, cy, rad := parseF64Arg(fields, 2, 0), parseF64Arg(fields, 3, 0), parseF64Arg(fields, 4, 0)
		objs := slices.Clone(state.Document.Objects)
		sort.Slice(objs, func(i, j int) bool { return objs[i].ID < objs[j].ID })
		var filtered []scene.PlacedObject
		for _, o := range objs {
			if hasFilter && o.Position.Dist2D(math3d.Vec3{X: cx, Y: cy}) > rad {
				continue
			}
			filtered = append(filtered, o)
		}
		items := []map[string]any{}
		for i := off; i < min(off+lim, len(filtered)); i++ {
			items = append(items, instanceJSON(&filtered[i], state.Game, false))
		}
		return map[string]any{"items": items, "page": pageMeta(off, lim, len(items), len(filtered))}, nil, false, nil

	case "scene_bounds":
		if len(state.Document.Objects) == 0 {
			return nil, nil, false, errors.New("scene is empty")
		}
		bmin := state.Document.Objects[0].Position.Array()
		bmax := bmin
		for _, o := range state.Document.Objects[1:] {
			a := o.Position.Array()
			for i := 0; i < 3; i++ {
				bmin[i] = min(bmin[i], a[i])
				bmax[i] = max(bmax[i], a[i])
			}
		}
		center := [3]float64{(bmin[0] + bmax[0]) / 2, (bmin[1] + bmax[1]) / 2, (bmin[2] + bmax[2]) / 2}
		return map[string]any{
			"bounds":         map[string]any{"min": bmin, "max": bmax, "center": center},
			"instance_count": len(state.Document.Objects),
		}, nil, false, nil

	case "inspect_zone", "inspect_zone_page":
		cx, cy := parseF64Arg(fields, 0, 0), parseF64Arg(fields, 1, 0)
		rad := max(parseF64Arg(fields, 2, 100.0), 1.0)
		var all []map[string]any
		for i := range state.Document.Objects {
			o := &state.Document.Objects[i]
			if o.Position.Dist2D(math3d.Vec3{X: cx, Y: cy}) <= rad {
				all = append(all, instanceJSON(o, state.Game, true))
			}
		}
		if state.Game != nil {
			worldInsts := state.Game.WorldInstances()
			for _, idx := range state.Game.WorldInstancesInRadius(cx, cy, rad) {
				inst := worldInsts[idx]
				if state.Game.IsLodInstance(inst) || gta.IsWorldInstanceRemoved(inst, state.Document.Removals) {
					continue
				}
				all = append(all, worldInstanceJSON(idx, inst, state.Game))
			}
		}
		if cmd == "inspect_zone" {
			lim := max(min(parseIntArg(fields, 3, 500), 2000), 1)
			trunc := len(all) > lim
			if trunc {
				all = all[:lim]
			}
			if all == nil {
				all = []map[string]any{}
			}
			return map[string]any{"objects": all, "truncated": trunc}, nil, false, nil
		}
		off := max(parseIntArg(fields, 3, 0), 0)
		lim := max(min(parseIntArg(fields, 4, 64), 256), 1)
		items := []map[string]any{}
		for i := off; i < min(off+lim, len(all)); i++ {
			items = append(items, all[i])
		}
		return map[string]any{"items": items, "page": pageMeta(off, lim, len(items), len(all))}, nil, false, nil

	case "camera_context":
		return map[string]any{"camera": state.Camera.ToJSON(state.CameraRevision)}, nil, false, nil

	case "camera":
		px, py, pz := parseF64Arg(fields, 0, state.Camera.Position[0]), parseF64Arg(fields, 1, state.Camera.Position[1]), parseF64Arg(fields, 2, state.Camera.Position[2])
		tx, ty, tz := parseF64Arg(fields, 3, state.Camera.Target[0]), parseF64Arg(fields, 4, state.Camera.Target[1]), parseF64Arg(fields, 5, state.Camera.Target[2])
		fov := math3d.Clamp(parseF64Arg(fields, 6, state.Camera.Fov), 20, 120)
		state.PushCameraBack()
		state.Camera.Position = [3]float64{px, py, pz}
		state.Camera.Target = [3]float64{tx, ty, tz}
		state.Camera.Fov = fov
		state.CameraRevision++
		return map[string]any{"result": "camera_set", "camera_revision": state.CameraRevision}, nil, true, nil

	case "camera_move":
		mode := fieldAt(fields, 0)
		state.PushCameraBack()
		switch mode {
		case "pose":
			state.Camera.Position = [3]float64{parseF64Arg(fields, 1, 0), parseF64Arg(fields, 2, 0), parseF64Arg(fields, 3, 10)}
			state.Camera.Target = [3]float64{parseF64Arg(fields, 4, 0), parseF64Arg(fields, 5, 10), parseF64Arg(fields, 6, 10)}
		case "frame":
			cx, cy, cz := parseF64Arg(fields, 1, 0), parseF64Arg(fields, 2, 0), parseF64Arg(fields, 3, 10)
			dist := max(parseF64Arg(fields, 5, 18), 2.0)
			state.Camera.Target = [3]float64{cx, cy, cz}
			state.Camera.Position = [3]float64{cx - dist*0.7, cy - dist*0.7, cz + dist*0.45}
		default:
			ids := parseU64CSV(mode)
			if len(ids) == 0 && len(state.SelectedIDs) > 0 {
				ids = state.SelectedIDs
			}
			dist := max(parseF64Arg(fields, 1, 15), 2.0)
			if len(ids) > 0 {
				if o, ok := state.Document.GetObject(ids[0]); ok {
					state.Camera.Target = o.Position.Array()
					state.Camera.Position = [3]float64{o.Position.X - dist*0.7, o.Position.Y - dist*0.7, o.Position.Z + dist*0.45}
				}
			}
		}
		state.CameraRevision++
		return map[string]any{
			"camera": state.Camera.ToJSON(state.CameraRevision), "camera_revision": state.CameraRevision,
			"interrupted": false, "back_poses": len(state.CameraBack),
		}, nil, true, nil

	case "camera_back":
		if len(state.CameraBack) > 0 {
			state.Camera = state.CameraBack[len(state.CameraBack)-1]
			state.CameraBack = state.CameraBack[:len(state.CameraBack)-1]
			state.CameraRevision++
		}
		return map[string]any{
			"camera": state.Camera.ToJSON(state.CameraRevision), "camera_revision": state.CameraRevision,
			"interrupted": false, "back_poses": len(state.CameraBack),
		}, nil, true, nil

	case "screen_grid":
		cols := max(min(parseIntArg(fields, 0, 4), 64), 2)
		rows := max(min(parseIntArg(fields, 1, 4), 48), 2)
		fwd, right, up := state.Camera.Basis()
		camPos := math3d.Vec3FromArray(state.Camera.Position)
		vw, vh := max(state.Camera.Viewport[0], 1), max(state.Camera.Viewport[1], 1)
		aspect := float64(vw) / float64(vh)
		tanHalf := math.Tan(state.Camera.Fov * 0.5 * math.Pi / 180.0)
		samples := make([]map[string]any, 0, cols*rows)
		for r := 0; r < rows; r++ {
			for c := 0; c < cols; c++ {
				u := (float64(c) + 0.5) / float64(cols)
				v := (float64(r) + 0.5) / float64(rows)
				px, py := u*float64(vw), v*float64(vh)
				ndcX, ndcY := u*2-1, 1-v*2
				dir := fwd.Add(right.Scale(ndcX * tanHalf * aspect)).Add(up.Scale(ndcY * tanHalf)).Normalize()
				end := camPos.Add(dir.Scale(600.0))
				bestT := 600.0
				var sample map[string]any

				if state.Game != nil {
					if wh, ok := state.Game.RaycastWorldFiltered(camPos, end, state.Document.Removals, nil); ok {
						bestT = wh.Hit.T
						sample = map[string]any{
							"hit": true, "pixel": [2]float64{px, py}, "distance": wh.Hit.T,
							"point": wh.Hit.Point.Array(), "normal": wh.Hit.Normal.Array(),
							"source": "world", "model_id": wh.ModelID, "model_name": wh.ModelName, "world_index": wh.WorldIndex,
						}
					}
				}
				for i := range state.Document.Objects {
					o := &state.Document.Objects[i]
					basis := math3d.RotationDegreesToBasis(o.Rotation)
					lo := basis.WorldToLocal(camPos.Sub(o.Position))
					ld := basis.WorldToLocal(dir)
					var (
						hit gta.RayHit
						ok  bool
					)
					if state.Game != nil {
						if col, has := state.Game.GetCollision(o.ModelID); has {
							hit, ok = col.RaycastLocal(lo, ld, bestT)
						}
					}
					if !ok {
						hit, ok = gta.RayAABB(lo, ld, math3d.Vec3{X: -0.5, Y: -0.5, Z: -0.5}, math3d.Vec3{X: 0.5, Y: 0.5, Z: 0.5}, bestT)
					}
					if ok && hit.T < bestT {
						bestT = hit.T
						sample = map[string]any{
							"hit": true, "pixel": [2]float64{px, py}, "distance": hit.T,
							"point": camPos.Add(dir.Scale(hit.T)).Array(), "normal": basis.LocalToWorld(hit.Normal).Normalize().Array(),
							"source": "object", "instance_id": o.ID, "model_id": o.ModelID, "kind": o.Kind,
						}
					}
				}
				if sample == nil {
					sample = map[string]any{"hit": false, "pixel": [2]float64{px, py}}
				}
				samples = append(samples, sample)
			}
		}
		return map[string]any{"samples": samples}, nil, false, nil

	case "place":
		if err := requireSession(state.Document, agent); err != nil {
			return nil, nil, false, err
		}
		mid := resolveModelField(fieldAt(fields, 0), state.Game, 19353)
		x, y, z := parseF64Arg(fields, 1, 0), parseF64Arg(fields, 2, 0), parseF64Arg(fields, 3, 10)
		heading := parseF64Arg(fields, 4, 0)
		if parseBoolFlag(fieldAt(fields, 5)) && state.Game != nil {
			if sz, ok := mapcheck.SnapZForElement(scene.KindObject, mid, x, y, z, mapcheck.ScopeAny, state.Document.Objects, state.Document.Removals, state.Game); ok {
				z = sz
			}
		}
		obj := state.Document.AddObject(mid, math3d.Vec3{X: x, Y: y, Z: z}, math3d.RotationDegrees{Z: heading})
		state.BumpScene()
		return map[string]any{"instance_id": obj.ID, "model_id": obj.ModelID, "z": obj.Position.Z, "created_count": 1}, nil, true, nil

	case "place_element":
		if err := requireSession(state.Document, agent); err != nil {
			return nil, nil, false, err
		}
		kind, ok := scene.ParseElementKind(fieldAt(fields, 0))
		if !ok {
			kind = scene.KindObject
		}
		mid := resolveModelField(fieldAt(fields, 1), state.Game, defaultModelForKind(kind))
		x, y, z := parseF64Arg(fields, 2, 0), parseF64Arg(fields, 3, 0), parseF64Arg(fields, 4, 10)
		heading := parseF64Arg(fields, 5, 0)
		kv := parseKV(fields[min(7, len(fields)):])
		if parseBoolFlag(fieldAt(fields, 6)) && state.Game != nil {
			if sz, ok := mapcheck.SnapZForElement(kind, mid, x, y, z, mapcheck.ScopeAny, state.Document.Objects, state.Document.Removals, state.Game); ok {
				z = sz
			}
		}
		obj := state.Document.AddElement(kind, mid, math3d.Vec3{X: x, Y: y, Z: z}, math3d.RotationDegrees{Z: heading}, kv)
		state.BumpScene()
		return map[string]any{"instance_id": obj.ID, "created_count": 1, "object": instanceJSON(&obj, state.Game, false)}, nil, true, nil

	case "batch":
		if err := requireSession(state.Document, agent); err != nil {
			return nil, nil, false, err
		}
		placements := []map[string]any{}
		for _, line := range fields {
			cols := strings.Split(line, "\t")
			if len(cols) < 4 {
				continue
			}
			mid := resolveModelField(cols[0], state.Game, 19353)
			x, y, z := parseF64Arg(cols, 1, 0), parseF64Arg(cols, 2, 0), parseF64Arg(cols, 3, 10)
			h := parseF64Arg(cols, 4, 0)
			if parseBoolFlag(fieldAt(cols, 5)) && state.Game != nil {
				if sz, ok := mapcheck.SnapZForElement(scene.KindObject, mid, x, y, z, mapcheck.ScopeAny, state.Document.Objects, state.Document.Removals, state.Game); ok {
					z = sz
				}
			}
			obj := state.Document.AddObject(mid, math3d.Vec3{X: x, Y: y, Z: z}, math3d.RotationDegrees{Z: h})
			placements = append(placements, map[string]any{"instance_id": obj.ID, "model_id": obj.ModelID, "z": obj.Position.Z})
		}
		state.BumpScene()
		return map[string]any{"placements": placements}, nil, true, nil

	case "transform":
		if err := requireSession(state.Document, agent); err != nil {
			return nil, nil, false, err
		}
		id, err := parseU64Arg(fields, 0)
		if err != nil {
			return nil, nil, false, err
		}
		o, ok := state.Document.GetObject(id)
		if !ok {
			return nil, nil, false, scene.ErrObjectNotFound
		}
		pos, rot := o.Position, o.Rotation
		pos.X = parseF64Arg(fields, 1, pos.X)
		pos.Y = parseF64Arg(fields, 2, pos.Y)
		pos.Z = parseF64Arg(fields, 3, pos.Z)
		rot.Z = parseF64Arg(fields, 4, rot.Z)
		if parseBoolFlag(fieldAt(fields, 5)) && state.Game != nil {
			if sz, ok := mapcheck.SnapZForElement(o.Kind, o.ModelID, pos.X, pos.Y, pos.Z, mapcheck.ScopeAny, state.Document.Objects, state.Document.Removals, state.Game); ok {
				pos.Z = sz
			}
		}
		_ = state.Document.UpdateTransform(id, pos, rot)
		state.BumpScene()
		return map[string]any{"result": "transformed"}, nil, true, nil

	case "transform3d":
		if err := requireSession(state.Document, agent); err != nil {
			return nil, nil, false, err
		}
		if len(fields) < 7 {
			return nil, nil, false, errors.New("transform3d requires 7 arguments: id x y z rx ry rz")
		}
		id, err := parseU64Arg(fields, 0)
		if err != nil {
			return nil, nil, false, err
		}
		vals := make([]float64, 6)
		for i := 0; i < 6; i++ {
			v, e := strconv.ParseFloat(fields[i+1], 64)
			if e != nil || !isFinite(v) {
				return nil, nil, false, errors.New("transform3d requires finite numeric coordinates and rotations")
			}
			vals[i] = v
		}
		if err := state.Document.UpdateTransform(id, math3d.Vec3{X: vals[0], Y: vals[1], Z: vals[2]}, math3d.RotationDegrees{X: vals[3], Y: vals[4], Z: vals[5]}); err != nil {
			return nil, nil, false, err
		}
		state.BumpScene()
		return map[string]any{"result": "transformed3d"}, nil, true, nil

	case "properties":
		if err := requireSession(state.Document, agent); err != nil {
			return nil, nil, false, err
		}
		id, err := parseU64Arg(fields, 0)
		if err != nil {
			return nil, nil, false, err
		}
		if err := state.Document.UpdateProperties(id, parseKV(fields[1:])); err != nil {
			return nil, nil, false, err
		}
		o, _ := state.Document.GetObject(id)
		state.BumpScene()
		return map[string]any{"result": "applied", "object": instanceJSON(o, state.Game, false)}, nil, true, nil

	case "material":
		if err := requireSession(state.Document, agent); err != nil {
			return nil, nil, false, err
		}
		id, err := parseU64Arg(fields, 0)
		if err != nil {
			return nil, nil, false, err
		}
		slot := parseIntArg(fields, 1, 0)
		if slot < 0 || slot >= scene.MaxMaterialSlots {
			return nil, nil, false, scene.ErrInvalidMaterialSlot
		}
		mat := scene.MaterialOverride{
			Kind:        "texture",
			Slot:        uint8(slot),
			SourceModel: int32(parseIntArg(fields, 2, -1)),
			TxdName:     DecodeAgentText(fieldAt(fields, 3)),
			TextureName: DecodeAgentText(fieldAt(fields, 4)),
			ColorARGB:   parseU32Color(fieldAt(fields, 5), 0),
		}
		if err := state.Document.SetMaterial(id, mat); err != nil {
			return nil, nil, false, err
		}
		o, _ := state.Document.GetObject(id)
		state.BumpScene()
		return map[string]any{"result": "applied", "object": instanceJSON(o, state.Game, false)}, nil, true, nil

	case "material_text":
		if err := requireSession(state.Document, agent); err != nil {
			return nil, nil, false, err
		}
		id, err := parseU64Arg(fields, 0)
		if err != nil {
			return nil, nil, false, err
		}
		slot := parseIntArg(fields, 1, 0)
		if slot < 0 || slot >= scene.MaxMaterialSlots {
			return nil, nil, false, scene.ErrInvalidMaterialSlot
		}
		font := DecodeAgentText(fieldAt(fields, 3))
		if font == "" {
			font = "Arial"
		}
		mat := scene.MaterialOverride{
			Kind:          "text",
			Slot:          uint8(slot),
			MaterialSize:  uint8(parseIntArg(fields, 2, 90)),
			FontFace:      font,
			FontSize:      uint8(parseIntArg(fields, 4, 24)),
			Bold:          parseBoolFlag(fieldAt(fields, 5)),
			FontColorARGB: parseU32Color(fieldAt(fields, 6), 0xFFFFFFFF),
			BackColorARGB: parseU32Color(fieldAt(fields, 7), 0),
			Alignment:     uint8(parseIntArg(fields, 8, 0)),
			Text:          DecodeAgentText(fieldAt(fields, 9)),
		}
		if err := state.Document.SetMaterial(id, mat); err != nil {
			return nil, nil, false, err
		}
		o, _ := state.Document.GetObject(id)
		state.BumpScene()
		return map[string]any{"result": "applied", "object": instanceJSON(o, state.Game, false)}, nil, true, nil

	case "material_clear":
		if err := requireSession(state.Document, agent); err != nil {
			return nil, nil, false, err
		}
		id, err := parseU64Arg(fields, 0)
		if err != nil {
			return nil, nil, false, err
		}
		if err := state.Document.ClearMaterial(id, parseIntArg(fields, 1, -1)); err != nil {
			return nil, nil, false, err
		}
		state.BumpScene()
		return map[string]any{"result": "cleared"}, nil, true, nil

	case "delete":
		if err := requireSession(state.Document, agent); err != nil {
			return nil, nil, false, err
		}
		id, err := parseU64Arg(fields, 0)
		if err != nil {
			return nil, nil, false, err
		}
		if id >= WorldInstanceBaseID {
			wIdx := int(id - WorldInstanceBaseID)
			if state.Game == nil || wIdx >= len(state.Game.WorldInstances()) {
				return nil, nil, false, errors.New("world building not found")
			}
			wi := state.Game.WorldInstances()[wIdx]
			state.Document.AddRemoval(wi.ModelID, wi.Position, 0.25)
		} else if err := state.Document.DeleteObject(id); err != nil {
			return nil, nil, false, err
		}
		state.BumpScene()
		return map[string]any{"result": "deleted"}, nil, true, nil

	case "clear":
		if err := requireSession(state.Document, agent); err != nil {
			return nil, nil, false, err
		}
		n := state.Document.ClearAll()
		state.BumpScene()
		return map[string]any{"deleted_count": n}, nil, true, nil

	case "undo", "redo":
		if err := requireSession(state.Document, agent); err != nil {
			return nil, nil, false, err
		}
		steps := max(min(parseIntArg(fields, 0, 1), 100), 1)
		applied := 0
		for i := 0; i < steps; i++ {
			ok := false
			if cmd == "undo" {
				ok = state.Document.Undo()
			} else {
				ok = state.Document.Redo()
			}
			if !ok {
				break
			}
			applied++
		}
		state.BumpScene()
		return map[string]any{"result": cmd, "steps": applied, "live_instances": len(state.Document.Objects)}, nil, applied > 0, nil

	case "history":
		op := fieldAt(fields, 0)
		kv := parseKV(fields[min(1, len(fields)):])
		switch op {
		case "goto":
			if err := requireSession(state.Document, agent); err != nil {
				return nil, nil, false, err
			}
			target := max(parseIntArg([]string{kv["done"]}, 0, len(state.Document.HistorySummary())), 0)
			for len(state.Document.HistorySummary()) > target && state.Document.Undo() {
			}
			for len(state.Document.HistorySummary()) < target && state.Document.Redo() {
			}
			state.BumpScene()
			return map[string]any{"done": len(state.Document.HistorySummary())}, nil, true, nil
		case "changes":
			return map[string]any{"changed": []any{}, "total": 0, "unsaved_changes": state.Document.Dirty}, nil, false, nil
		default:
			sum := state.Document.HistorySummary()
			steps := make([]map[string]any, 0, len(sum))
			for i, kind := range sum {
				steps = append(steps, map[string]any{"step": i + 1, "type": kind, "objects": len(state.Document.Objects)})
			}
			return map[string]any{"steps": steps, "done": len(steps)}, nil, false, nil
		}

	case "select":
		state.SelectedIDs = nil
		for _, f := range fields {
			if id, err := strconv.ParseUint(strings.TrimSpace(f), 10, 64); err == nil {
				state.SelectedIDs = append(state.SelectedIDs, id)
			}
		}
		return map[string]any{"selected_count": len(state.SelectedIDs)}, nil, false, nil

	case "selection":
		if len(state.SelectedIDs) > 256 {
			return nil, nil, false, errors.New("selection exceeds 256 items")
		}
		items := []map[string]any{}
		for _, id := range state.SelectedIDs {
			if o, ok := state.Document.GetObject(id); ok {
				items = append(items, instanceJSON(o, state.Game, true))
			}
		}
		return map[string]any{"items": items}, nil, false, nil

	case "clipboard":
		op := fieldAt(fields, 0)
		kv := parseKV(fields[min(1, len(fields)):])
		ids := parseU64CSV(kv["ids"])
		if len(ids) == 0 {
			ids = state.SelectedIDs
		}
		switch op {
		case "copy":
			state.Clipboard = nil
			for _, id := range ids {
				if o, ok := state.Document.GetObject(id); ok {
					state.Clipboard = append(state.Clipboard, o.Clone())
				}
			}
			return map[string]any{"result": "copy", "count": len(state.Clipboard)}, nil, false, nil
		case "cut":
			if err := requireSession(state.Document, agent); err != nil {
				return nil, nil, false, err
			}
			state.Clipboard = nil
			for _, id := range ids {
				if o, ok := state.Document.GetObject(id); ok {
					state.Clipboard = append(state.Clipboard, o.Clone())
					_ = state.Document.DeleteObject(id)
				}
			}
			state.BumpScene()
			return map[string]any{"result": "cut", "count": len(state.Clipboard)}, nil, true, nil
		default:
			if err := requireSession(state.Document, agent); err != nil {
				return nil, nil, false, err
			}
			off := math3d.Vec3{X: 2.0}
			if op == "paste_in_place" {
				off = math3d.Vec3{}
			}
			newIDs := []uint64{}
			for _, tmpl := range state.Clipboard {
				placed := state.Document.AddClonedObject(tmpl, off)
				newIDs = append(newIDs, placed.ID)
			}
			state.BumpScene()
			return map[string]any{"result": op, "ids": newIDs}, nil, true, nil
		}

	case "selection_sets":
		op := fieldAt(fields, 0)
		kv := parseKV(fields[min(1, len(fields)):])
		name := kv["name"]
		switch op {
		case "save":
			ids := parseU64CSV(kv["ids"])
			if len(ids) == 0 {
				ids = slices.Clone(state.SelectedIDs)
			}
			state.SelectionSets[name] = ids
			return map[string]any{"saved": name, "count": len(ids)}, nil, false, nil
		case "apply":
			ids := state.SelectionSets[name]
			if parseBoolFlag(kv["add"]) {
				state.SelectedIDs = append(state.SelectedIDs, ids...)
			} else {
				state.SelectedIDs = slices.Clone(ids)
			}
			return map[string]any{"selected_count": len(state.SelectedIDs)}, nil, false, nil
		case "delete":
			delete(state.SelectionSets, name)
			return map[string]any{"deleted": true}, nil, false, nil
		default:
			sets := []map[string]any{}
			for k, v := range state.SelectionSets {
				sets = append(sets, map[string]any{"name": k, "ids": v})
			}
			return map[string]any{"sets": sets}, nil, false, nil
		}

	case "maptool":
		op := fieldAt(fields, 0)
		kv := parseKV(fields[min(1, len(fields)):])
		if op == "duplicates" {
			return map[string]any{"result": "duplicates", "copies": 0, "sets": 0, "protected": 0, "removed": false, "ids": []uint64{}}, nil, false, nil
		}
		if err := requireSession(state.Document, agent); err != nil {
			return nil, nil, false, err
		}
		ids := parseU64CSV(kv["ids"])
		if op == "duplicate" {
			off, ok := parseVec3CSV(kv["offset"])
			if !ok {
				off = math3d.Vec3{X: 2.0}
			}
			created := []uint64{}
			for _, id := range ids {
				if dup, err := state.Document.DuplicateObject(id, off); err == nil {
					created = append(created, dup.ID)
				}
			}
			state.BumpScene()
			return map[string]any{"result": "duplicate", "changed": len(created), "ids": created}, nil, true, nil
		}
		return map[string]any{"result": op, "changed": len(ids), "ids": ids}, nil, false, nil

	case "suppress_world_models":
		if err := requireSession(state.Document, agent); err != nil {
			return nil, nil, false, err
		}
		cx, cy := parseF64Arg(fields, 0, 0), parseF64Arg(fields, 1, 0)
		rad := math3d.Clamp(parseF64Arg(fields, 2, 50), 0, 500)
		filterModels := map[int32]bool{}
		for _, f := range fields[min(3, len(fields)):] {
			if m, err := strconv.ParseInt(strings.TrimSpace(f), 10, 32); err == nil {
				filterModels[int32(m)] = true
			}
		}
		suppressed := []map[string]any{}
		if state.Game != nil {
			worldInsts := state.Game.WorldInstances()
			for _, idx := range state.Game.WorldInstancesInRadius(cx, cy, rad) {
				wi := worldInsts[idx]
				if len(filterModels) > 0 && !filterModels[wi.ModelID] {
					continue
				}
				state.Document.AddRemoval(wi.ModelID, wi.Position, 0.25)
				suppressed = append(suppressed, map[string]any{
					"instance_id": WorldInstanceBaseID + uint64(idx),
					"model_id":    wi.ModelID,
					"position":    wi.Position.Array(),
				})
			}
		}
		state.BumpScene()
		return map[string]any{"suppressed": suppressed, "suppressed_count": len(suppressed)}, nil, true, nil

	case "map_check":
		rep := mapcheck.RunMapCheck(state.Document, state.Game)
		return map[string]any{"format": rep.Format, "errors": rep.Errors, "warnings": rep.Warnings, "items": rep.Items}, nil, false, nil

	case "validate":
		issues := []map[string]any{}
		dups := []map[string]any{}
		for i := range state.Document.Objects {
			o := &state.Document.Objects[i]
			ev := mapcheck.EvaluateGroundSupport(o, state.Document.Objects, state.Document.Removals, state.Game)
			if ev.Status == mapcheck.GroundFloating || ev.Status == mapcheck.GroundBuried || ev.Status == mapcheck.GroundNoGroundBelow {
				issue := string(ev.Status)
				if ev.Status == mapcheck.GroundBuried {
					issue = "embedded"
				}
				issues = append(issues, map[string]any{
					"instance_id": o.ID, "model_id": o.ModelID, "kind": o.Kind, "issue": issue,
					"clearance": ev.Clearance, "support_z": ev.SupportZ, "suggested_z": ev.SuggestedZ,
					"allow_floating": false, "hint": "snap or fit_terrain",
				})
			}
			for j := i + 1; j < len(state.Document.Objects); j++ {
				b := &state.Document.Objects[j]
				if o.ModelID == b.ModelID && o.Position.Sub(b.Position).Len() < 0.01 {
					dups = append(dups, map[string]any{"a": o.ID, "b": b.ID, "model_id": o.ModelID})
				}
			}
		}
		return map[string]any{
			"valid": len(issues) == 0 && len(dups) == 0, "instance_count": len(state.Document.Objects),
			"support_issues": issues, "building_overlaps": []any{}, "exact_duplicates": dups, "prop_overlaps": []any{},
		}, nil, false, nil

	case "validate_zone":
		cx, cy := parseF64Arg(fields, 0, 0), parseF64Arg(fields, 1, 0)
		rad := max(parseF64Arg(fields, 2, 100), 1.0)
		off := max(parseIntArg(fields, 3, 0), 0)
		lim := max(min(parseIntArg(fields, 4, 64), 256), 1)
		var zoneObjs []*scene.PlacedObject
		for i := range state.Document.Objects {
			o := &state.Document.Objects[i]
			if o.Position.Dist2D(math3d.Vec3{X: cx, Y: cy}) <= rad {
				zoneObjs = append(zoneObjs, o)
			}
		}
		items := []map[string]any{}
		issueCnt := 0
		for i := off; i < min(off+lim, len(zoneObjs)); i++ {
			o := zoneObjs[i]
			ev := mapcheck.EvaluateGroundSupport(o, state.Document.Objects, state.Document.Removals, state.Game)
			valid := ev.Status == mapcheck.GroundGrounded || ev.Status == mapcheck.GroundExempt
			if !valid {
				issueCnt++
			}
			item := map[string]any{
				"instance_id": o.ID, "valid": valid,
				"floating": ev.Status == mapcheck.GroundFloating, "embedded": ev.Status == mapcheck.GroundBuried,
				"allow_floating": ev.ExplicitlyFloating, "unsupported_slope": false,
				"min_clearance": ev.Clearance, "max_clearance": ev.Clearance, "support_relief": 0.0,
			}
			if ev.SuggestedZ != nil {
				item["suggested_z"] = *ev.SuggestedZ
			}
			items = append(items, item)
		}
		return map[string]any{"items": items, "issue_count_in_page": issueCnt, "page": pageMeta(off, lim, len(items), len(zoneObjs))}, nil, false, nil

	case "catalog":
		q := fieldAt(fields, 0)
		lim := max(min(parseIntArg(fields, 1, 50), 500), 1)
		cat := fieldAt(fields, 2)
		objs := []map[string]any{}
		if state.Game != nil {
			for _, m := range state.Game.SearchModelsFiltered(q, cat, lim) {
				objs = append(objs, map[string]any{"id": m.ID, "name": m.ModelName, "draw_distance": m.DrawDistance})
			}
		}
		return map[string]any{"objects": objs}, nil, false, nil

	case "asset_detail", "asset_probe":
		q := fieldAt(fields, 0)
		if state.Game == nil {
			if cmd == "asset_probe" {
				return map[string]any{"asset": map[string]any{"query": q, "defined": false, "loaded_now": false, "renderable": false, "availability": "catalog_only"}}, nil, false, nil
			}
			return nil, nil, false, errors.New("no GTA game mounted")
		}
		def, ok := state.Game.ResolveModelQuery(q)
		if !ok {
			if cmd == "asset_probe" {
				return map[string]any{"asset": map[string]any{"query": q, "defined": false, "loaded_now": false, "renderable": false, "availability": "catalog_only"}}, nil, false, nil
			}
			return nil, nil, false, fmt.Errorf("asset not found: %s", q)
		}
		col, hasCol := state.Game.GetCollision(def.ID)
		gOff := 0.0
		if hasCol {
			gOff = col.GroundOffset()
		}
		asset := map[string]any{
			"id": def.ID, "name": def.ModelName, "draw_distance": def.DrawDistance, "has_collision": hasCol,
			"bounds_space":  "model_local_relative_to_origin",
			"identity_axes": map[string]any{"right": [3]float64{1, 0, 0}, "forward": [3]float64{0, 1, 0}, "up": [3]float64{0, 0, 1}},
			"ground_offset": gOff, "lod_id": -1,
		}
		if hasCol {
			asset["collision_bounds"] = [2][3]float64{col.BoundsMin.Array(), col.BoundsMax.Array()}
		}
		if cmd == "asset_probe" {
			_, err := state.Game.LoadModelMesh(def.ID)
			renderable := err == nil
			avail := "defined_unloaded"
			if renderable {
				avail = "renderable"
			}
			asset["defined"] = true
			asset["loaded_before"] = false
			asset["loaded_now"] = renderable
			asset["renderable"] = renderable
			asset["availability"] = avail
		}
		return map[string]any{"asset": asset}, nil, false, nil

	case "model_filter", "model_meta":
		var defs []gta.ModelDef
		if state.Game != nil {
			if cmd == "model_filter" {
				lim := max(min(parseIntArg(fields, 1, 200), 500), 1)
				defs = state.Game.SearchModels(fieldAt(fields, 2), lim)
			} else {
				for _, id := range parseI32CSV(fieldAt(fields, 0)) {
					if d, ok := state.Game.GetModel(id); ok {
						defs = append(defs, d)
					}
				}
			}
		}
		models := make([]map[string]any, 0, len(defs))
		for _, d := range defs {
			src := "gta"
			if d.ID < 0 {
				src = "custom"
			} else if d.ID >= 18631 {
				src = "samp"
			}
			col, hasCol := state.Game.GetCollision(d.ID)
			sz := [3]float64{1, 1, 1}
			if hasCol {
				sz = col.BoundsMax.Sub(col.BoundsMin).Array()
			}
			models = append(models, map[string]any{
				"model": d.ID, "name": d.ModelName, "category": "object", "source": src,
				"ide": "", "txd": d.TxdName, "size": sz, "collision": hasCol, "draw_distance": d.DrawDistance,
				"flags": []string{}, "placements": 0, "cities": []string{}, "zones": []string{}, "polygons": 12, "materials": 1,
			})
		}
		return map[string]any{"result": "models", "total": len(models), "models": models}, nil, false, nil

	case "texture_search":
		q := fieldAt(fields, 0)
		lim := max(min(parseIntArg(fields, 1, 50), 256), 1)
		texs := []gta.TextureCatalogEntry{}
		if state.Game != nil {
			texs = state.Game.SearchTextures(q, lim)
		}
		return map[string]any{"result": "textures", "textures": texs}, nil, false, nil

	case "favourites":
		op := fieldAt(fields, 0)
		kv := parseKV(fields[min(1, len(fields)):])
		if op == "set" {
			on := parseBoolFlag(kv["on"])
			for _, id := range parseI32CSV(kv["models"]) {
				if on {
					state.Favourites[id] = true
				} else {
					delete(state.Favourites, id)
				}
			}
		}
		favs := []map[string]any{}
		for id := range state.Favourites {
			favs = append(favs, map[string]any{"model": id, "favourite": true})
		}
		return map[string]any{"favourites": favs}, nil, false, nil

	case "raycast_segment":
		start := math3d.Vec3{X: parseF64Arg(fields, 0, 0), Y: parseF64Arg(fields, 1, 0), Z: parseF64Arg(fields, 2, 10)}
		end := math3d.Vec3{X: parseF64Arg(fields, 3, 0), Y: parseF64Arg(fields, 4, 0), Z: parseF64Arg(fields, 5, 0)}
		tol := parseF64Arg(fields, 6, 1.0)
		dist := end.Sub(start).Len()
		var hitObj any
		visible := true
		if state.Game != nil {
			if wh, ok := state.Game.RaycastWorldFiltered(start, end, state.Document.Removals, nil); ok && dist-wh.Hit.T > tol {
				visible = false
				hitObj = map[string]any{
					"point": wh.Hit.Point.Array(), "distance": wh.Hit.T, "fraction": wh.Hit.T / max(dist, 1e-6),
					"instance_id": WorldInstanceBaseID + uint64(wh.WorldIndex), "model_id": wh.ModelID,
					"name": wh.ModelName, "agent_scene": false,
				}
			}
		}
		return map[string]any{"ray": map[string]any{"visible": visible, "distance": dist, "target_tolerance": tol, "hit": hitObj}}, nil, false, nil

	case "screen_to_world":
		return map[string]any{
			"hit": true, "source": "ground_fallback", "point": state.Camera.Target,
			"normal": [3]float64{0, 0, 1}, "depth": 10.0, "camera_revision": state.CameraRevision,
		}, nil, false, nil

	case "surface_grid":
		cx, cy, cz := parseF64Arg(fields, 0, 0), parseF64Arg(fields, 1, 0), parseF64Arg(fields, 2, 10)
		rad := math3d.Clamp(parseF64Arg(fields, 3, 20), 1, 250)
		grid := max(min(parseIntArg(fields, 4, 5), 25), 2)
		samples := make([]map[string]any, 0, grid*grid)
		for gy := 0; gy < grid; gy++ {
			for gx := 0; gx < grid; gx++ {
				px := cx - rad + 2*rad*float64(gx)/float64(grid-1)
				py := cy - rad + 2*rad*float64(gy)/float64(grid-1)
				if state.Game != nil {
					if gz, norm, ok := state.Game.GroundZAtFiltered(px, py, cz, state.Document.Removals); ok {
						samples = append(samples, map[string]any{"hit": true, "point": [3]float64{px, py, gz}, "normal": norm.Array()})
						continue
					}
				}
				samples = append(samples, map[string]any{"hit": false, "probe": [3]float64{px, py, cz}})
			}
		}
		return map[string]any{"samples": samples, "grid": grid}, nil, false, nil

	case "analyze_placement":
		id, err := parseU64Arg(fields, 0)
		if err != nil {
			return nil, nil, false, err
		}
		o, ok := state.Document.GetObject(id)
		if !ok {
			return nil, nil, false, scene.ErrObjectNotFound
		}
		grid := max(min(parseIntArg(fields, 1, 3), 9), 1)
		ev := mapcheck.EvaluateGroundSupport(o, state.Document.Objects, state.Document.Removals, state.Game)
		recZ := o.Position.Z
		if ev.SuggestedZ != nil {
			recZ = *ev.SuggestedZ
		}
		missing := 0
		if ev.SupportZ == nil {
			missing = 1
		}
		return map[string]any{
			"instance_id": o.ID,
			"analysis": map[string]any{
				"sample_count": 1, "missing_samples": missing, "min_clearance": ev.Clearance, "max_clearance": ev.Clearance,
				"support_relief": 0.0, "recommended_no_float_z": recZ, "max_slope_degrees": 0.0,
				"average_normal": [3]float64{0, 0, 1},
				"samples": []map[string]any{{
					"xy": [2]float64{o.Position.X, o.Position.Y}, "support_z": ev.SupportZ,
					"ground_z": ev.SupportZ, "clearance": ev.Clearance, "normal": [3]float64{0, 0, 1},
				}},
			},
			"support_evaluation": supportEvalJSON("prop", grid, ev),
		}, nil, false, nil

	case "resolve_placement":
		mid := resolveModelField(fieldAt(fields, 0), state.Game, 19353)
		x, y, z := parseF64Arg(fields, 1, 0), parseF64Arg(fields, 2, 0), parseF64Arg(fields, 3, 10)
		heading := parseF64Arg(fields, 4, 0)
		snapResolved := false
		if parseBoolFlag(fieldAt(fields, 5)) && state.Game != nil {
			if sz, ok := mapcheck.SnapZForElement(scene.KindObject, mid, x, y, z, mapcheck.ScopeAny, state.Document.Objects, state.Document.Removals, state.Game); ok {
				z, snapResolved = sz, true
			}
		}
		probe := scene.PlacedObject{Kind: scene.KindObject, ModelID: mid, Position: math3d.Vec3{X: x, Y: y, Z: z}, Rotation: math3d.RotationDegrees{Z: heading}, WorldID: -1, InteriorID: -1}
		ev := mapcheck.EvaluateGroundSupport(&probe, state.Document.Objects, state.Document.Removals, state.Game)
		return map[string]any{
			"placement":          map[string]any{"model_id": mid, "position": [3]float64{x, y, z}, "heading": heading, "snap_resolved": snapResolved},
			"support_evaluation": supportEvalJSON("prop", 3, ev),
		}, nil, false, nil

	case "fit_terrain":
		if err := requireSession(state.Document, agent); err != nil {
			return nil, nil, false, err
		}
		id, err := parseU64Arg(fields, 0)
		if err != nil {
			return nil, nil, false, err
		}
		o, ok := state.Document.GetObject(id)
		if !ok {
			return nil, nil, false, scene.ErrObjectNotFound
		}
		profile := fieldAt(fields, 1)
		if profile == "" {
			profile = "prop"
		}
		oldPos := o.Position
		newPos := oldPos
		if state.Game != nil {
			if sz, ok := mapcheck.SnapZForElement(o.Kind, o.ModelID, oldPos.X, oldPos.Y, oldPos.Z, mapcheck.ScopeAny, state.Document.Objects, state.Document.Removals, state.Game); ok {
				newPos.Z = sz
			}
		}
		_ = state.Document.UpdateTransform(id, newPos, o.Rotation)
		oAfter, _ := state.Document.GetObject(id)
		ev := mapcheck.EvaluateGroundSupport(oAfter, state.Document.Objects, state.Document.Removals, state.Game)
		state.BumpScene()
		return map[string]any{
			"applied": true, "profile": profile, "position": oAfter.Position.Array(), "rotation": oAfter.Rotation.Array(),
			"relocation_distance": oAfter.Position.Sub(oldPos).Len(), "rotation_delta_degrees": 0.0,
			"analysis":           map[string]any{"min_clearance": ev.Clearance, "max_clearance": ev.Clearance},
			"support_evaluation": supportEvalJSON(profile, 3, ev),
		}, nil, true, nil

	case "environment":
		changed := false
		if len(fields) >= 1 && fields[0] != "" {
			state.Environment.Hour = uint8(parseIntArg(fields, 0, int(state.Environment.Hour)) % 24)
			changed = true
		}
		if len(fields) >= 2 && fields[1] != "" {
			state.Environment.Minute = uint8(parseIntArg(fields, 1, int(state.Environment.Minute)) % 60)
			changed = true
		}
		if len(fields) >= 3 && fields[2] != "" {
			state.Environment.WeatherA = uint8(parseIntArg(fields, 2, int(state.Environment.WeatherA)))
			changed = true
		}
		if len(fields) >= 4 && fields[3] != "" {
			state.Environment.WeatherB = uint8(parseIntArg(fields, 3, int(state.Environment.WeatherB)))
			changed = true
		}
		if len(fields) >= 5 && fields[4] != "" {
			state.Environment.Blend = math3d.Clamp(parseF64Arg(fields, 4, state.Environment.Blend), 0, 1)
			changed = true
		}
		return map[string]any{
			"hour": state.Environment.Hour, "minute": state.Environment.Minute,
			"weather_a": state.Environment.WeatherA, "weather_b": state.Environment.WeatherB, "blend": state.Environment.Blend,
			"weathers": []map[string]any{
				{"id": 0, "name": "Extra Sunny LS"}, {"id": 1, "name": "Sunny LS"},
				{"id": 8, "name": "Stormy"}, {"id": 10, "name": "Sunny SF"},
			},
		}, nil, changed, nil

	case "world":
		op := fieldAt(fields, 0)
		kv := parseKV(fields[min(1, len(fields)):])
		switch op {
		case "removed":
			rem := make([]map[string]any, 0, len(state.Document.Removals))
			for _, r := range state.Document.Removals {
				rem = append(rem, map[string]any{
					"instance_id": r.ID, "model_id": r.ModelID, "position": r.Position.Array(),
					"interior": 0, "world_building": true, "name": fmt.Sprintf("model_%d", r.ModelID),
				})
			}
			return map[string]any{"removed": rem, "total": len(rem)}, nil, false, nil
		case "restore":
			if err := requireSession(state.Document, agent); err != nil {
				return nil, nil, false, err
			}
			restored := 0
			for _, id := range parseU64CSV(kv["ids"]) {
				if state.Document.RemoveRemoval(id) == nil {
					restored++
				}
			}
			state.BumpScene()
			return map[string]any{"restored": restored}, nil, restored > 0, nil
		case "model_instances":
			mid := int32(parseIntArg([]string{kv["model"]}, 0, 0))
			lim := max(min(parseIntArg([]string{kv["limit"]}, 0, 100), 1000), 1)
			insts := []map[string]any{}
			if state.Game != nil {
				for idx, wi := range state.Game.WorldInstances() {
					if wi.ModelID == mid {
						insts = append(insts, worldInstanceJSON(idx, wi, state.Game))
						if len(insts) >= lim {
							break
						}
					}
				}
			}
			return map[string]any{"instances": insts, "total": len(insts)}, nil, false, nil
		default:
			return map[string]any{"converted": 0}, nil, false, nil
		}

	case "interiors":
		op := fieldAt(fields, 0)
		kv := parseKV(fields[min(1, len(fields)):])
		var ints []gta.InteriorEntry
		if state.Game != nil {
			ints = state.Game.Interiors()
		}
		switch op {
		case "goto":
			idx := parseIntArg([]string{kv["index"]}, 0, 0)
			if idx < 0 || idx >= len(ints) {
				return nil, nil, false, errors.New("interior index out of range")
			}
			in := ints[idx]
			state.PushCameraBack()
			state.Camera.Target = in.Position.Array()
			state.Camera.Position = [3]float64{in.Position.X - 6, in.Position.Y - 6, in.Position.Z + 3}
			state.View.Interior = in.Interior
			state.CameraRevision++
			return map[string]any{"camera": state.Camera.ToJSON(state.CameraRevision), "interior": in.Interior}, nil, true, nil
		case "pawn":
			idx := parseIntArg([]string{kv["index"]}, 0, 0)
			if idx < 0 || idx >= len(ints) {
				return nil, nil, false, errors.New("interior index out of range")
			}
			in := ints[idx]
			snippet := fmt.Sprintf("SetPlayerInterior(playerid, %d);\nSetPlayerPos(playerid, %.4f, %.4f, %.4f);\nSetPlayerFacingAngle(playerid, %.2f);",
				in.Interior, in.Position.X, in.Position.Y, in.Position.Z, in.Angle)
			return map[string]any{"pawn": snippet}, nil, false, nil
		default:
			filter := strings.ToLower(strings.TrimSpace(kv["filter"]))
			lim := max(min(parseIntArg([]string{kv["limit"]}, 0, 50), 500), 1)
			out := []map[string]any{}
			for _, in := range ints {
				if filter != "" && !strings.Contains(strings.ToLower(in.Name), filter) && !strings.Contains(strings.ToLower(in.Key), filter) {
					continue
				}
				out = append(out, map[string]any{
					"index": in.Index, "interior": in.Interior, "name": in.Name,
					"key": in.Key, "position": in.Position.Array(), "angle": in.Angle,
				})
				if len(out) >= lim {
					break
				}
			}
			return map[string]any{"interiors": out, "total": len(out)}, nil, false, nil
		}

	case "coordinate_pin":
		op := fieldAt(fields, 0)
		kv := parseKV(fields[min(1, len(fields)):])
		if op == "set" {
			if v, ok := parseVec3CSV(kv["position"]); ok {
				a := v.Array()
				state.Pin = &a
			}
			if v, ok := parseVec3CSV(kv["end"]); ok {
				a := v.Array()
				state.RulerEnd = &a
			}
		} else if op == "clear" {
			state.Pin = nil
			state.RulerEnd = nil
		}
		cnt := 0
		if state.Pin != nil {
			cnt = 1
		}
		return map[string]any{"pin": state.Pin, "ruler_end": state.RulerEnd, "pins": cnt}, nil, false, nil

	case "workspace":
		op := fieldAt(fields, 0)
		kv := parseKV(fields[min(1, len(fields)):])
		switch op {
		case "set_game":
			gm, err := gta.OpenGameMount(kv["directory"])
			if err != nil {
				return nil, nil, false, err
			}
			if state.WorkspaceDir != "" {
				gm.MountWorkspaceModels(state.WorkspaceDir)
			}
			state.Game = gm
		case "set_workspace":
			state.WorkspaceDir = kv["directory"]
			if state.Game != nil && state.WorkspaceDir != "" {
				state.Game.MountWorkspaceModels(state.WorkspaceDir)
			}
		}
		gDir := ""
		if state.Game != nil {
			gDir = state.Game.GameDir()
		}
		return map[string]any{
			"workspace": state.WorkspaceDir, "game": gDir,
			"recent_workspaces": []string{}, "recent_maps": []string{}, "autosaves": []string{},
		}, nil, op != "" && op != "get", nil

	case "view":
		op := fieldAt(fields, 0)
		kv := parseKV(fields[min(1, len(fields)):])
		if op == "set" {
			if v, ok := kv["all_hours"]; ok {
				state.View.AllHours = parseBoolFlag(v)
			}
			if v, ok := kv["all_interiors"]; ok {
				state.View.AllInteriors = parseBoolFlag(v)
			}
			if v, ok := kv["interior"]; ok {
				state.View.Interior = int32(parseIntArg([]string{v}, 0, int(state.View.Interior)))
			}
			if v, ok := kv["collision"]; ok {
				state.View.Collision = parseBoolFlag(v)
			}
			if v, ok := kv["radar_art_3d"]; ok {
				state.View.RadarArt3D = parseBoolFlag(v)
			}
		}
		return map[string]any{
			"all_hours": state.View.AllHours, "all_interiors": state.View.AllInteriors,
			"interior": state.View.Interior, "collision": state.View.Collision, "radar_art_3d": state.View.RadarArt3D,
		}, nil, op == "set", nil

	case "textdraws":
		return map[string]any{
			"result": "textdraws",
			"file": map[string]any{
				"path": "", "untitled": true, "unsaved_changes": false,
				"textdraws": len(state.Document.TextDraws), "prefix": state.Document.MapName, "read_only_in_map": 0,
			},
			"canvas": [2]int{640, 448}, "textdraws": state.Document.TextDraws,
		}, nil, false, nil

	case "textdraw_add":
		if err := requireSession(state.Document, agent); err != nil {
			return nil, nil, false, err
		}
		kv := parseKV(fields)
		td := scene.TextDrawItem{
			Name:      kv["name"],
			Text:      kv["text"],
			X:         float32(parseF64Arg([]string{kv["x"]}, 0, 320)),
			Y:         float32(parseF64Arg([]string{kv["y"]}, 0, 224)),
			Player:    parseBoolFlag(kv["player"]),
			Alignment: uint8(parseIntArg([]string{kv["alignment"]}, 0, 1)),
			Color:     parseU32Color(kv["color"], 0xFFFFFFFF),
		}
		state.Document.TextDraws = append(state.Document.TextDraws, td)
		return map[string]any{"result": "applied", "textdraw": td}, nil, true, nil

	case "textdraw_delete":
		if err := requireSession(state.Document, agent); err != nil {
			return nil, nil, false, err
		}
		idx := parseIntArg(fields, 0, -1)
		if idx < 0 || idx >= len(state.Document.TextDraws) {
			return nil, nil, false, errors.New("textdraw index out of range")
		}
		state.Document.TextDraws = slices.Delete(state.Document.TextDraws, idx, idx+1)
		return map[string]any{"result": "deleted"}, nil, true, nil

	case "textdraw_set", "textdraw_new", "textdraw_open", "textdraw_save":
		return map[string]any{"result": cmd, "file": map[string]any{"path": "", "untitled": true, "textdraws": len(state.Document.TextDraws)}}, nil, false, nil

	case "prefab_list":
		return map[string]any{"result": "prefabs", "prefabs": []any{}}, nil, false, nil
	case "prefab_place":
		return map[string]any{"created_count": 0, "instance_ids": []uint64{}, "path": ""}, nil, false, nil
	case "prefab_save":
		return map[string]any{"saved_count": 0, "path": ""}, nil, false, nil
	case "nodes_status":
		return map[string]any{"loaded": false, "fingerprint": "0000000000000000", "edited_areas": 0}, nil, false, nil
	case "nodes":
		return map[string]any{"nodes": []any{}, "total": 0, "edited_areas": 0}, nil, false, nil
	case "nodes_add":
		return map[string]any{"area": 0, "point": 0, "vehicle": true}, nil, false, nil
	case "radar_layers":
		return map[string]any{"layers": []any{}, "shown_in_3d": state.View.RadarArt3D}, nil, false, nil
	}

	return nil, nil, false, fmt.Errorf("unknown command: %s", cmd)
}

func handleCaptureCommand(state *EngineState, cmd string, fields []string) (map[string]any, map[string]any, bool, error) {
	pngPath := fieldAt(fields, 0)
	if pngPath == "" {
		return nil, nil, false, errors.New("png output path required")
	}
	label := fieldAt(fields, 1)
	if label == "" {
		label = "current"
	}
	kv := parseKV(fields)
	showCol := parseBoolFlag(kv["collision"]) || parseBoolFlag(kv["show_collision"])

	state.Mu.Lock()
	cam := state.Camera
	camRev := state.CameraRevision
	restored := false
	if cmd == "capture_pose" {
		if len(fields) >= 13 && fields[12] != "" && !strings.Contains(fields[12], "=") {
			if expRev, err := strconv.ParseUint(fields[12], 10, 32); err == nil && uint32(expRev) != camRev {
				state.Mu.Unlock()
				return nil, map[string]any{"camera_revision": camRev}, false, errors.New("camera revision changed")
			}
		}
		cam.Position = [3]float64{parseF64Arg(fields, 2, cam.Position[0]), parseF64Arg(fields, 3, cam.Position[1]), parseF64Arg(fields, 4, cam.Position[2])}
		cam.Target = [3]float64{parseF64Arg(fields, 5, cam.Target[0]), parseF64Arg(fields, 6, cam.Target[1]), parseF64Arg(fields, 7, cam.Target[2])}
		cam.Up = [3]float64{parseF64Arg(fields, 8, 0), parseF64Arg(fields, 9, 0), parseF64Arg(fields, 10, 1)}
		cam.Fov = math3d.Clamp(parseF64Arg(fields, 11, cam.Fov), 20, 120)
		restored = true
	}
	snap := state.RenderSnapshot(showCol)
	state.Mu.Unlock()

	const w, h = 960, 540
	rgba := render.RenderSnapshotRGBA(&snap, render.CameraPose{
		Position: cam.Position, Target: cam.Target, Up: cam.Up, FovDeg: cam.Fov,
	}, w, h)
	if err := render.WriteRGBAPNG(pngPath, w, h, rgba); err != nil {
		return nil, nil, false, err
	}
	fwd, right, up := cam.Basis()
	return map[string]any{
		"path": pngPath, "label": label, "width": w, "height": h, "renderer": render.RenderBackendName,
		"actual_pose": map[string]any{
			"position": cam.Position, "target": cam.Target, "forward": fwd.Array(),
			"right": right.Array(), "up": up.Array(), "up_reference": cam.Up, "fov": cam.Fov,
		},
		"capture_camera_revision": camRev, "camera_revision": camRev, "restored": restored,
	}, nil, false, nil
}

func handleAssetPreviewCommand(state *EngineState, fields []string) (map[string]any, map[string]any, bool, error) {
	query := fieldAt(fields, 0)
	pngPath := fieldAt(fields, 1)
	if pngPath == "" {
		return nil, nil, false, errors.New("png output path required")
	}
	angle := parseF64Arg(fields, 2, math.Pi/4)
	size := max(min(parseIntArg(fields, 3, 256), 1024), 64)

	state.Mu.Lock()
	gm := state.Game
	state.Mu.Unlock()

	mid := resolveModelField(query, gm, 19353)
	rgba := render.RenderAssetPreviewRGBA(gm, mid, angle, size)
	if err := render.WriteRGBAPNG(pngPath, size, size, rgba); err != nil {
		return nil, nil, false, err
	}
	return map[string]any{"path": pngPath, "model_id": mid, "angle_radians": angle, "renderer": render.RenderBackendName}, nil, false, nil
}
