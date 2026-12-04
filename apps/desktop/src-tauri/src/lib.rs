use haumea_core::game::{GameMount, GameSummary, read_text_lossy};
use haumea_core::ide::ModelDef;
use haumea_core::ipl::IplInstance;
use haumea_core::mapcheck::{MapCheckReport, run_map_check};
use haumea_core::math::{RotationDegrees, Vec3};
use haumea_core::pawn::{PawnImportReport, export_pawn, parse_map_file, parse_pawn};
use haumea_core::rw::{encode_mesh_binary, encode_multimaterial_mesh_binary};
use haumea_core::scene::{
    MapDocument, MaterialOverride, PawnFormat, SceneSnapshot,
};
use haumea_ipc::protocol::default_unix_socket_path;
use haumea_ipc::{EngineState, IpcServerHandle, TransportConfig, start_ipc_server};
use serde::Serialize;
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
struct ImportPawnResponse {
    scene: SceneWithRevision,
    report: PawnImportReport,
}

fn snapshot_with_rev(guard: &EngineState) -> SceneWithRevision {
    SceneWithRevision {
        scene_revision: guard.scene_revision,
        scene: guard.document.snapshot(),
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
    let mount = tauri::async_runtime::spawn_blocking(move || {
        GameMount::open(&path).map_err(|e| e.to_string())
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
    limit: usize,
    state: State<'_, AppState>,
) -> Result<Vec<ModelDef>, String> {
    let guard = state.engine.lock().map_err(|e| e.to_string())?;
    let Some(game) = guard.game.as_deref() else {
        return Ok(Vec::new());
    };
    Ok(game
        .search_models(&query, limit.min(200))
        .into_iter()
        .cloned()
        .collect())
}

#[tauri::command]
fn get_world_instances_near(
    x: f64,
    y: f64,
    radius: f64,
    limit: usize,
    state: State<'_, AppState>,
) -> Result<Vec<IplInstance>, String> {
    let guard = state.engine.lock().map_err(|e| e.to_string())?;
    let Some(game) = guard.game.as_deref() else {
        return Ok(Vec::new());
    };
    let mut nearby: Vec<IplInstance> = game
        .world_instances_in_radius(x, y, radius)
        .into_iter()
        .map(|(_, inst)| inst)
        .filter(|inst| !game.is_lod_instance(inst))
        .cloned()
        .collect();
    nearby.sort_by(|a, b| {
        let da = (a.position.x - x).powi(2) + (a.position.y - y).powi(2);
        let db = (b.position.x - x).powi(2) + (b.position.y - y).powi(2);
        da.total_cmp(&db)
    });
    nearby.truncate(limit.min(500));
    Ok(nearby)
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
fn check_map(state: State<'_, AppState>) -> Result<MapCheckReport, String> {
    let guard = state.engine.lock().map_err(|e| e.to_string())?;
    Ok(run_map_check(&guard.document, guard.game.as_deref()))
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
    initial.workspace_dir = workspace_dir;
    if let Some(ref gd) = game_dir
        && let Ok(mount) = GameMount::open(gd)
    {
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
            get_world_instances_near,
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
            update_object_transform,
            set_object_material,
            duplicate_object,
            delete_object,
            undo_scene,
            redo_scene,
        ])
        .run(tauri::generate_context!())
        .expect("error while running Haumea Studio RS");
}
