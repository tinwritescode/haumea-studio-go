use serde_json::{Value, json};

pub fn tool_definitions() -> Value {
    json!([
        {
            "name": "haumea_status",
            "description": "Return Haumea Studio RS status: connection mode (live Desktop IPC vs embedded), mounted GTA SA game, active map, published mission summary, and Play Mode state.",
            "inputSchema": {
                "type": "object",
                "properties": {},
                "additionalProperties": false
            }
        },
        {
            "name": "haumea_survey_area",
            "description": "Survey a GTA San Andreas world location around (x, y, radius): returns elevation grid, nearby native GTA buildings & placed elements, and optionally renders a wgpu 3D preview PNG.",
            "inputSchema": {
                "type": "object",
                "required": ["x", "y"],
                "properties": {
                    "x": { "type": "number" },
                    "y": { "type": "number" },
                    "radius": { "type": "number", "default": 40.0 },
                    "grid": { "type": "integer", "default": 5 },
                    "capture_path": { "type": "string", "description": "Optional path to save an overview wgpu PNG screenshot." }
                }
            }
        },
        {
            "name": "haumea_search_assets",
            "description": "Search GTA SA / SA-MP / 0.3.DL assets: models (objects, peds, vehicles), textures, or interiors.",
            "inputSchema": {
                "type": "object",
                "required": ["query"],
                "properties": {
                    "kind": { "type": "string", "enum": ["model", "texture", "interior"], "default": "model" },
                    "query": { "type": "string" },
                    "category": { "type": "string", "enum": ["all", "object", "ped", "vehicle", "samp", "custom"], "default": "all" },
                    "limit": { "type": "integer", "default": 25 }
                }
            }
        },
        {
            "name": "haumea_scene_batch",
            "description": "Atomically edit the 3D scene (place elements, move/rotate, delete, clear). Automatically manages IPC scratch sessions and rolls back on error.",
            "inputSchema": {
                "type": "object",
                "required": ["operations"],
                "properties": {
                    "operations": {
                        "type": "array",
                        "items": {
                            "type": "object",
                            "required": ["op"],
                            "properties": {
                                "op": { "type": "string", "enum": ["place", "move", "delete", "clear"] },
                                "kind": { "type": "string", "default": "object" },
                                "model_id": { "type": "integer" },
                                "x": { "type": "number" },
                                "y": { "type": "number" },
                                "z": { "type": "number" },
                                "rx": { "type": "number", "default": 0.0, "description": "Used by `move` op." },
                                "ry": { "type": "number", "default": 0.0, "description": "Used by `move` op." },
                                "rz": { "type": "number", "default": 0.0 },
                                "snap": { "type": "boolean", "default": true },
                                "name": { "type": "string" },
                                "group": { "type": "string" },
                                "instance_id": { "type": "integer" },
                                "extra": { "type": "object" }
                            }
                        }
                    }
                }
            }
        },
        {
            "name": "haumea_scene_architecture",
            "description": "Analyze and inspect the Scene Architecture: hierarchical Zones -> Groups -> Entities, Mission Flow DAG (nodes & edges), SA-MP/open.mp resource budgets, grounding health, diagnostics, and a Mermaid flowchart.",
            "inputSchema": {
                "type": "object",
                "properties": {},
                "additionalProperties": false
            }
        },
        {
            "name": "haumea_publish_mission",
            "description": "Publish a complete playable Mission & SA-MP/open.mp Filterscript into Haumea Studio RS. Syncs entities into the live 3D scene (with optional ground snap), validates stage references, generates the .pwn Filterscript (optionally writing to disk & compiling with pawncc), and makes it immediately playable in Desktop UI and headless playtester.",
            "inputSchema": {
                "type": "object",
                "required": ["mission"],
                "properties": {
                    "mission": {
                        "type": "object",
                        "description": "MissionSpec JSON: { id, title, description?, command, format?, target_runtime?, start_position: {x,y,z}, start_heading?, player_skin?, environment?, zones?, entities?, stages: [{id, title, objective, zone?, trigger, on_enter?, on_complete?, next_stage?, branches?}], shots? }"
                    },
                    "sync_entities": { "type": "boolean", "default": true },
                    "replace_entities": { "type": "boolean", "default": true },
                    "write_filterscript_path": { "type": "string", "description": "Optional path to write the generated .pwn filterscript." },
                    "save_mission_json_path": { "type": "string", "description": "Optional path to save the mission JSON spec." },
                    "compile": { "type": "boolean", "default": false, "description": "Run local pawncc compiler if runnable on host OS." }
                }
            }
        },
        {
            "name": "haumea_get_mission",
            "description": "Read the currently published MissionSpec, its generated .pwn Filterscript source, and validation diagnostics.",
            "inputSchema": {
                "type": "object",
                "properties": {},
                "additionalProperties": false
            }
        },
        {
            "name": "haumea_export_filterscript",
            "description": "Generate and statically analyze the .pwn Filterscript for the current mission/scene. Optionally writes to disk and runs local pawncc if available.",
            "inputSchema": {
                "type": "object",
                "properties": {
                    "path": { "type": "string", "description": "Optional file path to write the .pwn filterscript." },
                    "compile": { "type": "boolean", "default": true }
                }
            }
        },
        {
            "name": "haumea_import_filterscript",
            "description": "Import and statically analyze an existing SA-MP/open.mp .pwn Filterscript (commands, callbacks, dialogs, timers, missing cleanup warnings) and optionally load its map elements into the 3D scene.",
            "inputSchema": {
                "type": "object",
                "properties": {
                    "path": { "type": "string" },
                    "code": { "type": "string" },
                    "name": { "type": "string" },
                    "load_into_scene": { "type": "boolean", "default": true }
                }
            }
        },
        {
            "name": "haumea_playtest_run",
            "description": "Autonomously playtest the published mission using real GTA SA collision grounding. Executes scripted player actions (commands, walking/driving waypoints, interacting with actors, entering vehicles, responding to dialogs, waiting timers), evaluates assertions, and optionally records an MP4/GIF replay video + 2x2 storyboard PNG.",
            "inputSchema": {
                "type": "object",
                "required": ["script"],
                "properties": {
                    "script": {
                        "type": "object",
                        "required": ["steps"],
                        "properties": {
                            "auto_start_command": { "type": "boolean", "default": true },
                            "steps": { "type": "array", "items": { "type": "object" } },
                            "assertions": { "type": "array", "items": { "type": "object" } }
                        }
                    },
                    "record_video_path": { "type": "string", "description": "Optional .mp4 or .gif path to film the playtest replay." },
                    "storyboard_path": { "type": "string", "description": "Optional .png path for a 2x2 storyboard contact sheet." },
                    "width": { "type": "integer", "default": 640 },
                    "height": { "type": "integer", "default": 360 },
                    "fps": { "type": "integer", "default": 12 },
                    "burn_hud": { "type": "boolean", "default": true }
                }
            }
        },
        {
            "name": "haumea_play_step",
            "description": "Interactive live Play Mode control: start/stop Play Mode or send one player input (command, move_to, move_vector, teleport, interact, enter_vehicle, exit_vehicle, dialog_respond, tick, state). Syncs camera live to Desktop UI.",
            "inputSchema": {
                "type": "object",
                "required": ["action"],
                "properties": {
                    "action": {
                        "type": "string",
                        "enum": ["start", "stop", "state", "command", "move_to", "move_vector", "teleport", "interact", "enter_vehicle", "exit_vehicle", "dialog_respond", "tick"]
                    },
                    "auto_start_command": { "type": "boolean", "default": true },
                    "text": { "type": "string" },
                    "target": { "type": "object" },
                    "position": { "type": "object" },
                    "heading": { "type": "number" },
                    "dx": { "type": "number" },
                    "dy": { "type": "number" },
                    "sprint": { "type": "boolean" },
                    "speed": { "type": "number" },
                    "max_sec": { "type": "number" },
                    "dt": { "type": "number" },
                    "entity_key": { "type": "string" },
                    "button": { "type": "integer" },
                    "listitem": { "type": "integer" },
                    "input_text": { "type": "string" }
                }
            }
        },
        {
            "name": "haumea_record_video",
            "description": "Film the 3D scene or mission via hardware-accelerated wgpu + ffmpeg into .mp4 / .gif (+ optional 2x2 storyboard PNG). Modes: 'orbit' (360 showcase), 'shot' (keyframed CameraShot from mission or inline), or 'replay' (recorded Play Mode / playtest walkthrough).",
            "inputSchema": {
                "type": "object",
                "required": ["output_path"],
                "properties": {
                    "mode": { "type": "string", "enum": ["orbit", "shot", "replay"], "default": "orbit" },
                    "output_path": { "type": "string" },
                    "shot_id": { "type": "string" },
                    "shot": { "type": "object" },
                    "center": { "type": "array", "items": { "type": "number" } },
                    "radius": { "type": "number", "default": 24.0 },
                    "orbit_height": { "type": "number", "default": 10.0, "description": "Orbit camera altitude above center in meters." },
                    "duration_sec": { "type": "number", "default": 3.0 },
                    "caption": { "type": "string" },
                    "width": { "type": "integer", "default": 640 },
                    "height_px": { "type": "integer", "default": 360, "description": "Output video height in pixels." },
                    "fps": { "type": "integer", "default": 12 },
                    "burn_hud": { "type": "boolean", "default": true },
                    "show_collision": { "type": "boolean", "default": false },
                    "storyboard_path": { "type": "string" }
                }
            }
        },
        {
            "name": "haumea_capture_view",
            "description": "Capture a single 960x540 wgpu 3D screenshot PNG at an optional camera pose (or current editor/play camera).",
            "inputSchema": {
                "type": "object",
                "required": ["output_path"],
                "properties": {
                    "output_path": { "type": "string" },
                    "position": { "type": "array", "items": { "type": "number" } },
                    "target": { "type": "array", "items": { "type": "number" } },
                    "fov": { "type": "number", "default": 60.0 },
                    "show_collision": { "type": "boolean", "default": false }
                }
            }
        },
        {
            "name": "haumea_environment",
            "description": "Set GTA SA time of day (hour, minute), weather, or move the live editor camera to focus on a scene area.",
            "inputSchema": {
                "type": "object",
                "properties": {
                    "hour": { "type": "integer" },
                    "minute": { "type": "integer" },
                    "weather": { "type": "integer" },
                    "camera_position": { "type": "array", "items": { "type": "number" } },
                    "camera_target": { "type": "array", "items": { "type": "number" } }
                }
            }
        }
    ])
}

