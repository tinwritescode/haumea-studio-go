use haumea_core::architecture::{SceneArchitecture, analyze_scene_architecture};
use haumea_core::filterscript::generate_filterscript;
use haumea_core::game::{
    GameMount, GameSummary, TextureCatalogEntry, is_world_instance_removed, read_text_lossy,
};
use haumea_core::ide::ModelDef;
use haumea_core::ifp::AnimSummary;
use haumea_core::ipl::{InteriorEntry, IplInstance};
use haumea_core::mapcheck::{MapCheckReport, SupportScope, run_map_check, snap_z_for_element};
use haumea_core::math::{RotationDegrees, Vec3};
use haumea_core::mission::{
    MissionDiagnostic, MissionSpec, sanitize_mission_id, sync_mission_entities_to_document,
    validate_mission,
};
use haumea_core::pawn::{PawnImportReport, export_pawn, parse_map_file, parse_pawn};
use haumea_core::playtest::{PlayInput, PlaySession, PlaytestReport};
use haumea_core::rw::{
    encode_mesh_binary, encode_multimaterial_mesh_binary,
    encode_multimaterial_mesh_binary_from_geoms,
};
use haumea_core::scene::{
    ElementKind, MapDocument, MaterialOverride, PawnFormat, SceneSnapshot,
};
use haumea_ipc::protocol::default_unix_socket_path;
use haumea_ipc::recorder::{RecordMode, RecordRequest, RecordResult, record_video};
use haumea_ipc::renderer::{RenderSnapshot, render_snapshot_rgba};
use haumea_ipc::{
    CameraState, EngineState, EnvironmentState, IpcServerHandle, TransportConfig, ViewSettings,
    start_ipc_server,
};
use serde::Serialize;
use std::collections::BTreeMap;
use std::env;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};
use tauri::ipc::Response;
use tauri::{Emitter, Manager, State};

struct AppState {
    engine: Arc<Mutex<EngineState>>,
    _ipc: Mutex<Option<IpcServerHandle>>,
}

#[derive(Debug, Serialize)]
struct SceneWithRevision {
    scene_revision: u32,
    #[serde(flatten)]
    scene: SceneSnapshot,
}

#[derive(Debug, Serialize)]
struct CameraWithRevision {
    camera_revision: u32,
    #[serde(flatten)]
    camera: CameraState,
}

#[derive(Debug, Serialize)]
struct ImportPawnResponse {
    scene: SceneWithRevision,
    report: PawnImportReport,
}

#[derive(Debug, Serialize)]
struct WorldInstanceItem {
    world_index: usize,
    #[serde(flatten)]
    instance: IplInstance,
}

fn snapshot_with_rev(guard: &EngineState) -> SceneWithRevision {
    SceneWithRevision {
        scene_revision: guard.scene_revision,
        scene: guard.document.snapshot(),
    }
}

fn camera_with_rev(guard: &EngineState) -> CameraWithRevision {
    CameraWithRevision {
        camera_revision: guard.camera_revision,
        camera: guard.camera.clone(),
    }
}

/// Runs a mutation under the engine lock and invokes any pending `on_change` callback
/// *after* releasing the mutex so UI event emitters can never deadlock or re-enter under lock.
fn mutate_engine<T>(
    engine: &Mutex<EngineState>,
    f: impl FnOnce(&mut EngineState) -> Result<T, String>,
) -> Result<T, String> {
    let (result, notify) = {
        let mut guard = engine.lock().map_err(|e| e.to_string())?;
        let res = f(&mut guard);
        let cb = guard.take_notify();
        (res, cb)
    };
    if let Some(cb) = notify {
        cb();
    }
    result
}

fn clone_game(engine: &Mutex<EngineState>) -> Result<Option<Arc<GameMount>>, String> {
    let guard = engine.lock().map_err(|e| e.to_string())?;
    Ok(guard.game.as_ref().map(Arc::clone))
}

fn encode_hmtx(width: u32, height: u32, rgba: &[u8]) -> Vec<u8> {
    let mut buf = Vec::with_capacity(12 + rgba.len());
    buf.extend_from_slice(b"HMTX");
    buf.extend_from_slice(&width.to_le_bytes());
    buf.extend_from_slice(&height.to_le_bytes());
    buf.extend_from_slice(rgba);
    buf
}

