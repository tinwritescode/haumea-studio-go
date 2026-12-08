use crate::recorder::{RecordMode, RecordRequest, record_video};
use crate::renderer::RenderSnapshot;
use crate::state::EngineState;
use haumea_core::architecture::analyze_scene_architecture;
use haumea_core::filterscript::{analyze_filterscript, generate_filterscript, try_compile_pawncc};
use haumea_core::game::read_text_lossy;
use haumea_core::mission::{
    CameraShot, MissionSpec, sanitize_mission_id, sync_mission_entities_to_document,
    validate_mission,
};
use haumea_core::pawn::export_pawn;
use haumea_core::playtest::{PlayInput, PlaySession, PlaytestScript, run_playtest_script};
use serde_json::{Map, Value, json};
use std::fs;
use std::path::Path;

fn parse_json_payload(fields: &[&str]) -> Result<Value, String> {
    if fields.is_empty() {
        return Ok(json!({}));
    }
    let joined = fields.join("\n");
    let trimmed = joined.trim();
    if trimmed.is_empty() {
        return Ok(json!({}));
    }
    serde_json::from_str(trimmed).map_err(|e| format!("invalid JSON payload: {e}"))
}

pub fn handle_mission_command(
    state: &mut EngineState,
    command: &str,
    fields: &[&str],
) -> Option<Result<Map<String, Value>, String>> {
    match command {
        "mission_publish" => Some(cmd_mission_publish(state, fields)),
        "mission_get" => Some(cmd_mission_get(state)),
        "mission_clear" => Some(cmd_mission_clear(state)),
        "filterscript_export" => Some(cmd_filterscript_export(state, fields)),
        "filterscript_import" => Some(cmd_filterscript_import(state, fields)),
        "scene_architecture" => Some(cmd_scene_architecture(state)),
        "play_start" => Some(cmd_play_start(state, fields)),
        "play_stop" => Some(cmd_play_stop(state)),
        "play_step" => Some(cmd_play_step(state, fields)),
        "play_state" => Some(cmd_play_state(state)),
        "playtest_run" => Some(cmd_playtest_run(state, fields)),
        "record_video" => Some(cmd_record_video(state, fields)),
        _ => None,
    }
}

fn to_map(val: Value) -> Map<String, Value> {
    match val {
        Value::Object(m) => m,
        other => {
            let mut m = Map::new();
            m.insert("value".into(), other);
            m
        }
    }
}

