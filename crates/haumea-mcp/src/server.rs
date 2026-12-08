use crate::tools::{prompt_definitions, render_prompt, resource_definitions, tool_definitions};
use haumea_core::game::GameMount;
use haumea_ipc::dispatch::handle_command;
use haumea_ipc::protocol::default_unix_socket_path;
use haumea_ipc::{EngineState, IpcClient, TransportConfig};
use serde_json::{Value, json};
use std::env;
use std::fs;
use std::io::{BufRead, Write};
use std::path::{Path, PathBuf};
use std::sync::Arc;

pub const MCP_PROTOCOL_VERSION: &str = "2024-11-05";

#[derive(Debug, Clone)]
pub enum BackendMode {
    /// Prefer a live Desktop/Headless IPC socket, transparently falling back to embedded EngineState if offline.
    AutoLiveOrEmbedded,
    /// Always talk to a live `HAUMEA_IPC/1` endpoint.
    LiveIpcOnly,
    /// Always run `EngineState` directly in-process (ideal for CI, standalone CLI, and tests).
    EmbeddedOnly,
}

#[derive(Debug, Clone)]
pub struct McpConfig {
    pub mode: BackendMode,
    pub transport: TransportConfig,
    pub game_dir: Option<String>,
    pub workspace_dir: Option<String>,
}

impl Default for McpConfig {
    fn default() -> Self {
        let (cfg_game, cfg_ws) = read_workspace_cfg();
        let game_dir = env::var("HAUMEA_GAME_DIR").ok().or(cfg_game);
        let workspace_dir = env::var("HAUMEA_WORKSPACE_DIR").ok().or(cfg_ws);
        let transport = if let (Ok(port_str), Ok(token)) = (
            env::var("HAUMEA_ENGINE_TCP_PORT"),
            env::var("HAUMEA_ENGINE_TOKEN"),
        ) && let Ok(port) = port_str.parse::<u16>()
        {
            TransportConfig::Tcp { port, token }
        } else {
            TransportConfig::Unix(default_unix_socket_path())
        };
        Self {
            mode: BackendMode::AutoLiveOrEmbedded,
            transport,
            game_dir,
            workspace_dir,
        }
    }
}

pub struct McpServer {
    config: McpConfig,
    ipc: IpcClient,
    embedded: Option<EngineState>,
    req_seq: u64,
}

impl McpServer {
    pub fn new(config: McpConfig) -> Self {
        let ipc = IpcClient::new(config.transport.clone(), "haumea_mcp");
        let embedded = match config.mode {
            BackendMode::LiveIpcOnly => None,
            BackendMode::EmbeddedOnly => Some(init_embedded_state(&config)),
            BackendMode::AutoLiveOrEmbedded => None, // Lazy-init only if live IPC is unreachable
        };
        Self {
            config,
            ipc,
            embedded,
            req_seq: 0,
        }
    }

    pub fn run_stdio<R: BufRead, W: Write>(&mut self, reader: R, mut writer: W) -> std::io::Result<()> {
        for line in reader.lines() {
            let line = line?;
            let trimmed = line.trim();
            if trimmed.is_empty() {
                continue;
            }
            let parsed: Result<Value, _> = serde_json::from_str(trimmed);
            let response = match parsed {
                Ok(msg) => self.handle_jsonrpc(&msg),
                Err(e) => Some(json!({
                    "jsonrpc": "2.0",
                    "id": Value::Null,
                    "error": { "code": -32700, "message": format!("Parse error: {e}") }
                })),
            };
            if let Some(resp) = response {
                let encoded = serde_json::to_string(&resp)
                    .map_err(|e| std::io::Error::new(std::io::ErrorKind::InvalidData, e))?;
                writeln!(writer, "{encoded}")?;
                writer.flush()?;
            }
        }
        Ok(())
    }