fn default_empty_state() -> EngineState {
    let mut state = EngineState::default();
    state.document = MapDocument::new("untitled", PawnFormat::Streamer);
    // Start at Grove Street when GTA SA is mounted so live world is visible immediately
    state.camera = CameraState {
        position: [2484.0, -1682.0, 17.5],
        target: [2496.0, -1670.0, 13.8],
        up: [0.0, 0.0, 1.0],
        fov: 60.0,
        viewport: [1280, 720],
    };
    state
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

#[tauri::command]
async fn mount_game(path: String, state: State<'_, AppState>) -> Result<GameSummary, String> {
    let ws_dir = {
        let guard = state.engine.lock().map_err(|e| e.to_string())?;
        guard.workspace_dir.clone()
    };
    let mount = tauri::async_runtime::spawn_blocking(move || {
        let mut m = GameMount::open(&path).map_err(|e| e.to_string())?;
        if let Some(ws) = ws_dir {
            m.mount_workspace_models(Path::new(&ws));
        }
        Ok::<_, String>(m)
    })
    .await
    .map_err(|e| e.to_string())??;
    let summary = mount.summary();
    mutate_engine(&state.engine, |guard| {
        guard.game = Some(Arc::new(mount));
        guard.bump_scene();
        Ok(())
    })?;
    Ok(summary)
}

#[tauri::command]
fn get_game_summary(state: State<'_, AppState>) -> Result<Option<GameSummary>, String> {
    let guard = state.engine.lock().map_err(|e| e.to_string())?;
    Ok(guard.game.as_deref().map(GameMount::summary))
}

#[tauri::command]
fn search_models(
    query: String,
    category: Option<String>,
    limit: usize,
    state: State<'_, AppState>,
) -> Result<Vec<ModelDef>, String> {
    let guard = state.engine.lock().map_err(|e| e.to_string())?;
    let Some(game) = guard.game.as_deref() else {
        return Ok(Vec::new());
    };
    Ok(game
        .search_models_filtered(&query, category.as_deref(), limit.min(200))
        .into_iter()
        .cloned()
        .collect())
}

#[tauri::command]
async fn search_textures(
    query: String,
    limit: usize,
    state: State<'_, AppState>,
) -> Result<Vec<TextureCatalogEntry>, String> {
    let Some(game) = clone_game(&state.engine)? else {
        return Ok(Vec::new());
    };
    tauri::async_runtime::spawn_blocking(move || game.search_textures(&query, limit.min(120)))
        .await
        .map_err(|e| e.to_string())
}

#[tauri::command]
fn list_interiors(
    filter: Option<String>,
    limit: Option<usize>,
    state: State<'_, AppState>,
) -> Result<Vec<InteriorEntry>, String> {
    let guard = state.engine.lock().map_err(|e| e.to_string())?;
    let Some(game) = guard.game.as_deref() else {
        return Ok(Vec::new());
    };
    let q = filter.unwrap_or_default().trim().to_ascii_lowercase();
    let cap = limit.unwrap_or(120).min(500);
    Ok(game
        .interiors()
        .iter()
        .filter(|e| {
            q.is_empty()
                || e.name.to_ascii_lowercase().contains(&q)
                || e.key.to_ascii_lowercase().contains(&q)
                || e.interior.to_string() == q
        })
        .take(cap)
        .cloned()
        .collect())
}

#[tauri::command]
fn list_anim_libraries(state: State<'_, AppState>) -> Result<Vec<String>, String> {
    let guard = state.engine.lock().map_err(|e| e.to_string())?;
    let Some(game) = guard.game.as_deref() else {
        return Ok(Vec::new());
    };
    Ok(game.anim_libraries().to_vec())
}

#[tauri::command]
async fn list_anims_in_library(
    library: String,
    state: State<'_, AppState>,
) -> Result<Vec<AnimSummary>, String> {
    let Some(game) = clone_game(&state.engine)? else {
        return Ok(Vec::new());
    };
    tauri::async_runtime::spawn_blocking(move || {
        game.list_anims_in_library(&library).map_err(|e| e.to_string())
    })
    .await
    .map_err(|e| e.to_string())?
}

#[tauri::command]
async fn get_posed_model_mesh(
    model_id: i32,
    anim_lib: Option<String>,
    anim_name: Option<String>,
    time_sec: f32,
    looped: Option<bool>,
    state: State<'_, AppState>,
) -> Result<Response, String> {
    let Some(game) = clone_game(&state.engine)? else {
        return Ok(Response::new(Vec::new()));
    };
    let bytes = tauri::async_runtime::spawn_blocking(move || {
        let Some((geoms, _dur)) = game
            .load_posed_model_mesh(
                model_id,
                anim_lib.as_deref(),
                anim_name.as_deref(),
                time_sec,
                looped.unwrap_or(true),
            )
            .map_err(|e| e.to_string())?
        else {
            return Ok(Vec::new());
        };
        Ok::<Vec<u8>, String>(encode_multimaterial_mesh_binary_from_geoms(&geoms))
    })
    .await
    .map_err(|e| e.to_string())??;
    Ok(Response::new(bytes))
}

#[tauri::command]
fn get_world_instances_near(
    x: f64,
    y: f64,
    radius: f64,
    limit: usize,
    interior: Option<i32>,
    all_interiors: Option<bool>,
    state: State<'_, AppState>,
) -> Result<Vec<WorldInstanceItem>, String> {
    let guard = state.engine.lock().map_err(|e| e.to_string())?;
    let Some(game) = guard.game.as_deref() else {
        return Ok(Vec::new());
    };
    let target_int = interior.unwrap_or(guard.view.interior);
    let show_all = all_interiors.unwrap_or(guard.view.all_interiors);
    let removals = guard.document.removals();

    let mut nearby: Vec<WorldInstanceItem> = game
        .world_instances_in_radius(x, y, radius.clamp(10.0, 450.0))
        .into_iter()
        .filter(|(_, inst)| {
            !game.is_lod_instance(inst)
                && (show_all || inst.interior == target_int)
                && !is_world_instance_removed(inst, removals)
        })
        .map(|(world_index, inst)| WorldInstanceItem {
            world_index,
            instance: inst.clone(),
        })
        .collect();
    nearby.sort_by(|a, b| {
        let da = (a.instance.position.x - x).powi(2) + (a.instance.position.y - y).powi(2);
        let db = (b.instance.position.x - x).powi(2) + (b.instance.position.y - y).powi(2);
        da.total_cmp(&db)
    });
    nearby.truncate(limit.min(500));
    Ok(nearby)
}

#[tauri::command]
fn get_camera(state: State<'_, AppState>) -> Result<CameraWithRevision, String> {
    let guard = state.engine.lock().map_err(|e| e.to_string())?;
    Ok(camera_with_rev(&guard))
}

#[tauri::command]
fn set_camera(
    position: [f64; 3],
    target: [f64; 3],
    fov: Option<f64>,
    viewport: Option<[u32; 2]>,
    bump_revision: Option<bool>,
    state: State<'_, AppState>,
) -> Result<CameraWithRevision, String> {
    let mut guard = state.engine.lock().map_err(|e| e.to_string())?;
    guard.camera.position = position;
    guard.camera.target = target;
    if let Some(f) = fov {
        guard.camera.fov = f.clamp(20.0, 120.0);
    }
    if let Some(vp) = viewport {
        guard.camera.viewport = [vp[0].max(1), vp[1].max(1)];
    }
    if bump_revision.unwrap_or(false) {
        guard.camera_revision = guard.camera_revision.wrapping_add(1);
    }
    Ok(camera_with_rev(&guard))
}

#[tauri::command]
fn get_environment(state: State<'_, AppState>) -> Result<EnvironmentState, String> {
    let guard = state.engine.lock().map_err(|e| e.to_string())?;
    Ok(guard.environment.clone())
}

#[tauri::command]
fn set_environment(
    hour: u8,
    minute: Option<u8>,
    weather_a: Option<u8>,
    state: State<'_, AppState>,
) -> Result<EnvironmentState, String> {
    mutate_engine(&state.engine, |guard| {
        guard.environment.hour = hour % 24;
        if let Some(m) = minute {
            guard.environment.minute = m % 60;
        }
        if let Some(w) = weather_a {
            guard.environment.weather_a = w;
        }
        guard.bump_scene();
        Ok(guard.environment.clone())
    })
}

#[tauri::command]
fn get_view_settings(state: State<'_, AppState>) -> Result<ViewSettings, String> {
    let guard = state.engine.lock().map_err(|e| e.to_string())?;
    Ok(guard.view.clone())
}

#[tauri::command]
fn set_view_settings(
    interior: Option<i32>,
    all_interiors: Option<bool>,
    collision: Option<bool>,
    state: State<'_, AppState>,
) -> Result<ViewSettings, String> {
    mutate_engine(&state.engine, |guard| {
        if let Some(i) = interior {
            guard.view.interior = i;
        }
        if let Some(a) = all_interiors {
            guard.view.all_interiors = a;
        }
        if let Some(c) = collision {
            guard.view.collision = c;
        }
        guard.bump_scene();
        Ok(guard.view.clone())
    })
}

#[tauri::command]
async fn capture_wgpu_preview(
    width: Option<u32>,
    height: Option<u32>,
    state: State<'_, AppState>,
) -> Result<Response, String> {
    let w = width.unwrap_or(960).clamp(160, 1280);
    let h = height.unwrap_or(540).clamp(90, 720);
    // Snapshot engine inputs under lock and release Mutex<EngineState> BEFORE GPU/software rendering.
    let (snap, cam, show_col) = {
        let guard = state.engine.lock().map_err(|e| e.to_string())?;
        (
            RenderSnapshot::from_state(&guard),
            guard.camera.clone(),
            guard.view.collision,
        )
    };
    let bytes = tauri::async_runtime::spawn_blocking(move || {
        let rgba = render_snapshot_rgba(&snap, &cam, w, h, show_col);
        encode_hmtx(w, h, &rgba)
    })
    .await
    .map_err(|e| e.to_string())?;
    Ok(Response::new(bytes))
}

#[tauri::command]
async fn get_model_mesh_binary(
    model_id: i32,
    state: State<'_, AppState>,
) -> Result<Response, String> {
    let Some(game) = clone_game(&state.engine)? else {
        return Ok(Response::new(Vec::new()));
    };
    let bytes = tauri::async_runtime::spawn_blocking(move || {
        let Some(model) = game.load_model_mesh(model_id).map_err(|e| e.to_string())? else {
            return Ok(Vec::new());
        };
        Ok::<Vec<u8>, String>(encode_mesh_binary(&model))
    })
    .await
    .map_err(|e| e.to_string())??;
    Ok(Response::new(bytes))
}

#[tauri::command]
async fn get_model_multimaterial_mesh(
    model_id: i32,
    state: State<'_, AppState>,
) -> Result<Response, String> {
    let Some(game) = clone_game(&state.engine)? else {
        return Ok(Response::new(Vec::new()));
    };
    let bytes = tauri::async_runtime::spawn_blocking(move || {
        let Some(model) = game.load_model_mesh(model_id).map_err(|e| e.to_string())? else {
            return Ok(Vec::new());
        };
        Ok::<Vec<u8>, String>(encode_multimaterial_mesh_binary(&model))
    })
    .await
    .map_err(|e| e.to_string())??;
    Ok(Response::new(bytes))
}

#[tauri::command]
async fn get_model_texture_binary(
    model_id: i32,
    state: State<'_, AppState>,
) -> Result<Response, String> {
    let Some(game) = clone_game(&state.engine)? else {
        return Ok(Response::new(Vec::new()));
    };
    let bytes = tauri::async_runtime::spawn_blocking(move || {
        let Some(def) = game.get_model(model_id) else {
            return Ok(Vec::new());
        };
        let Some(dff) = game.load_model_mesh(model_id).map_err(|e| e.to_string())? else {
            return Ok(Vec::new());
        };
        let tex_name = dff
            .geometries
            .first()
            .and_then(|g| g.materials.first())
            .and_then(|m| m.texture_name.as_deref());
        let Some(tex_name) = tex_name else {
            return Ok(Vec::new());
        };
        let Some(tex) = game
            .load_texture(&def.txd_name, tex_name)
            .map_err(|e| e.to_string())?
        else {
            return Ok(Vec::new());
        };
        Ok::<Vec<u8>, String>(encode_hmtx(tex.width, tex.height, &tex.rgba))
    })
    .await
    .map_err(|e| e.to_string())??;
    Ok(Response::new(bytes))
}

#[tauri::command]
async fn get_texture_rgba(
    txd_name: String,
    texture_name: String,
    source_model_id: Option<i32>,
    state: State<'_, AppState>,
) -> Result<Response, String> {
    let tex_trimmed = texture_name.trim().to_string();
    if tex_trimmed.is_empty() || tex_trimmed.eq_ignore_ascii_case("none") {
        return Ok(Response::new(Vec::new()));
    }
    let Some(game) = clone_game(&state.engine)? else {
        return Ok(Response::new(Vec::new()));
    };
    let bytes = tauri::async_runtime::spawn_blocking(move || {
        let txd_trimmed = txd_name.trim();
        let model_txd = source_model_id
            .and_then(|id| game.get_model(id))
            .map(|m| m.txd_name.as_str());
        let primary_txd = if !txd_trimmed.is_empty() && !txd_trimmed.eq_ignore_ascii_case("none") {
            Some(txd_trimmed)
        } else {
            model_txd
        };
        let Some(txd) = primary_txd else {
            return Ok(Vec::new());
        };
        let mut loaded = game
            .load_texture(txd, &tex_trimmed)
            .map_err(|e| e.to_string())?;
        if loaded.is_none()
            && let Some(fallback_txd) = model_txd
            && !fallback_txd.eq_ignore_ascii_case(txd)
        {
            loaded = game
                .load_texture(fallback_txd, &tex_trimmed)
                .map_err(|e| e.to_string())?;
        }
        let Some(tex) = loaded else {
            return Ok(Vec::new());
        };
        Ok::<Vec<u8>, String>(encode_hmtx(tex.width, tex.height, &tex.rgba))
    })
    .await
    .map_err(|e| e.to_string())??;
    Ok(Response::new(bytes))
}

#[tauri::command]
fn get_scene(state: State<'_, AppState>) -> Result<SceneWithRevision, String> {
    let guard = state.engine.lock().map_err(|e| e.to_string())?;
    Ok(snapshot_with_rev(&guard))
}

#[tauri::command]
async fn check_map(state: State<'_, AppState>) -> Result<MapCheckReport, String> {
    let (doc, game) = {
        let guard = state.engine.lock().map_err(|e| e.to_string())?;
        (guard.document.clone(), guard.game.clone())
    };
    tauri::async_runtime::spawn_blocking(move || run_map_check(&doc, game.as_deref()))
        .await
        .map_err(|e| format!("map check task failed: {e}"))
}

#[tauri::command]
fn new_map(
    map_name: String,
    format: PawnFormat,
    state: State<'_, AppState>,
) -> Result<SceneWithRevision, String> {
    mutate_engine(&state.engine, |guard| {
        guard.document = MapDocument::new(map_name, format);
        guard.bump_scene();
        Ok(snapshot_with_rev(guard))
    })
}

#[tauri::command]
fn set_map_format(
    format: PawnFormat,
    state: State<'_, AppState>,
) -> Result<SceneWithRevision, String> {
    mutate_engine(&state.engine, |guard| {
        guard.document.set_format(format);
        guard.bump_scene();
        Ok(snapshot_with_rev(guard))
    })
}

#[tauri::command]
fn import_pawn(
    map_name: String,
    source: String,
    state: State<'_, AppState>,
) -> Result<ImportPawnResponse, String> {
    let parsed = parse_pawn(&map_name, &source);
    mutate_engine(&state.engine, |guard| {
        guard.document = parsed.document;
        guard.bump_scene();
        Ok(ImportPawnResponse {
            scene: snapshot_with_rev(guard),
            report: parsed.report,
        })
    })
}

#[tauri::command]
async fn import_pawn_file(
    path: String,
    state: State<'_, AppState>,
) -> Result<ImportPawnResponse, String> {
    let path_for_read = path.clone();
    let mut parsed = tauri::async_runtime::spawn_blocking(move || {
        let source = read_text_lossy(Path::new(&path_for_read)).map_err(|e| e.to_string())?;
        Ok::<_, String>(parse_map_file(Path::new(&path_for_read), &source))
    })
    .await
    .map_err(|e| e.to_string())??;
    parsed.document.set_path(Some(path));
    parsed.document.mark_clean();
    mutate_engine(&state.engine, |guard| {
        guard.document = parsed.document;
        guard.bump_scene();
        Ok(ImportPawnResponse {
            scene: snapshot_with_rev(guard),
            report: parsed.report,
        })
    })
}

#[tauri::command]
fn export_pawn_code(state: State<'_, AppState>) -> Result<String, String> {
    let guard = state.engine.lock().map_err(|e| e.to_string())?;
    Ok(export_pawn(&guard.document))
}

#[tauri::command]
async fn save_pawn_file(
    path: String,
    state: State<'_, AppState>,
) -> Result<SceneWithRevision, String> {
    let (code, saved_rev) = {
        let guard = state.engine.lock().map_err(|e| e.to_string())?;
        if guard.document.has_any_session() {
            return Err("commit or roll back the active edit session before saving".into());
        }
        let mut export_doc = guard.document.clone();
        if let Some(stem) = Path::new(&path).file_stem().and_then(|s| s.to_str()) {
            export_doc.set_map_name(stem);
        }
        (export_pawn(&export_doc), guard.scene_revision)
    };
    let path_for_write = path.clone();
    tauri::async_runtime::spawn_blocking(move || {
        let p = Path::new(&path_for_write);
        if let Some(parent) = p.parent()
            && !parent.as_os_str().is_empty()
        {
            fs::create_dir_all(parent).map_err(|e| e.to_string())?;
        }
        fs::write(p, code).map_err(|e| e.to_string())
    })
    .await
    .map_err(|e| e.to_string())??;

    mutate_engine(&state.engine, |guard| {
        if let Some(stem) = Path::new(&path).file_stem().and_then(|s| s.to_str()) {
            guard.document.set_map_name(stem);
        }
        guard.document.set_path(Some(path));
        if guard.scene_revision == saved_rev {
            guard.document.mark_clean();
        }
        guard.bump_scene();
        Ok(snapshot_with_rev(guard))
    })
}

#[tauri::command]
fn add_object(
    model_id: i32,
    position: Vec3,
    rotation: RotationDegrees,
    state: State<'_, AppState>,
) -> Result<SceneWithRevision, String> {
    mutate_engine(&state.engine, |guard| {
        guard.document.add_object(model_id, position, rotation);
        guard.bump_scene();
        Ok(snapshot_with_rev(guard))
    })
}

#[tauri::command]
fn add_element(
    kind: ElementKind,
    model_id: i32,
    mut position: Vec3,
    rotation: RotationDegrees,
    extra: Option<BTreeMap<String, String>>,
    snap: Option<bool>,
    state: State<'_, AppState>,
) -> Result<SceneWithRevision, String> {
    mutate_engine(&state.engine, |guard| {
        let mut props = extra.unwrap_or_default();
        let default_interior = if guard.view.interior > 0 {
            guard.view.interior
        } else {
            -1
        };
        let scope = SupportScope::new(
            props
                .get("world")
                .and_then(|s| s.parse::<i32>().ok())
                .unwrap_or(-1),
            props
                .get("interior")
                .and_then(|s| s.parse::<i32>().ok())
                .unwrap_or(default_interior),
        );
        if scope.interior_id >= 0 {
            props
                .entry("interior".into())
                .or_insert_with(|| scope.interior_id.to_string());
        }
        if snap.unwrap_or(false)
            && let Some(ref game) = guard.game
            && let Some(snapped_z) = snap_z_for_element(
                kind,
                model_id,
                None,
                scope,
                position.x,
                position.y,
                position.z,
                guard.document.objects(),
                guard.document.removals(),
                game,
            )
        {
            position.z = snapped_z;
        }
        guard
            .document
            .add_element(kind, model_id, position, rotation, props);
        guard.bump_scene();
        Ok(snapshot_with_rev(guard))
    })
}

#[tauri::command]
fn update_element_properties(
    id: u64,
    props: BTreeMap<String, String>,
    state: State<'_, AppState>,
) -> Result<SceneWithRevision, String> {
    mutate_engine(&state.engine, |guard| {
        guard
            .document
            .update_properties(id, &props)
            .map_err(|e| e.to_string())?;
        guard.bump_scene();
        Ok(snapshot_with_rev(guard))
    })
}

#[tauri::command]
fn snap_element_to_ground(id: u64, state: State<'_, AppState>) -> Result<SceneWithRevision, String> {
    mutate_engine(&state.engine, |guard| {
        let Some(obj) = guard.document.objects().iter().find(|o| o.id == id).cloned() else {
            return Err(format!("element not found: {id}"));
        };
        let Some(ref game) = guard.game else {
            return Err("mount GTA SA first to snap to ground".into());
        };
        let Some(snapped_z) = snap_z_for_element(
            obj.kind,
            obj.model_id,
            Some(obj.id),
            SupportScope::new(obj.world_id, obj.interior_id),
            obj.position.x,
            obj.position.y,
            obj.position.z,
            guard.document.objects(),
            guard.document.removals(),
            game,
        ) else {
            return Err("no ground collision found below element".into());
        };
        let mut pos = obj.position;
        pos.z = snapped_z;
        guard
            .document
            .update_transform(id, pos, obj.rotation)
            .map_err(|e| e.to_string())?;
        guard.bump_scene();
        Ok(snapshot_with_rev(guard))
    })
}

#[tauri::command]
fn remove_world_building(
    model_id: i32,
    position: Vec3,
    radius: f32,
    state: State<'_, AppState>,
) -> Result<SceneWithRevision, String> {
    mutate_engine(&state.engine, |guard| {
        guard
            .document
            .add_removal(model_id, position, radius.max(0.25));
        guard.bump_scene();
        Ok(snapshot_with_rev(guard))
    })
}

#[tauri::command]
fn restore_world_building(id: u64, state: State<'_, AppState>) -> Result<SceneWithRevision, String> {
    mutate_engine(&state.engine, |guard| {
        guard
            .document
            .remove_removal(id)
            .map_err(|e| e.to_string())?;
        guard.bump_scene();
        Ok(snapshot_with_rev(guard))
    })
}

#[tauri::command]
fn update_object_transform(
    id: u64,
    position: Vec3,
    rotation: RotationDegrees,
    state: State<'_, AppState>,
) -> Result<SceneWithRevision, String> {
    mutate_engine(&state.engine, |guard| {
        guard
            .document
            .update_transform(id, position, rotation)
            .map_err(|e| e.to_string())?;
        guard.bump_scene();
        Ok(snapshot_with_rev(guard))
    })
}

#[tauri::command]
fn set_object_material(
    id: u64,
    material: MaterialOverride,
    state: State<'_, AppState>,
) -> Result<SceneWithRevision, String> {
    mutate_engine(&state.engine, |guard| {
        guard
            .document
            .set_material(id, material)
            .map_err(|e| e.to_string())?;
        guard.bump_scene();
        Ok(snapshot_with_rev(guard))
    })
}

#[tauri::command]
fn clear_object_material(
    id: u64,
    slot: i32,
    state: State<'_, AppState>,
) -> Result<SceneWithRevision, String> {
    mutate_engine(&state.engine, |guard| {
        guard
            .document
            .clear_material(id, slot)
            .map_err(|e| e.to_string())?;
        guard.bump_scene();
        Ok(snapshot_with_rev(guard))
    })
}

#[tauri::command]
fn duplicate_object(
    id: u64,
    offset: Vec3,
    state: State<'_, AppState>,
) -> Result<SceneWithRevision, String> {
    mutate_engine(&state.engine, |guard| {
        guard
            .document
            .duplicate_object(id, offset)
            .map_err(|e| e.to_string())?;
        guard.bump_scene();
        Ok(snapshot_with_rev(guard))
    })
}

#[tauri::command]
fn delete_object(id: u64, state: State<'_, AppState>) -> Result<SceneWithRevision, String> {
    mutate_engine(&state.engine, |guard| {
        guard
            .document
            .delete_object(id)
            .map_err(|e| e.to_string())?;
        guard.bump_scene();
        Ok(snapshot_with_rev(guard))
    })
}

#[tauri::command]
fn undo_scene(state: State<'_, AppState>) -> Result<SceneWithRevision, String> {
    mutate_engine(&state.engine, |guard| {
        guard.document.undo();
        guard.bump_scene();
        Ok(snapshot_with_rev(guard))
    })
}

#[tauri::command]
fn redo_scene(state: State<'_, AppState>) -> Result<SceneWithRevision, String> {
    mutate_engine(&state.engine, |guard| {
        guard.document.redo();
        guard.bump_scene();
        Ok(snapshot_with_rev(guard))
    })
}

#[derive(Debug, Serialize)]
struct MissionStateResponse {
    mission_revision: u32,
    mission: Option<MissionSpec>,
    filterscript_pwn: Option<String>,
    diagnostics: Vec<MissionDiagnostic>,
    play_session: Option<PlaySession>,
    last_playtest: Option<PlaytestReport>,
    mcp_socket_path: String,
}

fn build_mission_state(guard: &EngineState) -> MissionStateResponse {
    let (pwn, diagnostics) = match guard.mission {
        Some(ref spec) => (
            Some(generate_filterscript(spec, &guard.document)),
            validate_mission(spec, Some(&guard.document)),
        ),
        None => (None, Vec::new()),
    };
    MissionStateResponse {
        mission_revision: guard.mission_revision,
        mission: guard.mission.clone(),
        filterscript_pwn: pwn,
        diagnostics,
        play_session: guard.play_session.clone(),
        last_playtest: guard.last_playtest.clone(),
        mcp_socket_path: default_unix_socket_path().display().to_string(),
    }
}

#[tauri::command]
fn get_mission_state(state: State<'_, AppState>) -> Result<MissionStateResponse, String> {
    let guard = state.engine.lock().map_err(|e| e.to_string())?;
    Ok(build_mission_state(&guard))
}

#[tauri::command]
fn publish_mission(
    mut mission: MissionSpec,
    sync_entities: Option<bool>,
    replace_entities: Option<bool>,
    state: State<'_, AppState>,
) -> Result<MissionStateResponse, String> {
    mission.id = sanitize_mission_id(&mission.id);
    mutate_engine(&state.engine, |guard| {
        // Exit active Play Mode and restore pre-play document BEFORE syncing the new mission.
        guard.restore_play_snapshot();
        if sync_entities.unwrap_or(true) {
            let _ = sync_mission_entities_to_document(
                &mission,
                &mut guard.document,
                guard.game.as_deref(),
                replace_entities.unwrap_or(true),
            );
        }
        if let Some(ref env) = mission.environment {
            guard.environment.hour = env.hour;
            guard.environment.minute = env.minute;
            guard.environment.weather_a = env.weather;
        }
        guard.camera.target = [
            mission.start_position.x,
            mission.start_position.y,
            mission.start_position.z + 1.0,
        ];
        guard.camera.position = [
            mission.start_position.x - 16.0,
            mission.start_position.y - 16.0,
            mission.start_position.z + 9.0,
        ];
        guard.mission = Some(mission);
        guard.bump_mission();
        guard.bump_scene();
        guard.bump_camera();
        Ok(build_mission_state(guard))
    })
}

#[tauri::command]
fn get_scene_architecture(state: State<'_, AppState>) -> Result<SceneArchitecture, String> {
    let guard = state.engine.lock().map_err(|e| e.to_string())?;
    Ok(analyze_scene_architecture(
        &guard.document,
        guard.mission.as_ref(),
        guard.game.as_deref(),
    ))
}

#[tauri::command]
fn export_filterscript_code(state: State<'_, AppState>) -> Result<String, String> {
    let guard = state.engine.lock().map_err(|e| e.to_string())?;
    if let Some(ref spec) = guard.mission {
        Ok(generate_filterscript(spec, &guard.document))
    } else {
        Ok(export_pawn(&guard.document))
    }
}

#[tauri::command]
fn save_filterscript_file(path: String, state: State<'_, AppState>) -> Result<String, String> {
    let code = export_filterscript_code(state)?;
    let p = Path::new(&path);
    if let Some(parent) = p.parent()
        && !parent.as_os_str().is_empty()
    {
        fs::create_dir_all(parent).map_err(|e| e.to_string())?;
    }
    fs::write(p, &code).map_err(|e| e.to_string())?;
    Ok(path)
}

#[tauri::command]
fn play_start(
    auto_start_command: Option<bool>,
    state: State<'_, AppState>,
) -> Result<PlaySession, String> {
    mutate_engine(&state.engine, |guard| {
        guard.begin_play_snapshot();
        let mut session = PlaySession::start(
            guard.mission.as_ref(),
            &guard.document,
            guard.game.as_deref(),
        );
        if auto_start_command.unwrap_or(true)
            && let Some(ref m) = guard.mission
        {
            session.apply_input(
                PlayInput::Command {
                    text: m.normalized_command(),
                },
                Some(m),
                &mut guard.document,
                guard.game.as_deref(),
            );
        }
        let (cam_pos, cam_target) = session.follow_camera();
        guard.camera.position = cam_pos;
        guard.camera.target = cam_target;
        let out = session.clone();
        guard.play_session = Some(session);
        guard.bump_scene();
        guard.bump_camera();
        Ok(out)
    })
}

#[tauri::command]
fn play_stop(state: State<'_, AppState>) -> Result<(), String> {
    mutate_engine(&state.engine, |guard| {
        guard.restore_play_snapshot();
        guard.bump_scene();
        Ok(())
    })
}

#[tauri::command]
fn play_step(input: PlayInput, state: State<'_, AppState>) -> Result<PlaySession, String> {
    mutate_engine(&state.engine, |guard| {
        if guard.play_session.is_none() {
            guard.begin_play_snapshot();
            guard.play_session = Some(PlaySession::start(
                guard.mission.as_ref(),
                &guard.document,
                guard.game.as_deref(),
            ));
        }
        let mission = guard.mission.clone();
        let game = guard.game.clone();
        let session = guard.play_session.as_mut().expect("play_session present");
        session.apply_input(input, mission.as_ref(), &mut guard.document, game.as_deref());
        let (cam_pos, cam_target) = session.follow_camera();
        let out = session.clone();
        guard.camera.position = cam_pos;
        guard.camera.target = cam_target;
        guard.bump_scene();
        guard.bump_camera();
        Ok(out)
    })
}

#[allow(clippy::too_many_arguments)]
#[tauri::command]
async fn record_scene_video(
    mode: String,
    output_path: String,
    shot_id: Option<String>,
    width: Option<u32>,
    height: Option<u32>,
    fps: Option<u32>,
    burn_hud: Option<bool>,
    storyboard_path: Option<String>,
    state: State<'_, AppState>,
) -> Result<RecordResult, String> {
    let (snap, rec_mode) = {
        let guard = state.engine.lock().map_err(|e| e.to_string())?;
        let snap = RenderSnapshot::from_state(&guard);
        let rec_mode = match mode.as_str() {
            "shot" => {
                let shot = if let Some(ref sid) = shot_id {
                    guard
                        .mission
                        .as_ref()
                        .and_then(|m| m.shots.iter().find(|s| s.id == *sid))
                        .cloned()
                        .ok_or_else(|| format!("shot '{sid}' not found"))?
                } else {
                    guard
                        .mission
                        .as_ref()
                        .and_then(|m| m.shots.first())
                        .cloned()
                        .ok_or_else(|| "active mission has no camera shots".to_string())?
                };
                RecordMode::Shot { shot }
            }
            "replay" => {
                let frames = guard
                    .play_session
                    .as_ref()
                    .map(|p| p.replay_frames.clone())
                    .or_else(|| {
                        guard
                            .last_playtest
                            .as_ref()
                            .map(|r| r.final_state.replay_frames.clone())
                    })
                    .ok_or_else(|| "no replay frames recorded yet — play or run a playtest first".to_string())?;
                RecordMode::Replay {
                    frames,
                    player_skin: guard.mission.as_ref().map(|m| m.player_skin).unwrap_or(0),
                    mission_title: guard.mission.as_ref().map(|m| m.title.clone()),
                }
            }
            _ => RecordMode::Orbit {
                center: guard.camera.target,
                radius: 24.0,
                height: 10.0,
                duration_sec: 3.0,
                caption: guard
                    .mission
                    .as_ref()
                    .map(|m| m.title.clone())
                    .or_else(|| Some("Haumea Scene Showcase".into())),
            },
        };
        (snap, rec_mode)
    };

    let req = RecordRequest {
        mode: rec_mode,
        output_path,
        width: width.unwrap_or(640),
        height: height.unwrap_or(360),
        fps: fps.unwrap_or(12),
        burn_hud: burn_hud.unwrap_or(true),
        show_collision: false,
        storyboard_path,
        keep_frames_dir: None,
    };

    tauri::async_runtime::spawn_blocking(move || record_video(&snap, &req))
        .await
        .map_err(|e| e.to_string())?
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    let args: Vec<String> = env::args().collect();
    let (cfg_game, cfg_workspace) = read_workspace_cfg();
    let mut game_dir: Option<String> = env::var("HAUMEA_GAME_DIR").ok().or(cfg_game);
    let mut workspace_dir: Option<String> = cfg_workspace;
    let mut open_map: Option<String> = None;
    let mut agent_socket: Option<PathBuf> = None;
    let mut background = false;

    let mut i = 1;
    while i < args.len() {
        match args[i].as_str() {
            "--game" if i + 1 < args.len() => {
                game_dir = Some(args[i + 1].clone());
                i += 2;
            }
            "--workspace" if i + 1 < args.len() => {
                workspace_dir = Some(args[i + 1].clone());
                i += 2;
            }
            "--open" if i + 1 < args.len() => {
                open_map = Some(args[i + 1].clone());
                i += 2;
            }
            "--agent-socket" if i + 1 < args.len() => {
                agent_socket = Some(PathBuf::from(&args[i + 1]));
                i += 2;
            }
            "--background" | "--headless" => {
                background = true;
                i += 1;
            }
            "--pawn-roundtrip" if i + 2 < args.len() => {
                let source = read_text_lossy(Path::new(&args[i + 1])).expect("read input pawn");
                let parsed = parse_map_file(Path::new(&args[i + 1]), &source);
                fs::write(&args[i + 2], export_pawn(&parsed.document)).expect("write output pawn");
                return;
            }
            _ => i += 1,
        }
    }

    let mut initial = default_empty_state();
    initial.workspace_dir = workspace_dir.clone();
    if let Some(ref gd) = game_dir
        && let Ok(mut mount) = GameMount::open(gd)
    {
        if let Some(ref ws) = workspace_dir {
            mount.mount_workspace_models(Path::new(ws));
        }
        initial.game = Some(Arc::new(mount));
    }
    if let Some(ref mp) = open_map
        && let Ok(source) = read_text_lossy(Path::new(mp))
    {
        let mut parsed = parse_map_file(Path::new(mp), &source).document;
        parsed.set_path(Some(mp.clone()));
        parsed.mark_clean();
        initial.document = parsed;
    }

    let transport = if let (Ok(port_str), Ok(token)) = (
        env::var("HAUMEA_ENGINE_TCP_PORT"),
        env::var("HAUMEA_ENGINE_TOKEN"),
    ) && let Ok(port) = port_str.parse::<u16>()
    {
        TransportConfig::Tcp { port, token }
    } else {
        TransportConfig::Unix(agent_socket.unwrap_or_else(default_unix_socket_path))
    };

    let engine = Arc::new(Mutex::new(initial));

    // Background / headless worker mode (e.g. spawned by Namaka with --background --game ...)
    if background {
        let _ipc = start_ipc_server(Arc::clone(&engine), transport)
            .expect("failed to start Haumea Studio RS background IPC server");
        loop {
            std::thread::sleep(std::time::Duration::from_secs(60));
        }
    }

    let engine_for_setup = Arc::clone(&engine);

    tauri::Builder::default()
        .plugin(tauri_plugin_dialog::init())
        .manage(AppState {
            engine,
            _ipc: Mutex::new(None),
        })
        .setup(move |app| {
            let handle = app.handle().clone();
            if let Ok(mut guard) = engine_for_setup.lock() {
                guard.on_change = Some(Arc::new(move || {
                    let _ = handle.emit("haumea://scene-changed", ());
                }));
            }
            match start_ipc_server(Arc::clone(&engine_for_setup), transport) {
                Ok(ipc_handle) => {
                    if let Ok(mut slot) = app.state::<AppState>()._ipc.lock() {
                        *slot = Some(ipc_handle);
                    }
                }
                Err(err) => {
                    eprintln!("haumea-desktop: failed to start Namaka IPC server: {err}");
                }
            }
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![
            mount_game,
            get_game_summary,
            search_models,
            search_textures,
            list_interiors,
            list_anim_libraries,
            list_anims_in_library,
            get_posed_model_mesh,
            get_world_instances_near,
            get_camera,
            set_camera,
            get_environment,
            set_environment,
            get_view_settings,
            set_view_settings,
            capture_wgpu_preview,
            get_model_mesh_binary,
            get_model_multimaterial_mesh,
            get_model_texture_binary,
            get_texture_rgba,
            get_scene,
            check_map,
            new_map,
            set_map_format,
            import_pawn,
            import_pawn_file,
            export_pawn_code,
            save_pawn_file,
            add_object,
            add_element,
            update_element_properties,
            snap_element_to_ground,
            remove_world_building,
            restore_world_building,
            update_object_transform,
            set_object_material,
            clear_object_material,
            duplicate_object,
            delete_object,
            undo_scene,
            redo_scene,
            get_mission_state,
            publish_mission,
            get_scene_architecture,
            export_filterscript_code,
            save_filterscript_file,
            play_start,
            play_stop,
            play_step,
            record_scene_video,
        ])
        .run(tauri::generate_context!())
        .expect("error while running Haumea Studio RS");
}
