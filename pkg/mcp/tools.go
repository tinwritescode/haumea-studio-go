package mcp

type ToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type ResourceDef struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description"`
	MimeType    string `json:"mimeType"`
}

type PromptArg struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
}

type PromptDef struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Arguments   []PromptArg `json:"arguments"`
}

func objSchema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func ToolDefinitions() []ToolDef {
	return []ToolDef{
		{
			Name:        "haumea_status",
			Description: "Return Haumea Studio Go status: connection mode (live Desktop IPC vs embedded), mounted GTA SA game, active map, published mission summary, and Play Mode state.",
			InputSchema: objSchema(map[string]any{}),
		},
		{
			Name:        "haumea_survey_area",
			Description: "Survey a GTA San Andreas world location around (x, y, radius): returns elevation grid, nearby native GTA buildings & placed elements, and optionally renders a 3D preview PNG.",
			InputSchema: objSchema(map[string]any{
				"x":            map[string]any{"type": "number"},
				"y":            map[string]any{"type": "number"},
				"z":            map[string]any{"type": "number"},
				"radius":       map[string]any{"type": "number"},
				"grid":         map[string]any{"type": "integer"},
				"capture_path": map[string]any{"type": "string"},
			}, "x", "y"),
		},
		{
			Name:        "haumea_search_assets",
			Description: "Search GTA SA / SA-MP / 0.3.DL assets: models (objects, peds, vehicles), textures, or interiors.",
			InputSchema: objSchema(map[string]any{
				"query":    map[string]any{"type": "string"},
				"kind":     map[string]any{"type": "string", "enum": []string{"model", "texture", "interior"}},
				"category": map[string]any{"type": "string", "enum": []string{"all", "object", "ped", "vehicle", "samp", "custom"}},
				"limit":    map[string]any{"type": "integer"},
			}, "query"),
		},
		{
			Name:        "haumea_scene_batch",
			Description: "Atomically edit the 3D scene (place elements, move/rotate, delete, clear). Automatically manages IPC scratch sessions and rolls back on error.",
			InputSchema: objSchema(map[string]any{
				"operations": map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
			}, "operations"),
		},
		{
			Name:        "haumea_scene_architecture",
			Description: "Analyze and inspect the Scene Architecture: hierarchical Zones -> Groups -> Entities, Mission Flow DAG, SA-MP/open.mp resource budgets, grounding health, and Mermaid flowchart.",
			InputSchema: objSchema(map[string]any{}),
		},
		{
			Name:        "haumea_publish_mission",
			Description: "Publish a complete playable Mission & SA-MP/open.mp Filterscript into Haumea Studio Go.",
			InputSchema: objSchema(map[string]any{
				"mission":                 map[string]any{"type": "object"},
				"sync_entities":           map[string]any{"type": "boolean"},
				"replace_entities":        map[string]any{"type": "boolean"},
				"write_filterscript_path": map[string]any{"type": "string"},
				"save_mission_json_path":  map[string]any{"type": "string"},
				"compile":                 map[string]any{"type": "boolean"},
			}, "mission"),
		},
		{
			Name:        "haumea_get_mission",
			Description: "Read the currently published MissionSpec, its generated .pwn Filterscript source, and validation diagnostics.",
			InputSchema: objSchema(map[string]any{}),
		},
		{
			Name:        "haumea_export_filterscript",
			Description: "Generate and statically analyze the .pwn Filterscript for the current mission/scene.",
			InputSchema: objSchema(map[string]any{
				"path":    map[string]any{"type": "string"},
				"compile": map[string]any{"type": "boolean"},
			}),
		},
		{
			Name:        "haumea_import_filterscript",
			Description: "Import and statically analyze an existing SA-MP/open.mp .pwn Filterscript and optionally load its map elements into the 3D scene.",
			InputSchema: objSchema(map[string]any{
				"path":            map[string]any{"type": "string"},
				"code":            map[string]any{"type": "string"},
				"name":            map[string]any{"type": "string"},
				"load_into_scene": map[string]any{"type": "boolean"},
			}),
		},
		{
			Name:        "haumea_playtest_run",
			Description: "Autonomously playtest the published mission using real GTA SA collision grounding, evaluating assertions and optionally recording video + storyboard.",
			InputSchema: objSchema(map[string]any{
				"script":            map[string]any{"type": "object"},
				"record_video_path": map[string]any{"type": "string"},
				"storyboard_path":   map[string]any{"type": "string"},
				"width":             map[string]any{"type": "integer"},
				"height":            map[string]any{"type": "integer"},
				"fps":               map[string]any{"type": "integer"},
				"burn_hud":          map[string]any{"type": "boolean"},
			}, "script"),
		},
		{
			Name:        "haumea_play_step",
			Description: "Interactive live Play Mode control: start/stop Play Mode or send one player input.",
			InputSchema: objSchema(map[string]any{
				"action": map[string]any{
					"type": "string",
					"enum": []string{"start", "stop", "state", "command", "move_to", "move_vector", "teleport", "interact", "enter_vehicle", "exit_vehicle", "dialog_respond", "tick"},
				},
			}, "action"),
		},
		{
			Name:        "haumea_record_video",
			Description: "Film the 3D scene or mission via pure-Go renderer + ffmpeg into .mp4 / .gif (+ optional 2x2 storyboard PNG).",
			InputSchema: objSchema(map[string]any{
				"output_path":     map[string]any{"type": "string"},
				"mode":            map[string]any{"type": "string", "enum": []string{"orbit", "shot", "replay"}},
				"shot_id":         map[string]any{"type": "string"},
				"shot":            map[string]any{"type": "object"},
				"center":          map[string]any{"type": "array"},
				"radius":          map[string]any{"type": "number"},
				"orbit_height":    map[string]any{"type": "number"},
				"duration_sec":    map[string]any{"type": "number"},
				"caption":         map[string]any{"type": "string"},
				"width":           map[string]any{"type": "integer"},
				"height_px":       map[string]any{"type": "integer"},
				"fps":             map[string]any{"type": "integer"},
				"burn_hud":        map[string]any{"type": "boolean"},
				"show_collision":  map[string]any{"type": "boolean"},
				"storyboard_path": map[string]any{"type": "string"},
			}, "output_path"),
		},
		{
			Name:        "haumea_capture_view",
			Description: "Capture a single 960x540 3D screenshot PNG at an optional camera pose.",
			InputSchema: objSchema(map[string]any{
				"output_path":    map[string]any{"type": "string"},
				"position":       map[string]any{"type": "array"},
				"target":         map[string]any{"type": "array"},
				"fov":            map[string]any{"type": "number"},
				"show_collision": map[string]any{"type": "boolean"},
			}, "output_path"),
		},
		{
			Name:        "haumea_environment",
			Description: "Set GTA SA time of day (hour, minute), weather, or move the live editor camera.",
			InputSchema: objSchema(map[string]any{
				"hour":            map[string]any{"type": "integer"},
				"minute":          map[string]any{"type": "integer"},
				"weather":         map[string]any{"type": "integer"},
				"camera_position": map[string]any{"type": "array"},
				"camera_target":   map[string]any{"type": "array"},
			}),
		},
	}
}