    pub fn handle_jsonrpc(&mut self, msg: &Value) -> Option<Value> {
        let id = msg.get("id").cloned();
        let method = msg.get("method").and_then(Value::as_str).unwrap_or("");
        let params = msg.get("params").cloned().unwrap_or_else(|| json!({}));

        // JSON-RPC notifications (no id) require no response
        if id.is_none() && method.starts_with("notifications/") {
            return None;
        }
        let id_val = id.unwrap_or(Value::Null);

        let result: Result<Value, (i32, String)> = match method {
            "initialize" => {
                let requested = params
                    .get("protocolVersion")
                    .and_then(Value::as_str)
                    .unwrap_or(MCP_PROTOCOL_VERSION);
                Ok(json!({
                    "protocolVersion": requested,
                    "capabilities": {
                        "tools": { "listChanged": false },
                        "resources": { "subscribe": false, "listChanged": false },
                        "prompts": { "listChanged": false }
                    },
                    "serverInfo": {
                        "name": "haumea-studio-rs",
                        "version": env!("CARGO_PKG_VERSION")
                    },
                    "instructions": "Haumea Studio RS MCP platform: author GTA SA / SA-MP / open.mp scenes & playable mission Filterscripts, inspect Scene Architecture, run autonomous collision-grounded playtests, and record wgpu + ffmpeg MP4/GIF videos."
                }))
            }
            "ping" => Ok(json!({})),
            "tools/list" => Ok(json!({ "tools": tool_definitions() })),
            "tools/call" => {
                let tool_name = params
                    .get("name")
                    .and_then(Value::as_str)
                    .unwrap_or("");
                let args = params.get("arguments").cloned().unwrap_or_else(|| json!({}));
                match self.call_tool(tool_name, &args) {
                    Ok(val) => Ok(json!({
                        "content": [{
                            "type": "text",
                            "text": serde_json::to_string_pretty(&val).unwrap_or_else(|_| val.to_string())
                        }],
                        "structuredContent": val,
                        "isError": false
                    })),
                    Err(err_msg) => Ok(json!({
                        "content": [{ "type": "text", "text": err_msg }],
                        "isError": true
                    })),
                }
            }
            "resources/list" => Ok(json!({ "resources": resource_definitions() })),
            "resources/read" => {
                let uri = params.get("uri").and_then(Value::as_str).unwrap_or("");
                self.read_resource(uri).map_err(|e| (-32602, e))
            }
            "prompts/list" => Ok(json!({ "prompts": prompt_definitions() })),
            "prompts/get" => {
                let name = params.get("name").and_then(Value::as_str).unwrap_or("");
                let args = params.get("arguments").cloned().unwrap_or_else(|| json!({}));
                render_prompt(name, &args).map_err(|e| (-32602, e))
            }
            _ => Err((-32601, format!("Method not found: {method}"))),
        };

        Some(match result {
            Ok(res) => json!({ "jsonrpc": "2.0", "id": id_val, "result": res }),
            Err((code, message)) => json!({
                "jsonrpc": "2.0",
                "id": id_val,
                "error": { "code": code, "message": message }
            }),
        })
    }

    fn dispatch_engine(&mut self, command: &str, fields: &[String]) -> Result<(Value, &'static str), String> {
        let field_refs: Vec<&str> = fields.iter().map(String::as_str).collect();
        match self.config.mode {
            BackendMode::LiveIpcOnly => {
                let resp = self
                    .ipc
                    .send_fields(command, &field_refs)
                    .map_err(|e| format!("Failed connecting to live Haumea IPC: {e}"))?;
                Ok((resp, "live_ipc"))
            }
            BackendMode::EmbeddedOnly => {
                let resp = self.dispatch_embedded(command, &field_refs);
                Ok((resp, "embedded"))
            }
            BackendMode::AutoLiveOrEmbedded => {
                if let Ok(resp) = self.ipc.send_fields(command, &field_refs) {
                    return Ok((resp, "live_ipc"));
                }
                let resp = self.dispatch_embedded(command, &field_refs);
                Ok((resp, "embedded"))
            }
        }
    }

    fn dispatch_embedded(&mut self, command: &str, fields: &[&str]) -> Value {
        if self.embedded.is_none() {
            self.embedded = Some(init_embedded_state(&self.config));
        }
        self.req_seq += 1;
        let req_id = format!("mcp{}@haumea_mcp", self.req_seq);
        let state = self.embedded.as_mut().expect("embedded initialized");
        handle_command(state, &req_id, "haumea_mcp", command, fields)
    }

    fn dispatch_json(&mut self, command: &str, payload: &Value) -> Result<Value, String> {
        let encoded = serde_json::to_string(payload).map_err(|e| e.to_string())?;
        let (resp, _mode) = self.dispatch_engine(command, &[encoded])?;
        check_ipc_ok(resp)
    }

