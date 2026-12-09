package mcp

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"

	"github.com/tinwritescode/haumea-studio-go/pkg/gta"
	"github.com/tinwritescode/haumea-studio-go/pkg/ipc"
)

const ProtocolVersion = "2024-11-05"

type BackendMode int

const (
	AutoLiveOrEmbedded BackendMode = iota
	EmbeddedOnly
	LiveIpcOnly
)

type Options struct {
	Mode         BackendMode
	GameDir      string
	WorkspaceDir string
	SocketPath   string
}

type Server struct {
	opts     Options
	client   *ipc.Client
	embedded *ipc.EngineState
	lastMode string
}

func NewServer(opts Options) *Server {
	cfg := ipc.DefaultTransportFromEnv(opts.SocketPath)
	return &Server{
		opts:     opts,
		client:   ipc.NewClient(cfg, "haumea_mcp"),
		lastMode: "embedded",
	}
}

func (s *Server) ensureEmbedded() *ipc.EngineState {
	if s.embedded != nil {
		return s.embedded
	}
	st := ipc.NewEngineState()
	cfg := ipc.LoadWorkspaceConfig()
	gDir := s.opts.GameDir
	if gDir == "" {
		gDir = os.Getenv("HAUMEA_GAME_DIR")
	}
	if gDir == "" {
		gDir = cfg.GameDir
	}
	wsDir := s.opts.WorkspaceDir
	if wsDir == "" {
		wsDir = os.Getenv("HAUMEA_WORKSPACE_DIR")
	}
	if wsDir == "" {
		wsDir = cfg.WorkspaceDir
	}
	st.WorkspaceDir = wsDir
	if gDir != "" {
		if gm, err := gta.OpenGameMount(gDir); err == nil {
			if wsDir != "" {
				gm.MountWorkspaceModels(wsDir)
			}
			st.Game = gm
		}
	}
	s.embedded = st
	return st
}

func (s *Server) dispatch(cmd string, fields []string) (map[string]any, error) {
	if s.opts.Mode != EmbeddedOnly {
		resp, err := s.client.Call(cmd, fields)
		if err == nil {
			s.lastMode = "live_ipc"
			return resp, nil
		}
		if s.opts.Mode == LiveIpcOnly {
			return nil, err
		}
		// If server responded with an application error (resp != nil), do not fall back to embedded.
		if resp != nil {
			s.lastMode = "live_ipc"
			return nil, err
		}
	}
	s.lastMode = "embedded"
	st := s.ensureEmbedded()
	body, _, _, err := ipc.HandleCommand(st, "embedded", "haumea_mcp", cmd, fields)
	return body, err
}

func (s *Server) dispatchJSON(cmd string, payload any) (map[string]any, error) {
	b, _ := json.Marshal(payload)
	return s.dispatch(cmd, []string{string(b)})
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  map[string]any  `json:"params,omitempty"`
}

func rpcOK(id json.RawMessage, result any) []byte {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	return b
}

func rpcErr(id json.RawMessage, code int, msg string) []byte {
	var idVal any
	if len(id) > 0 {
		idVal = id
	}
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      idVal,
		"error":   map[string]any{"code": code, "message": msg},
	})
	return b
}

// HandleLine processes one JSON-RPC 2.0 request line; returns nil for ignored notifications/blank lines.
func (s *Server) HandleLine(line string) []byte {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return nil
	}
	var req rpcRequest
	if err := json.Unmarshal([]byte(trimmed), &req); err != nil {
		return rpcErr(nil, -32700, "parse error: "+err.Error())
	}
	if len(req.ID) == 0 && strings.HasPrefix(req.Method, "notifications/") {
		return nil
	}

	switch req.Method {
	case "initialize":
		proto := ProtocolVersion
		if v, ok := req.Params["protocolVersion"].(string); ok && v != "" {
			proto = v
		}
		return rpcOK(req.ID, map[string]any{
			"protocolVersion": proto,
			"serverInfo":      map[string]any{"name": "haumea-studio-go", "version": "0.1.0"},
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"resources": map[string]any{"subscribe": false, "listChanged": false},
				"prompts":   map[string]any{"listChanged": false},
			},
		})

	case "ping":
		return rpcOK(req.ID, map[string]any{})

	case "tools/list":
		return rpcOK(req.ID, map[string]any{"tools": ToolDefinitions()})

	case "tools/call":
		name, _ := req.Params["name"].(string)
		args, _ := req.Params["arguments"].(map[string]any)
		if args == nil {
			args = map[string]any{}
		}
		res, err := s.callTool(name, args)
		if err != nil {
			return rpcOK(req.ID, map[string]any{
				"content": []map[string]any{{"type": "text", "text": err.Error()}},
				"isError": true,
			})
		}
		pretty, _ := json.MarshalIndent(res, "", "  ")
		return rpcOK(req.ID, map[string]any{
			"content":           []map[string]any{{"type": "text", "text": string(pretty)}},
			"structuredContent": res,
			"isError":           false,
		})

	case "resources/list":
		return rpcOK(req.ID, map[string]any{"resources": ResourceDefinitions()})

	case "resources/read":
		uri, _ := req.Params["uri"].(string)
		item, err := s.readResource(uri)
		if err != nil {
			return rpcErr(req.ID, -32602, err.Error())
		}
		return rpcOK(req.ID, map[string]any{"contents": []map[string]any{item}})

	case "prompts/list":
		return rpcOK(req.ID, map[string]any{"prompts": PromptDefinitions()})

	case "prompts/get":
		name, _ := req.Params["name"].(string)
		args, _ := req.Params["arguments"].(map[string]any)
		res, err := getPrompt(name, args)
		if err != nil {
			return rpcErr(req.ID, -32602, err.Error())
		}
		return rpcOK(req.ID, res)

	default:
		return rpcErr(req.ID, -32601, "method not found: "+req.Method)
	}
}