fn cmd_mission_publish(state: &mut EngineState, fields: &[&str]) -> Result<Map<String, Value>, String> {
    let payload = parse_json_payload(fields)?;
    let mission_val = payload.get("mission").unwrap_or(&payload).clone();
    let mut spec: MissionSpec =
        serde_json::from_value(mission_val).map_err(|e| format!("invalid MissionSpec: {e}"))?;
    spec.id = sanitize_mission_id(&spec.id);

    let sync_entities = payload
        .get("sync_entities")
        .and_then(Value::as_bool)
        .unwrap_or(true);
    let replace_entities = payload
        .get("replace_entities")
        .and_then(Value::as_bool)
        .unwrap_or(true);

    // Exit active Play Mode and restore the pre-play document BEFORE syncing the new mission.
    state.restore_play_snapshot();

    let mut entity_ids = std::collections::BTreeMap::new();
    if sync_entities {
        entity_ids = sync_mission_entities_to_document(
            &spec,
            &mut state.document,
            state.game.as_deref(),
            replace_entities,
        );
    }

    if let Some(ref env) = spec.environment {
        state.environment.hour = env.hour;
        state.environment.minute = env.minute;
        state.environment.weather_a = env.weather;
    }

    // Aim editor camera at mission start so Desktop UI immediately shows the published mission
    state.camera.target = [
        spec.start_position.x,
        spec.start_position.y,
        spec.start_position.z + 1.0,
    ];
    state.camera.position = [
        spec.start_position.x - 16.0,
        spec.start_position.y - 16.0,
        spec.start_position.z + 9.0,
    ];

    let diagnostics = validate_mission(&spec, Some(&state.document));
    let filterscript_pwn = generate_filterscript(&spec, &state.document);

    let mut written_pwn: Option<String> = None;
    let mut compile_result = None;
    if let Some(pwn_path_str) = payload
        .get("write_filterscript_path")
        .and_then(Value::as_str)
        .filter(|s| !s.trim().is_empty())
    {
        let p = Path::new(pwn_path_str);
        if let Some(parent) = p.parent()
            && !parent.as_os_str().is_empty()
        {
            fs::create_dir_all(parent).map_err(|e| format!("failed creating pwn dir: {e}"))?;
        }
        fs::write(p, &filterscript_pwn).map_err(|e| format!("failed writing filterscript: {e}"))?;
        written_pwn = Some(pwn_path_str.to_string());
        if payload
            .get("compile")
            .and_then(Value::as_bool)
            .unwrap_or(false)
        {
            compile_result = Some(try_compile_pawncc(
                p,
                state.workspace_dir.as_deref().map(Path::new),
            ));
        }
    }

    if let Some(json_path_str) = payload
        .get("save_mission_json_path")
        .and_then(Value::as_str)
        .filter(|s| !s.trim().is_empty())
    {
        let p = Path::new(json_path_str);
        if let Some(parent) = p.parent()
            && !parent.as_os_str().is_empty()
        {
            let _ = fs::create_dir_all(parent);
        }
        let pretty = serde_json::to_string_pretty(&spec)
            .map_err(|e| format!("failed serializing mission json: {e}"))?;
        fs::write(p, pretty).map_err(|e| format!("failed writing mission json: {e}"))?;
    }

    let architecture = analyze_scene_architecture(
        &state.document,
        Some(&spec),
        state.game.as_deref(),
    );

    state.mission = Some(spec.clone());
    state.bump_mission();
    state.bump_scene();
    state.bump_camera();

    Ok(to_map(json!({
        "mission_id": spec.id,
        "title": spec.title,
        "command": spec.normalized_command(),
        "entity_ids": entity_ids,
        "stage_count": spec.stages.len(),
        "shot_count": spec.shots.len(),
        "diagnostics": diagnostics,
        "written_filterscript_path": written_pwn,
        "compile_result": compile_result,
        "filterscript_pwn": filterscript_pwn,
        "architecture_summary": architecture.summary,
    })))
}

fn cmd_mission_get(state: &EngineState) -> Result<Map<String, Value>, String> {
    let Some(ref spec) = state.mission else {
        return Ok(to_map(json!({
            "mission": Value::Null,
            "filterscript_pwn": Value::Null,
            "diagnostics": [],
        })));
    };
    let diagnostics = validate_mission(spec, Some(&state.document));
    let pwn = generate_filterscript(spec, &state.document);
    Ok(to_map(json!({
        "mission": spec,
        "filterscript_pwn": pwn,
        "diagnostics": diagnostics,
    })))
}

fn cmd_mission_clear(state: &mut EngineState) -> Result<Map<String, Value>, String> {
    state.mission = None;
    state.restore_play_snapshot();
    state.bump_mission();
    Ok(to_map(json!({ "cleared": true })))
}

fn cmd_filterscript_export(
    state: &EngineState,
    fields: &[&str],
) -> Result<Map<String, Value>, String> {
    let payload = parse_json_payload(fields)?;
    let code = if let Some(ref spec) = state.mission {
        generate_filterscript(spec, &state.document)
    } else {
        export_pawn(&state.document)
    };
    let (_, analysis) = analyze_filterscript(state.document.map_name(), &code);

    let mut written_path = None;
    let mut compile_result = None;
    if let Some(path_str) = payload
        .get("path")
        .and_then(Value::as_str)
        .filter(|s| !s.trim().is_empty())
    {
        let p = Path::new(path_str);
        if let Some(parent) = p.parent()
            && !parent.as_os_str().is_empty()
        {
            fs::create_dir_all(parent).map_err(|e| format!("failed creating dir: {e}"))?;
        }
        fs::write(p, &code).map_err(|e| format!("failed writing filterscript: {e}"))?;
        written_path = Some(path_str.to_string());
        if payload
            .get("compile")
            .and_then(Value::as_bool)
            .unwrap_or(true)
        {
            compile_result = Some(try_compile_pawncc(
                p,
                state.workspace_dir.as_deref().map(Path::new),
            ));
        }
    }

    Ok(to_map(json!({
        "path": written_path,
        "code": code,
        "analysis": analysis,
        "compile_result": compile_result,
    })))
}