    fn call_tool(&mut self, name: &str, args: &Value) -> Result<Value, String> {
        match name {
            "haumea_status" => {
                let (info, mode) = self.dispatch_engine("editor_info", &[])?;
                let info = check_ipc_ok(info)?;
                let (map, _) = self.dispatch_engine("map_status", &[])?;
                let map = check_ipc_ok(map)?;
                let mission = self.dispatch_json("mission_get", &json!({})).ok();
                let play = self.dispatch_json("play_state", &json!({})).ok();
                Ok(json!({
                    "backend_mode": mode,
                    "editor": info,
                    "map": map,
                    "active_mission": mission.as_ref().and_then(|m| m.get("mission")).cloned().unwrap_or(Value::Null),
                    "play_active": play.as_ref().and_then(|p| p.get("play_session")).is_some_and(|s| !s.is_null()),
                }))
            }
            "haumea_survey_area" => {
                let x = args.get("x").and_then(Value::as_f64).ok_or("missing `x`")?;
                let y = args.get("y").and_then(Value::as_f64).ok_or("missing `y`")?;
                let z = args.get("z").and_then(Value::as_f64).unwrap_or(14.0);
                let radius = args.get("radius").and_then(Value::as_f64).unwrap_or(40.0);
                let grid = args.get("grid").and_then(Value::as_i64).unwrap_or(5).clamp(2, 11);

                let (zone, _) = self.dispatch_engine(
                    "inspect_zone",
                    &[x.to_string(), y.to_string(), radius.to_string(), "150".into()],
                )?;
                let zone = check_ipc_ok(zone)?;
                let (surface, _) = self.dispatch_engine(
                    "surface_grid",
                    &[
                        x.to_string(),
                        y.to_string(),
                        z.to_string(),
                        radius.to_string(),
                        grid.to_string(),
                    ],
                )?;
                let surface = check_ipc_ok(surface)?;

                let mut z_min = f64::INFINITY;
                let mut z_max = f64::NEG_INFINITY;
                if let Some(samples) = surface.get("samples").and_then(Value::as_array) {
                    for s in samples {
                        if s.get("hit").and_then(Value::as_bool) == Some(true)
                            && let Some(sz) = s
                                .get("point")
                                .and_then(Value::as_array)
                                .and_then(|p| p.get(2))
                                .and_then(Value::as_f64)
                        {
                            z_min = z_min.min(sz);
                            z_max = z_max.max(sz);
                        }
                    }
                }
                let elevation = if z_min.is_finite() {
                    json!({ "z_min": z_min, "z_max": z_max })
                } else {
                    json!({ "z_min": Value::Null, "z_max": Value::Null })
                };

                let mut captured = Value::Null;
                if let Some(cap_path) = args
                    .get("capture_path")
                    .and_then(Value::as_str)
                    .filter(|s| !s.trim().is_empty())
                {
                    let ref_z = if z_min.is_finite() { z_min } else { z };
                    let cap = self.call_tool(
                        "haumea_capture_view",
                        &json!({
                            "output_path": cap_path,
                            "position": [x - radius * 0.65, y - radius * 0.65, ref_z + 18.0],
                            "target": [x, y, ref_z + 1.5],
                            "width": 960,
                            "height": 540
                        }),
                    )?;
                    captured = cap;
                }

                Ok(json!({
                    "center": [x, y],
                    "radius": radius,
                    "elevation": elevation,
                    "zone": zone,
                    "surface_grid": surface,
                    "capture": captured,
                }))
            }
            "haumea_search_assets" => {
                let kind = args.get("kind").and_then(Value::as_str).unwrap_or("model");
                let query = args.get("query").and_then(Value::as_str).unwrap_or("");
                let limit = args.get("limit").and_then(Value::as_i64).unwrap_or(25).clamp(1, 100);
                match kind {
                    "texture" => {
                        let (resp, _) = self.dispatch_engine(
                            "texture_search",
                            &[query.to_string(), limit.to_string()],
                        )?;
                        check_ipc_ok(resp)
                    }
                    "interior" => {
                        let (resp, _) = self.dispatch_engine(
                            "interiors",
                            &["list".into(), format!("filter={query}"), format!("limit={limit}")],
                        )?;
                        check_ipc_ok(resp)
                    }
                    _ => {
                        let cat = args.get("category").and_then(Value::as_str).unwrap_or("all");
                        let (resp, _) = self.dispatch_engine(
                            "catalog",
                            &[query.to_string(), limit.to_string(), cat.to_string()],
                        )?;
                        check_ipc_ok(resp)
                    }
                }
            }
            "haumea_scene_batch" => {
                let ops = args
                    .get("operations")
                    .and_then(Value::as_array)
                    .ok_or("missing `operations` array")?;
                let (begin_resp, _) =
                    self.dispatch_engine("session_begin", &["mcp_batch".into()])?;
                check_ipc_ok(begin_resp)?;

                let batch_res: Result<Vec<Value>, String> = (|| {
                    let mut results = Vec::with_capacity(ops.len());
                    for op_val in ops {
                        let op = op_val.get("op").and_then(Value::as_str).unwrap_or("");
                        let res = match op {
                            "clear" => check_ipc_ok(self.dispatch_engine("clear", &[])?.0)?,
                            "delete" => {
                                let id = op_val
                                    .get("instance_id")
                                    .and_then(Value::as_u64)
                                    .ok_or("delete op requires `instance_id`")?;
                                check_ipc_ok(self.dispatch_engine("delete", &[id.to_string()])?.0)?
                            }
                            "move" => {
                                let id = op_val
                                    .get("instance_id")
                                    .and_then(Value::as_u64)
                                    .ok_or("move op requires `instance_id`")?;
                                let x = op_val.get("x").and_then(Value::as_f64).unwrap_or(0.0);
                                let y = op_val.get("y").and_then(Value::as_f64).unwrap_or(0.0);
                                let z = op_val.get("z").and_then(Value::as_f64).unwrap_or(0.0);
                                let rx = op_val.get("rx").and_then(Value::as_f64).unwrap_or(0.0);
                                let ry = op_val.get("ry").and_then(Value::as_f64).unwrap_or(0.0);
                                let rz = op_val.get("rz").and_then(Value::as_f64).unwrap_or(0.0);
                                check_ipc_ok(
                                    self.dispatch_engine(
                                        "transform3d",
                                        &[
                                            id.to_string(),
                                            x.to_string(),
                                            y.to_string(),
                                            z.to_string(),
                                            rx.to_string(),
                                            ry.to_string(),
                                            rz.to_string(),
                                        ],
                                    )?
                                    .0,
                                )?
                            }
                            "place" => {
                                let kind = op_val.get("kind").and_then(Value::as_str).unwrap_or("object");
                                let model_id = op_val
                                    .get("model_id")
                                    .and_then(Value::as_i64)
                                    .unwrap_or(19353);
                                let x = op_val.get("x").and_then(Value::as_f64).unwrap_or(0.0);
                                let y = op_val.get("y").and_then(Value::as_f64).unwrap_or(0.0);
                                let z = op_val.get("z").and_then(Value::as_f64).unwrap_or(0.0);
                                let rz = op_val.get("rz").and_then(Value::as_f64).unwrap_or(0.0);
                                let snap = op_val.get("snap").and_then(Value::as_bool).unwrap_or(true);
                                let mut fields = vec![
                                    kind.to_string(),
                                    model_id.to_string(),
                                    x.to_string(),
                                    y.to_string(),
                                    z.to_string(),
                                    rz.to_string(),
                                    if snap { "1".into() } else { "0".into() },
                                ];
                                if let Some(n) = op_val.get("name").and_then(Value::as_str) {
                                    fields.push(format!("name={n}"));
                                }
                                if let Some(g) = op_val.get("group").and_then(Value::as_str) {
                                    fields.push(format!("group={g}"));
                                }
                                if let Some(extra) = op_val.get("extra").and_then(Value::as_object) {
                                    for (k, v) in extra {
                                        if let Some(sv) = v.as_str() {
                                            fields.push(format!("{k}={sv}"));
                                        } else {
                                            fields.push(format!("{k}={v}"));
                                        }
                                    }
                                }
                                check_ipc_ok(self.dispatch_engine("place_element", &fields)?.0)?
                            }
                            other => return Err(format!("unsupported batch op: {other}")),
                        };
                        results.push(res);
                    }
                    Ok(results)
                })();

                match batch_res {
                    Ok(results) => {
                        let (commit_resp, _) = self.dispatch_engine("session_commit", &[])?;
                        check_ipc_ok(commit_resp)?;
                        Ok(json!({ "applied": results.len(), "results": results }))
                    }
                    Err(e) => {
                        let _ = self.dispatch_engine("session_rollback", &[]);
                        Err(e)
                    }
                }
            }
            "haumea_scene_architecture" => self.dispatch_json("scene_architecture", &json!({})),
            "haumea_publish_mission" => self.dispatch_json("mission_publish", args),
            "haumea_get_mission" => self.dispatch_json("mission_get", &json!({})),
            "haumea_export_filterscript" => self.dispatch_json("filterscript_export", args),
            "haumea_import_filterscript" => self.dispatch_json("filterscript_import", args),
            "haumea_playtest_run" => self.dispatch_json("playtest_run", args),
            "haumea_play_step" => {
                let action = args
                    .get("action")
                    .and_then(Value::as_str)
                    .ok_or("missing `action`")?;
                match action {
                    "start" => self.dispatch_json("play_start", args),
                    "stop" => self.dispatch_json("play_stop", &json!({})),
                    "state" => self.dispatch_json("play_state", &json!({})),
                    _ => self.dispatch_json("play_step", args),
                }
            }
            "haumea_record_video" => self.dispatch_json("record_video", args),
            "haumea_capture_view" => {
                let out_path = args
                    .get("output_path")
                    .and_then(Value::as_str)
                    .ok_or("missing `output_path`")?;
                let show_col = args
                    .get("show_collision")
                    .and_then(Value::as_bool)
                    .unwrap_or(false);
                if let (Some(pos), Some(tgt)) = (
                    args.get("position").and_then(Value::as_array),
                    args.get("target").and_then(Value::as_array),
                ) && pos.len() == 3
                    && tgt.len() == 3
                {
                    let fov = args.get("fov").and_then(Value::as_f64).unwrap_or(60.0);
                    let mut fields = vec![
                        out_path.to_string(),
                        "mcp_pose".into(),
                        pos[0].as_f64().unwrap_or(0.0).to_string(),
                        pos[1].as_f64().unwrap_or(0.0).to_string(),
                        pos[2].as_f64().unwrap_or(10.0).to_string(),
                        tgt[0].as_f64().unwrap_or(0.0).to_string(),
                        tgt[1].as_f64().unwrap_or(0.0).to_string(),
                        tgt[2].as_f64().unwrap_or(0.0).to_string(),
                        "0".into(),
                        "0".into(),
                        "1".into(),
                        fov.to_string(),
                    ];
                    if show_col {
                        fields.push("collision=1".into());
                    }
                    let (resp, _) = self.dispatch_engine("capture_pose", &fields)?;
                    check_ipc_ok(resp)
                } else {
                    let mut fields = vec![out_path.to_string(), "current".into()];
                    if show_col {
                        fields.push("collision=1".into());
                    }
                    let (resp, _) = self.dispatch_engine("capture", &fields)?;
                    check_ipc_ok(resp)
                }
            }
            "haumea_environment" => {
                let mut env_resp = Value::Null;
                let mut cam_resp = Value::Null;
                if args.get("hour").is_some()
                    || args.get("minute").is_some()
                    || args.get("weather").is_some()
                {
                    let h = args.get("hour").and_then(Value::as_u64).unwrap_or(12);
                    let m = args.get("minute").and_then(Value::as_u64).unwrap_or(0);
                    let w = args.get("weather").and_then(Value::as_u64).unwrap_or(0);
                    let (r, _) = self.dispatch_engine(
                        "environment",
                        &[h.to_string(), m.to_string(), w.to_string(), w.to_string(), "0.0".into()],
                    )?;
                    env_resp = check_ipc_ok(r)?;
                }
                if let (Some(pos), Some(tgt)) = (
                    args.get("camera_position").and_then(Value::as_array),
                    args.get("camera_target").and_then(Value::as_array),
                ) && pos.len() == 3
                    && tgt.len() == 3
                {
                    let (r, _) = self.dispatch_engine(
                        "camera_move",
                        &[
                            "pose".into(),
                            pos[0].as_f64().unwrap_or(0.0).to_string(),
                            pos[1].as_f64().unwrap_or(0.0).to_string(),
                            pos[2].as_f64().unwrap_or(10.0).to_string(),
                            tgt[0].as_f64().unwrap_or(0.0).to_string(),
                            tgt[1].as_f64().unwrap_or(0.0).to_string(),
                            tgt[2].as_f64().unwrap_or(0.0).to_string(),
                        ],
                    )?;
                    cam_resp = check_ipc_ok(r)?;
                }
                Ok(json!({ "environment": env_resp, "camera": cam_resp }))
            }
            _ => Err(format!("unknown tool: {name}")),
        }
    }