func (s *Server) RunStdio(r io.Reader, w io.Writer) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for sc.Scan() {
		if resp := s.HandleLine(sc.Text()); resp != nil {
			if _, err := fmt.Fprintf(w, "%s\n", resp); err != nil {
				return err
			}
		}
	}
	return sc.Err()
}

func argStr(m map[string]any, k string) string {
	v, _ := m[k].(string)
	return v
}

func argFloat(m map[string]any, k string, def float64) float64 {
	if v, ok := m[k].(float64); ok {
		return v
	}
	return def
}

func argInt(m map[string]any, k string, def int) int {
	if v, ok := m[k].(float64); ok {
		return int(v)
	}
	return def
}

func argBool(m map[string]any, k string, def bool) bool {
	if v, ok := m[k].(bool); ok {
		return v
	}
	return def
}

func argVec3(m map[string]any, k string) ([3]float64, bool) {
	arr, ok := m[k].([]any)
	if !ok || len(arr) < 3 {
		return [3]float64{}, false
	}
	var out [3]float64
	for i := 0; i < 3; i++ {
		f, ok := arr[i].(float64)
		if !ok {
			return [3]float64{}, false
		}
		out[i] = f
	}
	return out, true
}

func (s *Server) callTool(name string, args map[string]any) (any, error) {
	switch name {
	case "haumea_status":
		ed, err := s.dispatch("editor_info", nil)
		if err != nil {
			return nil, err
		}
		ms, _ := s.dispatch("map_status", nil)
		mg, _ := s.dispatchJSON("mission_get", map[string]any{})
		ps, _ := s.dispatchJSON("play_state", map[string]any{})
		playActive := ps["play_session"] != nil
		return map[string]any{
			"backend_mode":   s.lastMode,
			"editor":         ed,
			"map":            ms["map"],
			"active_mission": mg["mission"],
			"play_active":    playActive,
		}, nil

	case "haumea_survey_area":
		x := argFloat(args, "x", 0)
		y := argFloat(args, "y", 0)
		z := argFloat(args, "z", 14)
		rad := argFloat(args, "radius", 40)
		grid := max(min(argInt(args, "grid", 5), 11), 2)
		zone, err := s.dispatch("inspect_zone", []string{fmt.Sprintf("%v", x), fmt.Sprintf("%v", y), fmt.Sprintf("%v", rad), "150"})
		if err != nil {
			return nil, err
		}
		sg, _ := s.dispatch("surface_grid", []string{fmt.Sprintf("%v", x), fmt.Sprintf("%v", y), fmt.Sprintf("%v", z), fmt.Sprintf("%v", rad), fmt.Sprintf("%d", grid)})
		zMin, zMax := math.Inf(1), math.Inf(-1)
		if samples, ok := sg["samples"].([]map[string]any); ok {
			for _, sm := range samples {
				if hit, _ := sm["hit"].(bool); hit {
					if pt, ok := sm["point"].([3]float64); ok {
						zMin = min(zMin, pt[2])
						zMax = max(zMax, pt[2])
					}
				}
			}
		}
		elev := map[string]any{"z_min": nil, "z_max": nil}
		if !math.IsInf(zMin, 1) {
			elev["z_min"], elev["z_max"] = zMin, zMax
		}
		var capRes any
		if cp := argStr(args, "capture_path"); cp != "" {
			capRes, err = s.callTool("haumea_capture_view", map[string]any{
				"output_path": cp,
				"position":    []any{x - 0.65*rad, y - 0.65*rad, z + 18},
				"target":      []any{x, y, z},
				"fov":         60.0,
			})
			if err != nil {
				return nil, err
			}
		}
		return map[string]any{
			"center": [3]float64{x, y, z}, "radius": rad, "elevation": elev,
			"zone": zone, "surface_grid": sg, "capture": capRes,
		}, nil

	case "haumea_search_assets":
		q := argStr(args, "query")
		kind := argStr(args, "kind")
		cat := argStr(args, "category")
		lim := max(min(argInt(args, "limit", 25), 100), 1)
		switch kind {
		case "texture":
			return s.dispatch("texture_search", []string{q, fmt.Sprintf("%d", lim)})
		case "interior":
			return s.dispatch("interiors", []string{"list", "filter=" + q, fmt.Sprintf("limit=%d", lim)})
		default:
			return s.dispatch("catalog", []string{q, fmt.Sprintf("%d", lim), cat})
		}

	case "haumea_scene_batch":
		ops, ok := args["operations"].([]any)
		if !ok {
			return nil, errors.New("operations array is required")
		}
		if _, err := s.dispatch("session_begin", []string{"mcp_batch"}); err != nil {
			return nil, err
		}
		results := make([]any, 0, len(ops))
		for _, rawOp := range ops {
			opMap, ok := rawOp.(map[string]any)
			if !ok {
				_, _ = s.dispatch("session_rollback", nil)
				return nil, errors.New("each operation must be an object")
			}
			op := argStr(opMap, "op")
			var (
				res map[string]any
				err error
			)
			switch op {
			case "place":
				kind := argStr(opMap, "kind")
				if kind == "" {
					kind = "object"
				}
				mid := ""
				if m, ok := opMap["model_id"].(float64); ok {
					mid = fmt.Sprintf("%d", int(m))
				}
				snap := "0"
				if argBool(opMap, "snap", true) {
					snap = "1"
				}
				fields := []string{
					kind, mid,
					fmt.Sprintf("%v", argFloat(opMap, "x", 0)),
					fmt.Sprintf("%v", argFloat(opMap, "y", 0)),
					fmt.Sprintf("%v", argFloat(opMap, "z", 10)),
					fmt.Sprintf("%v", argFloat(opMap, "rz", 0)),
					snap,
				}
				if n := argStr(opMap, "name"); n != "" {
					fields = append(fields, "name="+n)
				}
				if g := argStr(opMap, "group"); g != "" {
					fields = append(fields, "group="+g)
				}
				if ext, ok := opMap["extra"].(map[string]any); ok {
					for k, v := range ext {
						fields = append(fields, fmt.Sprintf("%s=%v", k, v))
					}
				}
				res, err = s.dispatch("place_element", fields)
			case "move":
				fields := []string{
					fmt.Sprintf("%d", argInt(opMap, "instance_id", 0)),
					fmt.Sprintf("%v", argFloat(opMap, "x", 0)),
					fmt.Sprintf("%v", argFloat(opMap, "y", 0)),
					fmt.Sprintf("%v", argFloat(opMap, "z", 0)),
					fmt.Sprintf("%v", argFloat(opMap, "rx", 0)),
					fmt.Sprintf("%v", argFloat(opMap, "ry", 0)),
					fmt.Sprintf("%v", argFloat(opMap, "rz", 0)),
				}
				res, err = s.dispatch("transform3d", fields)
			case "delete":
				res, err = s.dispatch("delete", []string{fmt.Sprintf("%d", argInt(opMap, "instance_id", 0))})
			case "clear":
				res, err = s.dispatch("clear", nil)
			default:
				err = fmt.Errorf("unsupported batch op: %s", op)
			}
			if err != nil {
				_, _ = s.dispatch("session_rollback", nil)
				return nil, err
			}
			results = append(results, res)
		}
		if _, err := s.dispatch("session_commit", nil); err != nil {
			return nil, err
		}
		return map[string]any{"applied": len(results), "results": results}, nil

	case "haumea_scene_architecture":
		return s.dispatchJSON("scene_architecture", map[string]any{})
	case "haumea_publish_mission":
		return s.dispatchJSON("mission_publish", args)
	case "haumea_get_mission":
		return s.dispatchJSON("mission_get", map[string]any{})
	case "haumea_export_filterscript":
		return s.dispatchJSON("filterscript_export", args)
	case "haumea_import_filterscript":
		return s.dispatchJSON("filterscript_import", args)
	case "haumea_playtest_run":
		return s.dispatchJSON("playtest_run", args)
	case "haumea_play_step":
		switch argStr(args, "action") {
		case "start":
			return s.dispatchJSON("play_start", args)
		case "stop":
			return s.dispatchJSON("play_stop", map[string]any{})
		case "state":
			return s.dispatchJSON("play_state", map[string]any{})
		default:
			return s.dispatchJSON("play_step", args)
		}
	case "haumea_record_video":
		return s.dispatchJSON("record_video", args)

	case "haumea_capture_view":
		outPath := argStr(args, "output_path")
		if outPath == "" {
			return nil, errors.New("output_path is required")
		}
		showCol := "0"
		if argBool(args, "show_collision", false) {
			showCol = "1"
		}
		pos, hasP := argVec3(args, "position")
		tgt, hasT := argVec3(args, "target")
		if hasP && hasT {
			fov := argFloat(args, "fov", 60)
			return s.dispatch("capture_pose", []string{
				outPath, "mcp_capture",
				fmt.Sprintf("%v", pos[0]), fmt.Sprintf("%v", pos[1]), fmt.Sprintf("%v", pos[2]),
				fmt.Sprintf("%v", tgt[0]), fmt.Sprintf("%v", tgt[1]), fmt.Sprintf("%v", tgt[2]),
				"0", "0", "1", fmt.Sprintf("%v", fov), "show_collision=" + showCol,
			})
		}
		return s.dispatch("capture", []string{outPath, "mcp_capture", "show_collision=" + showCol})

	case "haumea_environment":
		var envRes, camRes any
		if _, hasH := args["hour"]; hasH || args["minute"] != nil || args["weather"] != nil {
			h := fmt.Sprintf("%d", argInt(args, "hour", 12))
			m := fmt.Sprintf("%d", argInt(args, "minute", 0))
			w := fmt.Sprintf("%d", argInt(args, "weather", 0))
			var err error
			envRes, err = s.dispatch("environment", []string{h, m, w})
			if err != nil {
				return nil, err
			}
		}
		if pos, hasP := argVec3(args, "camera_position"); hasP {
			if tgt, hasT := argVec3(args, "camera_target"); hasT {
				var err error
				camRes, err = s.dispatch("camera_move", []string{
					"pose",
					fmt.Sprintf("%v", pos[0]), fmt.Sprintf("%v", pos[1]), fmt.Sprintf("%v", pos[2]),
					fmt.Sprintf("%v", tgt[0]), fmt.Sprintf("%v", tgt[1]), fmt.Sprintf("%v", tgt[2]),
				})
				if err != nil {
					return nil, err
				}
			}
		}
		return map[string]any{"environment": envRes, "camera": camRes}, nil
	}
	return nil, fmt.Errorf("unknown tool: %s", name)
}