pub fn resource_definitions() -> Value {
    json!([
        {
            "uri": "haumea://scene/architecture",
            "name": "Scene Architecture & Mermaid Graph",
            "description": "Live Zone -> Group -> Entity hierarchy, Mission Flow DAG, budgets, and Mermaid diagram.",
            "mimeType": "application/json"
        },
        {
            "uri": "haumea://mission/current",
            "name": "Published MissionSpec",
            "description": "Currently published MissionSpec JSON and validation diagnostics.",
            "mimeType": "application/json"
        },
        {
            "uri": "haumea://mission/filterscript.pwn",
            "name": "Generated Filterscript (.pwn)",
            "description": "Live SA-MP / open.mp Pawn Filterscript generated from the current mission and scene.",
            "mimeType": "text/plain"
        },
        {
            "uri": "haumea://playtest/state",
            "name": "Play Mode & Playtest Report",
            "description": "Live PlaySession state and most recent autonomous PlaytestReport.",
            "mimeType": "application/json"
        }
    ])
}

pub fn prompt_definitions() -> Value {
    json!([
        {
            "name": "create_mission_filterscript",
            "description": "End-to-end AI workflow to design, publish, playtest, film, and export a playable SA-MP/open.mp mission Filterscript on Haumea Studio RS.",
            "arguments": [
                { "name": "theme", "description": "Mission theme (e.g. Grove Street express delivery, dock heist)", "required": true },
                { "name": "location", "description": "GTA SA location or coordinates", "required": false }
            ]
        },
        {
            "name": "audit_filterscript",
            "description": "Import an existing .pwn Filterscript, inspect its Scene Architecture and grounding/cleanup issues, fix bugs, and verify with an automated playtest.",
            "arguments": [
                { "name": "path", "description": "Path to existing .pwn file", "required": true }
            ]
        }
    ])
}