    fn read_resource(&mut self, uri: &str) -> Result<Value, String> {
        match uri {
            "haumea://scene/architecture" => {
                let data = self.dispatch_json("scene_architecture", &json!({}))?;
                Ok(json!({
                    "contents": [{
                        "uri": uri,
                        "mimeType": "application/json",
                        "text": serde_json::to_string_pretty(&data).unwrap_or_default()
                    }]
                }))
            }
            "haumea://mission/current" => {
                let data = self.dispatch_json("mission_get", &json!({}))?;
                Ok(json!({
                    "contents": [{
                        "uri": uri,
                        "mimeType": "application/json",
                        "text": serde_json::to_string_pretty(&data).unwrap_or_default()
                    }]
                }))
            }
            "haumea://mission/filterscript.pwn" => {
                let data = self.dispatch_json("filterscript_export", &json!({ "compile": false }))?;
                let code = data
                    .get("code")
                    .and_then(Value::as_str)
                    .unwrap_or("// No mission or scene loaded yet\n");
                Ok(json!({
                    "contents": [{
                        "uri": uri,
                        "mimeType": "text/plain",
                        "text": code
                    }]
                }))
            }
            "haumea://playtest/state" => {
                let data = self.dispatch_json("play_state", &json!({}))?;
                Ok(json!({
                    "contents": [{
                        "uri": uri,
                        "mimeType": "application/json",
                        "text": serde_json::to_string_pretty(&data).unwrap_or_default()
                    }]
                }))
            }
            _ => Err(format!("unknown resource URI: {uri}")),
        }
    }
}