func (s *Server) readResource(uri string) (map[string]any, error) {
	switch uri {
	case "haumea://scene/architecture":
		res, err := s.dispatchJSON("scene_architecture", map[string]any{})
		if err != nil {
			return nil, err
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		return map[string]any{"uri": uri, "mimeType": "application/json", "text": string(b)}, nil
	case "haumea://mission/current":
		res, err := s.dispatchJSON("mission_get", map[string]any{})
		if err != nil {
			return nil, err
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		return map[string]any{"uri": uri, "mimeType": "application/json", "text": string(b)}, nil
	case "haumea://mission/filterscript.pwn":
		res, err := s.dispatchJSON("filterscript_export", map[string]any{"compile": false})
		if err != nil {
			return nil, err
		}
		code, _ := res["code"].(string)
		return map[string]any{"uri": uri, "mimeType": "text/plain", "text": code}, nil
	case "haumea://playtest/state":
		res, err := s.dispatchJSON("play_state", map[string]any{})
		if err != nil {
			return nil, err
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		return map[string]any{"uri": uri, "mimeType": "application/json", "text": string(b)}, nil
	default:
		return nil, fmt.Errorf("unknown resource URI: %s", uri)
	}
}

func getPrompt(name string, args map[string]any) (map[string]any, error) {
	switch name {
	case "create_mission_filterscript":
		theme := argStr(args, "theme")
		loc := argStr(args, "location")
		if loc == "" {
			loc = "Grove Street"
		}
		return map[string]any{
			"description": "Create and playtest a SA-MP/open.mp mission filterscript",
			"messages": []map[string]any{{
				"role": "user",
				"content": map[string]any{
					"type": "text",
					"text": fmt.Sprintf("Design, publish, playtest, and record a mission filterscript with theme %q at %s using haumea_survey_area, haumea_publish_mission, haumea_playtest_run, and haumea_record_video.", theme, loc),
				},
			}},
		}, nil
	case "audit_filterscript":
		p := argStr(args, "path")
		return map[string]any{
			"description": "Audit an existing SA-MP/open.mp .pwn filterscript",
			"messages": []map[string]any{{
				"role": "user",
				"content": map[string]any{
					"type": "text",
					"text": fmt.Sprintf("Import %s with haumea_import_filterscript and audit architecture, budgets, and grounding with haumea_scene_architecture.", p),
				},
			}},
		}, nil
	default:
		return nil, fmt.Errorf("unknown prompt: %s", name)
	}
}
