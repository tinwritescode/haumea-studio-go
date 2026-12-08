use crate::col::{ColModel, RayHit, parse_col_archive};
use crate::ide::{ModelDef, ModelKind, parse_ide};
use crate::ifp::{AnimSummary, IfpAnimation, IfpError, IfpLibrary, parse_ifp};
use crate::img::{ImgArchive, ImgError};
use crate::ipl::{InteriorEntry, IplInstance, parse_binary_ipl, parse_ipl_enex, parse_text_ipl};
use crate::math::{Vec3, rw_quat_to_basis};
use crate::rw::{
    DecodedTexture, DffGeometry, DffModel, RwError, parse_dff, parse_txd, parse_txd_texture_names,
};
use crate::scene::RemovedBuilding;
use serde::{Deserialize, Serialize};
use std::collections::HashMap;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};
use thiserror::Error;

static NEXT_MOUNT_EPOCH: AtomicU64 = AtomicU64::new(1);

const WORLD_MIN: f64 = -20_000.0;
const WORLD_SPAN: f64 = 40_000.0;
const SECTOR_GRID: usize = 240;

#[derive(Debug, Error)]
pub enum GameError {
    #[error("I/O error: {0}")]
    Io(#[from] std::io::Error),
    #[error("not a valid GTA San Andreas directory (missing data/gta.dat): {0}")]
    InvalidGameDir(PathBuf),
    #[error("IMG archive error: {0}")]
    Img(#[from] ImgError),
    #[error("RenderWare parse error: {0}")]
    Rw(#[from] RwError),
    #[error("IFP animation parse error: {0}")]
    Ifp(#[from] IfpError),
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct GameSummary {
    pub game_dir: String,
    pub model_count: usize,
    pub world_instance_count: usize,
    pub img_archive_count: usize,
    pub col_count: usize,
    pub interior_count: usize,
    pub has_samp_assets: bool,
    #[serde(default)]
    pub custom_model_count: usize,
    #[serde(default)]
    pub anim_library_count: usize,
    #[serde(default)]
    pub mount_epoch: u64,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct TextureCatalogEntry {
    pub model: i32,
    pub txd: String,
    pub texture: String,
    pub samp: bool,
    pub custom: bool,
    pub tstudio_index: u32,
}

#[derive(Debug, Clone)]
pub struct WorldRayHit {
    pub hit: RayHit,
    pub world_index: usize,
    pub model_id: i32,
    pub model_name: String,
}

#[derive(Debug)]
pub struct GameMount {
    game_dir: PathBuf,
    models: HashMap<i32, ModelDef>,
    model_name_to_id: HashMap<String, i32>,
    txd_parents: HashMap<String, String>,
    world_instances: Vec<IplInstance>,
    sectors: HashMap<(usize, usize), Vec<usize>>,
    interiors: Vec<InteriorEntry>,
    collisions_by_name: HashMap<String, ColModel>,
    collisions_by_id: HashMap<i32, ColModel>,
    archives: Vec<ImgArchive>,
    loose_txd_paths: HashMap<String, PathBuf>,
    custom_dff_paths: HashMap<i32, PathBuf>,
    ped_ifp_path: Option<PathBuf>,
    anim_img: Option<ImgArchive>,
    anim_libraries: Vec<String>,
    has_samp_assets: bool,
    mount_epoch: u64,
}

impl GameMount {
    pub fn open(game_dir: impl AsRef<Path>) -> Result<Self, GameError> {
        let game_dir = game_dir.as_ref().to_path_buf();
        let gta_dat = resolve_case_insensitive(&game_dir, "data/gta.dat")
            .ok_or_else(|| GameError::InvalidGameDir(game_dir.clone()))?;

        let mut models = HashMap::new();
        let mut txd_parents = HashMap::new();
        let mut world_instances = Vec::new();
        let mut interiors = Vec::new();
        let mut archives = Vec::new();
        let mut collisions_by_name = HashMap::new();
        let mut collisions_by_id = HashMap::new();

        for rel in ["models/gta3.img", "models/gta_int.img"] {
            if let Some(p) = resolve_case_insensitive(&game_dir, rel)
                && let Ok(img) = ImgArchive::open(&p)
            {
                archives.push(img);
            }
        }

        let mut dat_paths = Vec::new();
        if let Some(def_dat) = resolve_case_insensitive(&game_dir, "data/default.dat") {
            dat_paths.push(def_dat);
        }
        dat_paths.push(gta_dat);

        let mut loaded_ipl_stems = Vec::new();

        for dat_path in dat_paths {
            let content = read_text_lossy(&dat_path)?;
            for raw_line in content.lines() {
                let line = raw_line.split('#').next().unwrap_or("").trim();
                if line.is_empty() {
                    continue;
                }
                let mut parts = line.split_whitespace();
                let Some(directive) = parts.next() else {
                    continue;
                };
                match directive.to_ascii_uppercase().as_str() {
                    "IDE" => {
                        if let Some(target) = parts.next()
                            && let Some(resolved) =
                                resolve_case_insensitive(&game_dir, &target.replace('\\', "/"))
                            && let Ok(text) = read_text_lossy(&resolved)
                        {
                            let ide = parse_ide(&text);
                            for m in ide.models {
                                models.insert(m.id, m);
                            }
                            for (child, parent) in ide.txd_parents {
                                txd_parents.insert(
                                    child.to_ascii_lowercase(),
                                    parent.to_ascii_lowercase(),
                                );
                            }
                        }
                    }
                    "IPL" => {
                        if let Some(target) = parts.next()
                            && let Some(resolved) =
                                resolve_case_insensitive(&game_dir, &target.replace('\\', "/"))
                            && let Ok(text) = read_text_lossy(&resolved)
                        {
                            if let Some(stem) = resolved.file_stem().and_then(|s| s.to_str()) {
                                loaded_ipl_stems.push(stem.to_ascii_lowercase());
                            }
                            world_instances.extend(parse_text_ipl(&text));
                            interiors.extend(parse_ipl_enex(&text, interiors.len()));
                        }
                    }
                    "COLFILE" => {
                        // COLFILE <level> <path>
                        let _level = parts.next();
                        if let Some(target) = parts.next()
                            && let Some(resolved) =
                                resolve_case_insensitive(&game_dir, &target.replace('\\', "/"))
                            && let Ok(bytes) = fs::read(&resolved)
                            && let Ok(cols) = parse_col_archive(&bytes)
                        {
                            insert_cols(cols, &mut collisions_by_name, &mut collisions_by_id);
                        }
                    }
                    "IMG" | "CDIMAGE" => {
                        if let Some(target) = parts.next()
                            && let Some(resolved) =
                                resolve_case_insensitive(&game_dir, &target.replace('\\', "/"))
                            && let Ok(img) = ImgArchive::open(&resolved)
                        {
                            archives.push(img);
                        }
                    }
                    _ => {}
                }
            }
        }

        // Load streamed binary IPLs (`*_streamN.ipl`) and `.col` entries from IMG archives
        for img in &archives {
            for entry in img.entries() {
                let lower = entry.name.to_ascii_lowercase();
                if lower.ends_with(".col") {
                    if let Ok(Some(bytes)) = img.get(&entry.name)
                        && let Ok(cols) = parse_col_archive(&bytes)
                    {
                        insert_cols(cols, &mut collisions_by_name, &mut collisions_by_id);
                    }
                } else if lower.ends_with(".ipl")
                    && lower.contains("_stream")
                    && let Ok(Some(bytes)) = img.get(&entry.name)
                    && let Ok(insts) = parse_binary_ipl(&bytes)
                {
                    world_instances.extend(insts);
                }
            }
        }

        // SA-MP assets (SAMP/SAMP.img, SAMP/SAMPCOL.img, SAMP/custom.img, SAMP/SAMP.ide, SAMP/SAMP.col, SAMP/SAMP.ipl)
        let mut has_samp_assets = false;
        let mut samp_archives = Vec::new();
        for samp_img_rel in ["SAMP/SAMP.img", "SAMP/SAMPCOL.img", "SAMP/custom.img"] {
            if let Some(samp_img_path) = resolve_case_insensitive(&game_dir, samp_img_rel)
                && let Ok(img) = ImgArchive::open(&samp_img_path)
            {
                for entry in img.entries() {
                    if entry.name.to_ascii_lowercase().ends_with(".col")
                        && let Ok(Some(bytes)) = img.get(&entry.name)
                        && let Ok(cols) = parse_col_archive(&bytes)
                    {
                        insert_cols(cols, &mut collisions_by_name, &mut collisions_by_id);
                    }
                }
                samp_archives.push(img);
                has_samp_assets = true;
            }
        }
        archives.extend(samp_archives);

        if let Some(samp_ide_path) = resolve_case_insensitive(&game_dir, "SAMP/SAMP.ide")
            && let Ok(text) = read_text_lossy(&samp_ide_path)
        {
            let ide = parse_ide(&text);
            for m in ide.models {
                models.insert(m.id, m);
            }
            has_samp_assets = true;
        }
        if let Some(samp_col_path) = resolve_case_insensitive(&game_dir, "SAMP/SAMP.col")
            && let Ok(bytes) = fs::read(&samp_col_path)
            && let Ok(cols) = parse_col_archive(&bytes)
        {
            insert_cols(cols, &mut collisions_by_name, &mut collisions_by_id);
            has_samp_assets = true;
        }
        if let Some(samp_ipl_path) = resolve_case_insensitive(&game_dir, "SAMP/SAMP.ipl")
            && let Ok(text) = read_text_lossy(&samp_ipl_path)
        {
            world_instances.extend(parse_text_ipl(&text));
        }

        // Index loose TXD dictionaries in SAMP/, models/txd/, and models/generic/ (vehicle.txd!)
        let mut loose_txd_paths = HashMap::new();
        for rel_dir in ["SAMP", "models/txd", "models/generic"] {
            if let Some(dir) = resolve_case_insensitive(&game_dir, rel_dir) {
                index_loose_txds_in_dir(&dir, &mut loose_txd_paths);
            }
        }

        // Index GTA SA animation libraries (`anim/ped.ifp` + `anim/anim.img`)
        let ped_ifp_path = resolve_case_insensitive(&game_dir, "anim/ped.ifp");
        let anim_img = resolve_case_insensitive(&game_dir, "anim/anim.img")
            .and_then(|p| ImgArchive::open(&p).ok());
        let mut anim_libraries = Vec::new();
        if ped_ifp_path.is_some() {
            anim_libraries.push("PED".to_string());
        }
        if let Some(ref aimg) = anim_img {
            for entry in aimg.entries() {
                if let Some(stem) = entry.name.strip_suffix(".ifp").or_else(|| {
                    entry
                        .name
                        .to_ascii_lowercase()
                        .ends_with(".ifp")
                        .then(|| &entry.name[..entry.name.len() - 4])
                }) {
                    let upper = stem.to_ascii_uppercase();
                    if !anim_libraries.iter().any(|l| l.eq_ignore_ascii_case(&upper)) {
                        anim_libraries.push(upper);
                    }
                }
            }
        }
        anim_libraries.sort();

        let mut model_name_to_id = HashMap::with_capacity(models.len());
        for m in models.values() {
            model_name_to_id.insert(m.model_name.to_ascii_lowercase(), m.id);
        }

        // Build 240x240 sector spatial index for fast neighborhood queries
        let mut sectors: HashMap<(usize, usize), Vec<usize>> = HashMap::new();
        for (idx, inst) in world_instances.iter().enumerate() {
            let cell = sector_coord(inst.position.x, inst.position.y);
            sectors.entry(cell).or_default().push(idx);
        }

        Ok(Self {
            game_dir,
            models,
            model_name_to_id,
            txd_parents,
            world_instances,
            sectors,
            interiors,
            collisions_by_name,
            collisions_by_id,
            archives,
            loose_txd_paths,
            custom_dff_paths: HashMap::new(),
            ped_ifp_path,
            anim_img,
            anim_libraries,
            has_samp_assets,
            mount_epoch: NEXT_MOUNT_EPOCH.fetch_add(1, Ordering::Relaxed),
        })
    }

    /// Mounts SA-MP 0.3.DL / open.mp custom models from a server workspace directory
    /// (`<workspace>/models/artconfig.txt`, `<workspace>/artconfig.txt`, and loose `.dff`/`.txd`
    /// assets inside `<workspace>/models/`).
    pub fn mount_workspace_models(&mut self, workspace_dir: &Path) -> usize {
        let models_dir = resolve_case_insensitive(workspace_dir, "models")
            .or_else(|| resolve_case_insensitive(workspace_dir, "Server/models"))
            .unwrap_or_else(|| workspace_dir.join("models"));
        if models_dir.is_dir() {
            index_loose_txds_in_dir(&models_dir, &mut self.loose_txd_paths);
        }

        let mut registered = 0usize;
        let mut registered_dffs: std::collections::HashSet<String> =
            std::collections::HashSet::new();

        // 1. Parse artconfig.txt if present
        for candidate in [
            models_dir.join("artconfig.txt"),
            workspace_dir.join("Server/artconfig.txt"),
            workspace_dir.join("artconfig.txt"),
        ] {
            if let Ok(text) = read_text_lossy(&candidate) {
                for line in text.lines() {
                    if let Some((model_id, dff_file, txd_file, is_char)) =
                        parse_artconfig_line(line)
                    {
                        let dff_path = resolve_case_insensitive(&models_dir, &dff_file)
                            .or_else(|| resolve_case_insensitive(workspace_dir, &dff_file));
                        let txd_path = resolve_case_insensitive(&models_dir, &txd_file)
                            .or_else(|| resolve_case_insensitive(workspace_dir, &txd_file));
                        if let Some(dp) = dff_path {
                            registered_dffs.insert(dff_file.to_ascii_lowercase());
                            self.register_custom_model(model_id, dp, txd_path, is_char);
                            registered += 1;
                        }
                    }
                }
            }
        }

        // 2. Discover remaining loose `.dff` files in `<workspace>/models/` so custom server
        //    models without artconfig.txt are still browsable and previewable.
        if let Ok(entries) = fs::read_dir(&models_dir) {
            let mut loose_dffs: Vec<PathBuf> = entries
                .flatten()
                .map(|e| e.path())
                .filter(|p| {
                    p.extension()
                        .and_then(|e| e.to_str())
                        .is_some_and(|e| e.eq_ignore_ascii_case("dff"))
                })
                .collect();
            loose_dffs.sort();

            let mut loose_txds: Vec<PathBuf> = fs::read_dir(&models_dir)
                .ok()
                .into_iter()
                .flatten()
                .flatten()
                .map(|e| e.path())
                .filter(|p| {
                    p.extension()
                        .and_then(|e| e.to_str())
                        .is_some_and(|e| e.eq_ignore_ascii_case("txd"))
                })
                .collect();
            loose_txds.sort();

            let mut next_auto_id = -10_000i32;
            for dff_path in loose_dffs {
                let Some(file_name) = dff_path.file_name().and_then(|s| s.to_str()) else {
                    continue;
                };
                if registered_dffs.contains(&file_name.to_ascii_lowercase()) {
                    continue;
                }
                while self.models.contains_key(&next_auto_id) {
                    next_auto_id -= 1;
                }
                let stem = dff_path
                    .file_stem()
                    .and_then(|s| s.to_str())
                    .unwrap_or("custom")
                    .to_ascii_lowercase();
                let prefix = stem.split('_').next().unwrap_or(&stem);
                let matched_txd = loose_txds
                    .iter()
                    .find(|t| {
                        t.file_stem()
                            .and_then(|s| s.to_str())
                            .is_some_and(|ts| ts.eq_ignore_ascii_case(&stem))
                    })
                    .or_else(|| {
                        loose_txds.iter().find(|t| {
                            t.file_stem()
                                .and_then(|s| s.to_str())
                                .is_some_and(|ts| ts.to_ascii_lowercase().starts_with(prefix))
                        })
                    })
                    .or_else(|| loose_txds.first())
                    .cloned();
                self.register_custom_model(next_auto_id, dff_path, matched_txd, false);
                next_auto_id -= 1;
                registered += 1;
            }
        }

        if registered > 0 {
            self.mount_epoch = NEXT_MOUNT_EPOCH.fetch_add(1, Ordering::Relaxed);
        }
        registered
    }

    pub fn register_custom_model(
        &mut self,
        model_id: i32,
        dff_path: PathBuf,
        txd_path: Option<PathBuf>,
        is_char: bool,
    ) {
        let model_name = dff_path
            .file_stem()
            .and_then(|s| s.to_str())
            .unwrap_or("custom")
            .to_string();
        let txd_name = txd_path
            .as_ref()
            .and_then(|p| p.file_stem())
            .and_then(|s| s.to_str())
            .unwrap_or(&model_name)
            .to_string();
        if let Some(ref tp) = txd_path {
            self.loose_txd_paths
                .insert(txd_name.to_ascii_lowercase(), tp.clone());
        }
        // Extract embedded COL3 from custom DFFs (DragonFF / Blender exports)
        if let Ok(bytes) = fs::read(&dff_path)
            && let Ok(dff) = parse_dff(&bytes)
            && let Some(mut col) = dff.embedded_col
        {
            col.model_id = model_id;
            if col.name.is_empty() {
                col.name = model_name.clone();
            }
            self.collisions_by_id.insert(model_id, col.clone());
            self.collisions_by_name
                .insert(model_name.to_ascii_lowercase(), col);
        }
        self.models.insert(
            model_id,
            ModelDef {
                id: model_id,
                model_name: model_name.clone(),
                txd_name,
                draw_distance: 300.0,
                flags: 0,
                kind: if is_char {
                    ModelKind::Ped
                } else {
                    ModelKind::Object
                },
            },
        );
        self.model_name_to_id
            .insert(model_name.to_ascii_lowercase(), model_id);
        self.custom_dff_paths.insert(model_id, dff_path);
    }

    pub fn game_dir(&self) -> &Path {
        &self.game_dir
    }

    /// Monotonic epoch bumped on every `GameMount::open` and `mount_workspace_models` call so
    /// downstream GPU/WebGL2 asset caches invalidate reliably even when `game_dir` is unchanged.
    pub fn mount_epoch(&self) -> u64 {
        self.mount_epoch
    }

    pub fn summary(&self) -> GameSummary {
        GameSummary {
            game_dir: self.game_dir.display().to_string(),
            model_count: self.models.len(),
            world_instance_count: self.world_instances.len(),
            img_archive_count: self.archives.len(),
            col_count: self.collisions_by_name.len().max(self.collisions_by_id.len()),
            interior_count: self.interiors.len(),
            has_samp_assets: self.has_samp_assets,
            custom_model_count: self.custom_dff_paths.len(),
            anim_library_count: self.anim_libraries.len(),
            mount_epoch: self.mount_epoch,
        }
    }

    pub fn anim_libraries(&self) -> &[String] {
        &self.anim_libraries
    }

    pub fn load_anim_library(&self, library: &str) -> Result<Option<IfpLibrary>, GameError> {
        let clean = library.trim();
        if clean.is_empty() {
            return Ok(None);
        }
        if clean.eq_ignore_ascii_case("ped")
            && let Some(ref path) = self.ped_ifp_path
        {
            let bytes = fs::read(path)?;
            return Ok(Some(parse_ifp(&bytes)?));
        }
        let target = format!("{}.ifp", clean.to_ascii_lowercase());
        if let Some(ref aimg) = self.anim_img
            && let Some(bytes) = aimg.get(&target)?
        {
            return Ok(Some(parse_ifp(&bytes)?));
        }
        Ok(None)
    }

    pub fn list_anims_in_library(&self, library: &str) -> Result<Vec<AnimSummary>, GameError> {
        let Some(lib) = self.load_anim_library(library)? else {
            return Ok(Vec::new());
        };
        let lib_upper = library.trim().to_ascii_uppercase();
        Ok(lib
            .animations
            .into_iter()
            .map(|a| AnimSummary {
                library: lib_upper.clone(),
                name: a.name,
                duration: a.duration,
                bone_count: a.bones.len(),
            })
            .collect())
    }

    pub fn load_animation(
        &self,
        library: &str,
        anim_name: &str,
    ) -> Result<Option<IfpAnimation>, GameError> {
        let Some(lib) = self.load_anim_library(library)? else {
            return Ok(None);
        };
        Ok(lib.find(anim_name).cloned())
    }

    /// Loads a model's geometry posed with an optional GTA SA `.ifp` animation at `time_sec`.
    /// Returns `(geometries, animation_duration)`.
    pub fn load_posed_model_mesh(
        &self,
        model_id: i32,
        anim_lib: Option<&str>,
        anim_name: Option<&str>,
        time_sec: f32,
        looped: bool,
    ) -> Result<Option<(Vec<DffGeometry>, f32)>, GameError> {
        let Some(dff) = self.load_model_mesh(model_id)? else {
            return Ok(None);
        };
        let anim = match (anim_lib, anim_name) {
            (Some(lib), Some(name)) if !lib.trim().is_empty() && !name.trim().is_empty() => {
                self.load_animation(lib, name)?
            }
            _ => None,
        };
        let duration = anim.as_ref().map(|a| a.duration).unwrap_or(0.0);
        let geoms = dff.posed_geometries(anim.as_ref(), time_sec, looped);
        Ok(Some((geoms, duration)))
    }

    pub fn get_model(&self, model_id: i32) -> Option<&ModelDef> {
        self.models.get(&model_id)
    }

    pub fn resolve_model_query(&self, query: &str) -> Option<&ModelDef> {
        if let Ok(id) = query.trim().parse::<i32>() {
            return self.models.get(&id);
        }
        let lower = query.trim().to_ascii_lowercase();
        let id = self.model_name_to_id.get(&lower)?;
        self.models.get(id)
    }

    pub fn get_collision(&self, model_id: i32) -> Option<&ColModel> {
        // GTA SA matches COL entries to IDE definitions by model name; the 16-bit model_id field
        // inside retail COL2/3 archives contains stale 3ds Max export IDs that frequently collide
        // with unrelated models. Always resolve by name first, falling back to ID only for
        // synthetic/custom archives where no IDE model name is registered.
        if let Some(def) = self.models.get(&model_id)
            && let Some(col) = self
                .collisions_by_name
                .get(&def.model_name.to_ascii_lowercase())
        {
            return Some(col);
        }
        self.collisions_by_id.get(&model_id)
    }

    pub fn search_models(&self, query: &str, limit: usize) -> Vec<&ModelDef> {
        self.search_models_filtered(query, None, limit)
    }

    /// Searches models optionally filtered by category (`"object"`, `"vehicle"`, `"ped"`, `"custom"`, `"samp"`).
    pub fn search_models_filtered(
        &self,
        query: &str,
        category: Option<&str>,
        limit: usize,
    ) -> Vec<&ModelDef> {
        let q = query.trim().to_ascii_lowercase();
        let cat = category.map(|c| c.trim().to_ascii_lowercase());
        let mut matched: Vec<&ModelDef> = self
            .models
            .values()
            .filter(|m| {
                let cat_ok = match cat.as_deref() {
                    None | Some("") | Some("all") => true,
                    Some("ped") | Some("skin") => matches!(m.kind, ModelKind::Ped),
                    Some("vehicle") | Some("car") => matches!(m.kind, ModelKind::Vehicle),
                    Some("custom") => m.id < 0,
                    Some("samp") => m.id >= 18631,
                    Some("object") => matches!(
                        m.kind,
                        ModelKind::Object
                            | ModelKind::TimedObject { .. }
                            | ModelKind::AnimatedObject { .. }
                    ),
                    _ => true,
                };
                cat_ok
                    && (q.is_empty()
                        || m.id.to_string().contains(&q)
                        || m.model_name.to_ascii_lowercase().contains(&q)
                        || m.txd_name.to_ascii_lowercase().contains(&q))
            })
            .collect();
        matched.sort_by_key(|m| m.id);
        matched.truncate(limit);
        matched
    }

    pub fn search_textures(&self, query: &str, limit: usize) -> Vec<TextureCatalogEntry> {
        let q = query.trim().to_ascii_lowercase();
        let mut seen_txds: HashMap<String, i32> = HashMap::new();
        let mut models_sorted: Vec<&ModelDef> = self.models.values().collect();
        models_sorted.sort_by_key(|m| m.id);
        for m in models_sorted {
            seen_txds
                .entry(m.txd_name.to_ascii_lowercase())
                .or_insert(m.id);
        }

        let mut results = Vec::new();
        let mut txd_list: Vec<(String, i32)> = seen_txds.into_iter().collect();
        txd_list.sort_by_key(|a| a.1);

        for (txd_lower, model_id) in txd_list {
            if results.len() >= limit {
                break;
            }
            let bytes = if let Some(loose_path) = self.loose_txd_paths.get(&txd_lower) {
                match fs::read(loose_path) {
                    Ok(b) => b,
                    Err(_) => continue,
                }
            } else {
                match self.read_archive_file(&format!("{txd_lower}.txd")) {
                    Ok(Some(b)) => b,
                    _ => continue,
                }
            };
            let Ok(tex_names) = parse_txd_texture_names(&bytes) else {
                continue;
            };
            for tex_name in tex_names {
                if q.is_empty()
                    || tex_name.to_ascii_lowercase().contains(&q)
                    || txd_lower.contains(&q)
                {
                    results.push(TextureCatalogEntry {
                        model: model_id,
                        txd: txd_lower.clone(),
                        texture: tex_name,
                        samp: model_id >= 18631,
                        custom: model_id < 0,
                        tstudio_index: 0,
                    });
                    if results.len() >= limit {
                        break;
                    }
                }
            }
        }
        results
    }

    pub fn interiors(&self) -> &[InteriorEntry] {
        &self.interiors
    }

    pub fn world_instances(&self) -> &[IplInstance] {
        &self.world_instances
    }

    /// Queries world IPL instances inside a 2D circle using the 240×240 sector grid.
    pub fn world_instances_in_radius(
        &self,
        x: f64,
        y: f64,
        radius: f64,
    ) -> Vec<(usize, &IplInstance)> {
        let (sx0, sy0) = sector_coord(x - radius, y - radius);
        let (sx1, sy1) = sector_coord(x + radius, y + radius);
        let r2 = radius * radius;
        let mut out = Vec::new();
        for sx in sx0..=sx1 {
            for sy in sy0..=sy1 {
                if let Some(indices) = self.sectors.get(&(sx, sy)) {
                    for &idx in indices {
                        let inst = &self.world_instances[idx];
                        let dx = inst.position.x - x;
                        let dy = inst.position.y - y;
                        if dx * dx + dy * dy <= r2 {
                            out.push((idx, inst));
                        }
                    }
                }
            }
        }
        out
    }

    /// Returns true if an IPL world instance is a distant LOD mesh (checking both text IPL name
    /// and IDE model name so binary IPLs with empty `model_name` are also detected).
    pub fn is_lod_instance(&self, inst: &IplInstance) -> bool {
        if inst
            .model_name
            .as_bytes()
            .get(..3)
            .is_some_and(|b| b.eq_ignore_ascii_case(b"lod"))
        {
            return true;
        }
        self.models.get(&inst.model_id).is_some_and(|def| {
            def.model_name
                .as_bytes()
                .get(..3)
                .is_some_and(|b| b.eq_ignore_ascii_case(b"lod"))
        })
    }

    /// Raycasts a world-space segment `(start -> end)` against native GTA world COL geometry.
    pub fn raycast_world(&self, start: Vec3, end: Vec3) -> Option<WorldRayHit> {
        self.raycast_world_filtered(start, end, &[], None)
    }

    /// Raycasts against native GTA world COL geometry while respecting `RemoveBuildingForPlayer`
    /// removals and optional interior filtering.
    pub fn raycast_world_filtered(
        &self,
        start: Vec3,
        end: Vec3,
        removals: &[RemovedBuilding],
        interior: Option<i32>,
    ) -> Option<WorldRayHit> {
        let delta = Vec3::new(end.x - start.x, end.y - start.y, end.z - start.z);
        let dist = (delta.x * delta.x + delta.y * delta.y + delta.z * delta.z).sqrt();
        if dist < 1e-6 {
            return None;
        }
        let dir = Vec3::new(delta.x / dist, delta.y / dist, delta.z / dist);
        let mid_x = (start.x + end.x) * 0.5;
        let mid_y = (start.y + end.y) * 0.5;
        let query_r = dist * 0.5 + 120.0;

        let mut best: Option<WorldRayHit> = None;
        let mut best_t = dist;

        for (idx, inst) in self.world_instances_in_radius(mid_x, mid_y, query_r) {
            if self.is_lod_instance(inst) {
                continue;
            }
            if let Some(target_int) = interior
                && inst.interior != target_int
            {
                continue;
            }
            if is_world_instance_removed(inst, removals) {
                continue;
            }
            let Some(col) = self.get_collision(inst.model_id) else {
                continue;
            };
            // Respect GTA SA's IPL heading-only quaternion quirk (`ipl_quat_to_world_quat`)
            let wq = crate::math::ipl_quat_to_world_quat(inst.rotation);
            let basis = rw_quat_to_basis(crate::math::RwQuat::new(-wq[0], -wq[1], -wq[2], wq[3]));
            let rel = Vec3::new(
                start.x - inst.position.x,
                start.y - inst.position.y,
                start.z - inst.position.z,
            );
            let local_origin = basis.world_to_local(rel);
            let local_dir = basis.world_to_local(dir);
            if let Some(local_hit) = col.raycast_local(local_origin, local_dir, best_t) {
                best_t = local_hit.t;
                let world_point = Vec3::new(
                    start.x + dir.x * local_hit.t,
                    start.y + dir.y * local_hit.t,
                    start.z + dir.z * local_hit.t,
                );
                let world_normal = basis.local_to_world(local_hit.normal);
                best = Some(WorldRayHit {
                    hit: RayHit {
                        t: local_hit.t,
                        point: world_point,
                        normal: world_normal,
                    },
                    world_index: idx,
                    model_id: inst.model_id,
                    model_name: if inst.model_name.is_empty() {
                        self.get_model(inst.model_id)
                            .map(|m| m.model_name.clone())
                            .unwrap_or_default()
                    } else {
                        inst.model_name.clone()
                    },
                });
            }
        }

        best
    }

    /// Probes downward from near `ref_z` first (so overhangs/balconies above the object do not
    /// shadow the real floor), falling back to a wide vertical sweep when above terrain.
    pub fn ground_z_at(&self, x: f64, y: f64, ref_z: f64) -> Option<(f64, Vec3)> {
        self.ground_z_at_filtered(x, y, ref_z, &[])
    }

    pub fn ground_z_at_filtered(
        &self,
        x: f64,
        y: f64,
        ref_z: f64,
        removals: &[RemovedBuilding],
    ) -> Option<(f64, Vec3)> {
        self.ground_z_at_filtered_in_interior(x, y, ref_z, removals, None)
    }

    pub fn ground_z_at_filtered_in_interior(
        &self,
        x: f64,
        y: f64,
        ref_z: f64,
        removals: &[RemovedBuilding],
        interior_filter: Option<i32>,
    ) -> Option<(f64, Vec3)> {
        let local_top = Vec3::new(x, y, ref_z + 1.5);
        let local_bottom = Vec3::new(x, y, ref_z - 25.0);
        if let Some(hit) =
            self.raycast_world_filtered(local_top, local_bottom, removals, interior_filter)
        {
            return Some((hit.hit.point.z, hit.hit.normal));
        }
        let top = Vec3::new(x, y, ref_z + 50.0);
        let bottom = Vec3::new(x, y, ref_z - 200.0);
        self.raycast_world_filtered(top, bottom, removals, interior_filter)
            .map(|w| (w.hit.point.z, w.hit.normal))
    }

    fn read_archive_file(&self, filename: &str) -> Result<Option<Vec<u8>>, GameError> {
        for img in self.archives.iter().rev() {
            if let Some(data) = img.get(filename)? {
                return Ok(Some(data));
            }
        }
        Ok(None)
    }

    pub fn load_model_mesh(&self, model_id: i32) -> Result<Option<DffModel>, GameError> {
        if let Some(dff_path) = self.custom_dff_paths.get(&model_id) {
            let bytes = fs::read(dff_path)?;
            return Ok(Some(parse_dff(&bytes)?));
        }
        let Some(def) = self.models.get(&model_id) else {
            return Ok(None);
        };
        let dff_name = format!("{}.dff", def.model_name);
        let Some(bytes) = self.read_archive_file(&dff_name)? else {
            return Ok(None);
        };
        Ok(Some(parse_dff(&bytes)?))
    }

    pub fn load_texture(
        &self,
        txd_name: &str,
        texture_name: &str,
    ) -> Result<Option<DecodedTexture>, GameError> {
        let mut current = txd_name.trim().to_ascii_lowercase();
        let mut hops = 0;
        while hops < 8 {
            hops += 1;
            if let Some(loose_path) = self.loose_txd_paths.get(&current)
                && let Ok(bytes) = fs::read(loose_path)
                && let Ok(txd) = parse_txd(&bytes)
                && let Some(tex) = txd.find(texture_name)
            {
                return Ok(Some(tex.clone()));
            }
            let file_name = format!("{current}.txd");
            if let Some(bytes) = self.read_archive_file(&file_name)?
                && let Ok(txd) = parse_txd(&bytes)
                && let Some(tex) = txd.find(texture_name)
            {
                return Ok(Some(tex.clone()));
            }
            if let Some(parent) = self.txd_parents.get(&current) {
                current = parent.clone();
            } else {
                break;
            }
        }
        // Fallback to GTA SA generic shared TXDs (e.g. `models/generic/vehicle.txd` for tires/lights)
        for shared in ["vehicle", "generic"] {
            if let Some(loose_path) = self.loose_txd_paths.get(shared)
                && let Ok(bytes) = fs::read(loose_path)
                && let Ok(txd) = parse_txd(&bytes)
                && let Some(tex) = txd.find(texture_name)
            {
                return Ok(Some(tex.clone()));
            }
        }
        Ok(None)
    }
}

/// Returns true if a native GTA world IPL instance is removed by any `RemoveBuildingForPlayer` entry.
pub fn is_world_instance_removed(inst: &IplInstance, removals: &[RemovedBuilding]) -> bool {
    removals.iter().any(|r| {
        if r.model_id != -1 && r.model_id != inst.model_id {
            return false;
        }
        let dx = inst.position.x - r.position.x;
        let dy = inst.position.y - r.position.y;
        let dz = inst.position.z - r.position.z;
        let rad = f64::from(r.radius.max(0.0));
        dx * dx + dy * dy + dz * dz <= rad * rad
    })
}

fn index_loose_txds_in_dir(dir: &Path, out: &mut HashMap<String, PathBuf>) {
    let Ok(entries) = fs::read_dir(dir) else {
        return;
    };
    for entry in entries.flatten() {
        let path = entry.path();
        if path
            .extension()
            .and_then(|e| e.to_str())
            .is_some_and(|e| e.eq_ignore_ascii_case("txd"))
            && let Some(stem) = path.file_stem().and_then(|s| s.to_str())
        {
            out.insert(stem.to_ascii_lowercase(), path);
        }
    }
}

fn parse_artconfig_line(raw: &str) -> Option<(i32, String, String, bool)> {
    let line = raw.split("//").next()?.trim();
    if line.is_empty() || line.starts_with('#') {
        return None;
    }
    let open = line.find('(')?;
    let close = line.rfind(')')?;
    if close <= open {
        return None;
    }
    let fn_name = line[..open].trim();
    let args: Vec<&str> = line[open + 1..close].split(',').map(str::trim).collect();
    match fn_name {
        "AddSimpleModel" | "AddSimpleModelTimed" if args.len() >= 5 => {
            let new_id = args[2].parse::<i32>().ok()?;
            let dff = args[3].trim_matches('"').to_string();
            let txd = args[4].trim_matches('"').to_string();
            Some((new_id, dff, txd, false))
        }
        "AddCharModel" if args.len() >= 4 => {
            let new_id = args[1].parse::<i32>().ok()?;
            let dff = args[2].trim_matches('"').to_string();
            let txd = args[3].trim_matches('"').to_string();
            Some((new_id, dff, txd, true))
        }
        _ => None,
    }
}

fn insert_cols(
    cols: Vec<ColModel>,
    by_name: &mut HashMap<String, ColModel>,
    by_id: &mut HashMap<i32, ColModel>,
) {
    for col in cols {
        if col.model_id > 0 {
            by_id.insert(col.model_id, col.clone());
        }
        if !col.name.is_empty() {
            by_name.insert(col.name.to_ascii_lowercase(), col);
        }
    }
}

fn sector_coord(x: f64, y: f64) -> (usize, usize) {
    let norm = |v: f64| -> usize {
        let f = ((v - WORLD_MIN) / WORLD_SPAN).clamp(0.0, 0.999_999);
        (f * SECTOR_GRID as f64) as usize
    };
    (norm(x), norm(y))
}

/// Reads a text file as UTF-8, falling back to Windows-1252/Latin-1 decoding for legacy GTA SA
/// `.dat`/`.ide`/`.ipl` and SA-MP `.pwn` files containing non-UTF-8 bytes.
pub fn read_text_lossy(path: &Path) -> std::io::Result<String> {
    let bytes = fs::read(path)?;
    match String::from_utf8(bytes) {
        Ok(s) => Ok(s),
        Err(err) => Ok(err.into_bytes().into_iter().map(cp1252_to_char).collect()),
    }
}

fn cp1252_to_char(b: u8) -> char {
    match b {
        0x80 => '\u{20AC}',
        0x82 => '\u{201A}',
        0x83 => '\u{0192}',
        0x84 => '\u{201E}',
        0x85 => '\u{2026}',
        0x86 => '\u{2020}',
        0x87 => '\u{2021}',
        0x88 => '\u{02C6}',
        0x89 => '\u{2030}',
        0x8A => '\u{0160}',
        0x8B => '\u{2039}',
        0x8C => '\u{0152}',
        0x8E => '\u{017D}',
        0x91 => '\u{2018}',
        0x92 => '\u{2019}',
        0x93 => '\u{201C}',
        0x94 => '\u{201D}',
        0x95 => '\u{2022}',
        0x96 => '\u{2013}',
        0x97 => '\u{2014}',
        0x98 => '\u{02DC}',
        0x99 => '\u{2122}',
        0x9A => '\u{0161}',
        0x9B => '\u{203A}',
        0x9C => '\u{0153}',
        0x9E => '\u{017E}',
        0x9F => '\u{0178}',
        other => char::from(other),
    }
}

fn resolve_case_insensitive(root: &Path, rel: &str) -> Option<PathBuf> {
    let direct = root.join(rel);
    if direct.exists() {
        return Some(direct);
    }
    let mut cur = root.to_path_buf();
    for segment in rel.split('/').filter(|s| !s.is_empty()) {
        let next = cur.join(segment);
        if next.exists() {
            cur = next;
            continue;
        }
        let entries = fs::read_dir(&cur).ok()?;
        let found = entries.flatten().find(|e| {
            e.file_name()
                .to_string_lossy()
                .eq_ignore_ascii_case(segment)
        })?;
        cur = found.path();
    }
    Some(cur)
}