func ResourceDefinitions() []ResourceDef {
	return []ResourceDef{
		{URI: "haumea://scene/architecture", Name: "Scene Architecture", Description: "Hierarchical zones, groups, budgets, and mission DAG.", MimeType: "application/json"},
		{URI: "haumea://mission/current", Name: "Current Mission", Description: "Currently published MissionSpec and diagnostics.", MimeType: "application/json"},
		{URI: "haumea://mission/filterscript.pwn", Name: "Mission Filterscript", Description: "Generated SA-MP/open.mp Pawn filterscript source.", MimeType: "text/plain"},
		{URI: "haumea://playtest/state", Name: "Playtest State", Description: "Live Play Mode session and latest autonomous playtest report.", MimeType: "application/json"},
	}
}

func PromptDefinitions() []PromptDef {
	return []PromptDef{
		{
			Name:        "create_mission_filterscript",
			Description: "Author, validate, playtest, and film a complete SA-MP/open.mp mission filterscript.",
			Arguments: []PromptArg{
				{Name: "theme", Description: "Mission theme and narrative goal", Required: true},
				{Name: "location", Description: "Optional GTA SA location name or coordinates", Required: false},
			},
		},
		{
			Name:        "audit_filterscript",
			Description: "Import, statically inspect, check grounding, and review an existing .pwn filterscript.",
			Arguments: []PromptArg{
				{Name: "path", Description: "Path to the .pwn filterscript file", Required: true},
			},
		},
	}
}