fn cmd_filterscript_import(
    state: &mut EngineState,
    fields: &[&str],
) -> Result<Map<String, Value>, String> {
    let payload = parse_json_payload(fields)?;
    let (map_name, source) = if let Some(path_str) = payload
        .get("path")
        .and_then(Value::as_str)
        .filter(|s| !s.trim().is_empty())
    {
        let p = Path::new(path_str);
        let name = p
            .file_stem()
            .and_then(|s| s.to_str())
            .unwrap_or("imported_fs")
            .to_string();
        let src = read_text_lossy(p).map_err(|e| format!("failed reading {path_str}: {e}"))?;
        (name, src)
    } else if let Some(code) = payload.get("code").and_then(Value::as_str) {
        let name = payload
            .get("name")
            .and_then(Value::as_str)
            .unwrap_or("imported_fs")
            .to_string();
        (name, code.to_string())
    } else {
        return Err("provide `path` or `code` to import a filterscript".into());
    };

    let load_into_scene = payload
        .get("load_into_scene")
        .and_then(Value::as_bool)
        .unwrap_or(true);
    let (doc, analysis) = analyze_filterscript(&map_name, &source);
    if load_into_scene {
        state.document = doc;
        state.bump_scene();
    }

    Ok(to_map(json!({
        "loaded_into_scene": load_into_scene,
        "analysis": analysis,
    })))
}

fn cmd_scene_architecture(state: &EngineState) -> Result<Map<String, Value>, String> {
    let arch = analyze_scene_architecture(
        &state.document,
        state.mission.as_ref(),
        state.game.as_deref(),
    );
    Ok(to_map(
        serde_json::to_value(arch).map_err(|e| e.to_string())?,
    ))
}

fn cmd_play_start(state: &mut EngineState, fields: &[&str]) -> Result<Map<String, Value>, String> {
    let payload = parse_json_payload(fields)?;
    let auto_start = payload
        .get("auto_start_command")
        .and_then(Value::as_bool)
        .unwrap_or(true);

    state.begin_play_snapshot();
    let mut session = PlaySession::start(
        state.mission.as_ref(),
        &state.document,
        state.game.as_deref(),
    );
    if auto_start && let Some(ref m) = state.mission {
        session.apply_input(
            PlayInput::Command {
                text: m.normalized_command(),
            },
            Some(m),
            &mut state.document,
            state.game.as_deref(),
        );
    }
    let (cam_pos, cam_target) = session.follow_camera();
    state.camera.position = cam_pos;
    state.camera.target = cam_target;
    let out = serde_json::to_value(&session).map_err(|e| e.to_string())?;
    state.play_session = Some(session);
    state.bump_scene();
    state.bump_camera();
    Ok(to_map(json!({ "play_session": out })))
}

fn cmd_play_stop(state: &mut EngineState) -> Result<Map<String, Value>, String> {
    state.restore_play_snapshot();
    state.bump_scene();
    Ok(to_map(json!({ "active": false })))
}

fn cmd_play_step(state: &mut EngineState, fields: &[&str]) -> Result<Map<String, Value>, String> {
    let payload = parse_json_payload(fields)?;
    let input: PlayInput =
        serde_json::from_value(payload).map_err(|e| format!("invalid PlayInput: {e}"))?;

    if state.play_session.is_none() {
        state.begin_play_snapshot();
        state.play_session = Some(PlaySession::start(
            state.mission.as_ref(),
            &state.document,
            state.game.as_deref(),
        ));
    }
    let mission = state.mission.clone();
    let game = state.game.clone();
    if let Some(ref mut session) = state.play_session {
        session.apply_input(input, mission.as_ref(), &mut state.document, game.as_deref());
        let (cam_pos, cam_target) = session.follow_camera();
        state.camera.position = cam_pos;
        state.camera.target = cam_target;
    }
    state.bump_scene();
    state.bump_camera();
    let out = serde_json::to_value(&state.play_session).map_err(|e| e.to_string())?;
    Ok(to_map(json!({ "play_session": out })))
}