pub fn render_prompt(name: &str, args: &Value) -> Result<Value, String> {
    match name {
        "create_mission_filterscript" => {
            let theme = args
                .get("theme")
                .and_then(Value::as_str)
                .unwrap_or("Grove Street delivery mission");
            let location = args
                .get("location")
                .and_then(Value::as_str)
                .unwrap_or("Grove Street (2495, -1670, 13.34)");
            let text = format!(
                "Build a playable SA-MP/open.mp Filterscript on Haumea Studio RS for theme: '{theme}' at {location}.\n\
                Follow this verified workflow:\n\
                1. Call `haumea_status` and `haumea_survey_area` to inspect real GTA SA terrain elevations and nearby native buildings.\n\
                2. Call `haumea_search_assets` to pick authentic GTA SA / SA-MP models (objects, peds, vehicles).\n\
                3. Design zones, keyed entities (with `snap_to_ground: true`), multi-stage triggers (interact_actor, dialog_choice, pickup, enter_vehicle, enter_checkpoint), rewards, and cinematic camera shots.\n\
                4. Call `haumea_publish_mission` (with `write_filterscript_path`) to publish the mission live into the 3D scene and generate the leak-free `.pwn` Filterscript.\n\
                5. Call `haumea_scene_architecture` to confirm zero broken references, clean zone hierarchy, and healthy grounding.\n\
                6. Call `haumea_playtest_run` with realistic player steps + assertions (`mission_completed`, `money_at_least`, `max_collision_blocks`) AND set `record_video_path` + `storyboard_path` to film the real run.\n\
                7. Report the `.pwn` Filterscript path, Scene Architecture Mermaid diagram, Playtest assertion results, and recorded video/storyboard paths."
            );
            Ok(json!({
                "description": "Create and verify a playable mission Filterscript on Haumea Studio RS",
                "messages": [{ "role": "user", "content": { "type": "text", "text": text } }]
            }))
        }
        "audit_filterscript" => {
            let path = args
                .get("path")
                .and_then(Value::as_str)
                .unwrap_or("filterscripts/mission.pwn");
            let text = format!(
                "Audit and upgrade the SA-MP/open.mp Filterscript at `{path}` using Haumea Studio RS:\n\
                1. Call `haumea_import_filterscript` with `path: \"{path}\"` to inspect callbacks, commands, dialogs, cleanup warnings, and load map entities.\n\
                2. Call `haumea_scene_architecture` to audit grounding, SA-MP limits, and spatial clusters.\n\
                3. Capture a preview with `haumea_capture_view`, fix any floating/buried elements or missing `OnFilterScriptExit` cleanup, and re-export with `haumea_export_filterscript`."
            );
            Ok(json!({
                "description": "Audit and improve an existing SA-MP/open.mp Filterscript",
                "messages": [{ "role": "user", "content": { "type": "text", "text": text } }]
            }))
        }
        _ => Err(format!("unknown prompt: {name}")),
    }
}