fn check_ipc_ok(resp: Value) -> Result<Value, String> {
    if resp.get("ok").and_then(Value::as_bool) == Some(false) {
        let err = resp
            .get("error")
            .and_then(Value::as_str)
            .unwrap_or("engine command failed");
        Err(err.to_string())
    } else {
        Ok(resp)
    }
}

fn init_embedded_state(config: &McpConfig) -> EngineState {
    let mut engine = EngineState::default();
    engine.workspace_dir = config.workspace_dir.clone();
    if let Some(ref gd) = config.game_dir {
        match GameMount::open(gd) {
            Ok(mut mount) => {
                if let Some(ref ws) = engine.workspace_dir {
                    mount.mount_workspace_models(Path::new(ws));
                }
                engine.game = Some(Arc::new(mount));
            }
            Err(e) => {
                eprintln!("[haumea-mcp] warning: could not mount GTA SA at {gd}: {e}");
            }
        }
    }
    engine
}

fn read_workspace_cfg() -> (Option<String>, Option<String>) {
    let config_dir = env::var("HAUMEA_CONFIG_DIR").ok().map(PathBuf::from).or_else(|| {
        let home = env::var("HOME").ok()?;
        #[cfg(target_os = "macos")]
        {
            Some(PathBuf::from(home).join("Library/Application Support/Haumea"))
        }
        #[cfg(not(target_os = "macos"))]
        {
            Some(PathBuf::from(home).join(".config/Haumea"))
        }
    });
    let Some(dir) = config_dir else {
        return (None, None);
    };
    let Ok(text) = fs::read_to_string(dir.join("workspace.cfg")) else {
        return (None, None);
    };
    let mut game = None;
    let mut workspace = None;
    for raw in text.lines() {
        let line = raw.trim();
        if let Some(rest) = line.strip_prefix("game ") {
            let v = rest.trim().trim_matches('"');
            if !v.is_empty() {
                game = Some(v.to_string());
            }
        } else if let Some(rest) = line.strip_prefix("workspace ") {
            let v = rest.trim().trim_matches('"');
            if !v.is_empty() {
                workspace = Some(v.to_string());
            }
        }
    }
    (game, workspace)
}