fn cmd_play_state(state: &EngineState) -> Result<Map<String, Value>, String> {
    Ok(to_map(json!({
        "play_session": state.play_session,
        "last_playtest": state.last_playtest,
    })))
}

/// Prepares a `playtest_run` request under `EngineState` lock, returning an optional
/// `(RenderSnapshot, RecordRequest)` so video encoding can execute AFTER releasing the lock.
pub fn prepare_playtest_run(
    state: &mut EngineState,
    fields: &[&str],
) -> Result<(Value, Option<(RenderSnapshot, RecordRequest)>), String> {
    let payload = parse_json_payload(fields)?;
    let Some(mission) = state.mission.clone() else {
        return Err("No mission published. Call `mission_publish` first.".into());
    };
    let script: PlaytestScript =
        serde_json::from_value(payload.get("script").unwrap_or(&payload).clone())
            .map_err(|e| format!("invalid PlaytestScript: {e}"))?;

    let report = run_playtest_script(&script, &mission, &state.document, state.game.as_deref());

    let deferred_rec = payload
        .get("record_video_path")
        .and_then(Value::as_str)
        .filter(|s| !s.trim().is_empty())
        .map(|video_path| {
            let snap = RenderSnapshot::from_state(state);
            let req = RecordRequest {
                mode: RecordMode::Replay {
                    frames: report.final_state.replay_frames.clone(),
                    player_skin: mission.player_skin,
                    mission_title: Some(mission.title.clone()),
                },
                output_path: video_path.to_string(),
                width: payload
                    .get("width")
                    .and_then(Value::as_u64)
                    .map(|v| v as u32)
                    .unwrap_or(640),
                height: payload
                    .get("height_px")
                    .or_else(|| payload.get("height"))
                    .and_then(Value::as_u64)
                    .map(|v| v as u32)
                    .unwrap_or(360),
                fps: payload
                    .get("fps")
                    .and_then(Value::as_u64)
                    .map(|v| v as u32)
                    .unwrap_or(12),
                burn_hud: payload
                    .get("burn_hud")
                    .and_then(Value::as_bool)
                    .unwrap_or(true),
                show_collision: false,
                storyboard_path: payload
                    .get("storyboard_path")
                    .and_then(Value::as_str)
                    .map(str::to_string),
                keep_frames_dir: payload
                    .get("keep_frames_dir")
                    .and_then(Value::as_str)
                    .map(str::to_string),
            };
            (snap, req)
        });

    let report_json = serde_json::to_value(&report).map_err(|e| e.to_string())?;
    state.last_playtest = Some(report);
    state.bump_mission();
    Ok((report_json, deferred_rec))
}

fn cmd_playtest_run(state: &mut EngineState, fields: &[&str]) -> Result<Map<String, Value>, String> {
    let (report_json, deferred_rec) = prepare_playtest_run(state, fields)?;
    let recording = match deferred_rec {
        Some((snap, req)) => Some(record_video(&snap, &req)?),
        None => None,
    };
    Ok(to_map(json!({
        "report": report_json,
        "recording": recording,
    })))
}

/// Prepares a `record_video` snapshot and request under lock so encoding can run unlocked.
pub fn prepare_record_video(
    state: &EngineState,
    fields: &[&str],
) -> Result<(RenderSnapshot, RecordRequest), String> {
    let payload = parse_json_payload(fields)?;
    let output_path = payload
        .get("output_path")
        .and_then(Value::as_str)
        .filter(|s| !s.trim().is_empty())
        .ok_or_else(|| "missing `output_path` for record_video".to_string())?
        .to_string();

    let mode_kind = payload
        .get("mode")
        .and_then(Value::as_str)
        .unwrap_or("orbit");

    let mut default_fps = 12u32;
    let mode = match mode_kind {
        "shot" => {
            let shot: CameraShot = if let Some(shot_val) = payload.get("shot") {
                serde_json::from_value(shot_val.clone())
                    .map_err(|e| format!("invalid shot: {e}"))?
            } else if let Some(shot_id) = payload.get("shot_id").and_then(Value::as_str) {
                state
                    .mission
                    .as_ref()
                    .and_then(|m| m.shots.iter().find(|s| s.id == shot_id))
                    .cloned()
                    .ok_or_else(|| format!("shot_id '{shot_id}' not found in active mission"))?
            } else {
                state
                    .mission
                    .as_ref()
                    .and_then(|m| m.shots.first())
                    .cloned()
                    .ok_or_else(|| "no shot provided and active mission has no shots".to_string())?
            };
            default_fps = shot.fps.clamp(4, 30);
            RecordMode::Shot { shot }
        }
        "replay" => {
            let frames = state
                .play_session
                .as_ref()
                .map(|p| p.replay_frames.clone())
                .or_else(|| {
                    state
                        .last_playtest
                        .as_ref()
                        .map(|r| r.final_state.replay_frames.clone())
                })
                .ok_or_else(|| "no replay frames recorded yet; run Play Mode or playtest_run first".to_string())?;
            RecordMode::Replay {
                frames,
                player_skin: state.mission.as_ref().map(|m| m.player_skin).unwrap_or(0),
                mission_title: state.mission.as_ref().map(|m| m.title.clone()),
            }
        }
        _ => {
            let center = payload
                .get("center")
                .and_then(Value::as_array)
                .filter(|a| a.len() == 3)
                .and_then(|a| Some([a[0].as_f64()?, a[1].as_f64()?, a[2].as_f64()?]))
                .unwrap_or(state.camera.target);
            let radius = payload
                .get("radius")
                .and_then(Value::as_f64)
                .unwrap_or(24.0);
            // Separate orbit altitude (`orbit_height` / legacy `height`) from pixel height (`height_px`).
            let orbit_height = payload
                .get("orbit_height")
                .or_else(|| payload.get("height"))
                .and_then(Value::as_f64)
                .unwrap_or(10.0);
            let duration_sec = payload
                .get("duration_sec")
                .and_then(Value::as_f64)
                .unwrap_or(3.0);
            let caption = payload
                .get("caption")
                .and_then(Value::as_str)
                .map(str::to_string)
                .or_else(|| state.mission.as_ref().map(|m| m.title.clone()));
            RecordMode::Orbit {
                center,
                radius,
                height: orbit_height,
                duration_sec,
                caption,
            }
        }
    };

    // Never confuse orbit altitude (`height` in meters) with video pixel height (`height_px`).
    let pixel_height = payload
        .get("height_px")
        .or_else(|| (mode_kind != "orbit").then(|| payload.get("height")).flatten())
        .and_then(Value::as_u64)
        .map(|v| v as u32)
        .unwrap_or(360);

    let req = RecordRequest {
        mode,
        output_path,
        width: payload
            .get("width")
            .and_then(Value::as_u64)
            .map(|v| v as u32)
            .unwrap_or(640),
        height: pixel_height,
        fps: payload
            .get("fps")
            .and_then(Value::as_u64)
            .map(|v| v as u32)
            .unwrap_or(default_fps),
        burn_hud: payload
            .get("burn_hud")
            .and_then(Value::as_bool)
            .unwrap_or(true),
        show_collision: payload
            .get("show_collision")
            .and_then(Value::as_bool)
            .unwrap_or(false),
        storyboard_path: payload
            .get("storyboard_path")
            .and_then(Value::as_str)
            .map(str::to_string),
        keep_frames_dir: payload
            .get("keep_frames_dir")
            .and_then(Value::as_str)
            .map(str::to_string),
    };

    let snap = RenderSnapshot::from_state(state);
    Ok((snap, req))
}

fn cmd_record_video(state: &EngineState, fields: &[&str]) -> Result<Map<String, Value>, String> {
    let (snap, req) = prepare_record_video(state, fields)?;
    let res = record_video(&snap, &req)?;
    Ok(to_map(serde_json::to_value(res).map_err(|e| e.to_string())?))
}
