use crate::game::GameMount;
use crate::mapcheck::{SupportScope, snap_z_for_element};
use crate::math::{RotationDegrees, Vec3};
use crate::scene::{ElementKind, MapDocument, MaterialOverride, PawnFormat};
use serde::{Deserialize, Serialize};
use std::collections::{BTreeMap, BTreeSet};

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum FilterscriptRuntime {
    #[default]
    OpenMp,
    Samp,
}

impl FilterscriptRuntime {
    pub fn include_name(self) -> &'static str {
        match self {
            Self::OpenMp => "open.mp",
            Self::Samp => "a_samp",
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum DialogStyle {
    #[default]
    Msgbox,
    Input,
    List,
    Password,
}

impl DialogStyle {
    pub fn pawn_constant(self) -> &'static str {
        match self {
            Self::Msgbox => "DIALOG_STYLE_MSGBOX",
            Self::Input => "DIALOG_STYLE_INPUT",
            Self::List => "DIALOG_STYLE_LIST",
            Self::Password => "DIALOG_STYLE_PASSWORD",
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum CameraEasing {
    Linear,
    #[default]
    Smoothstep,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "mode", rename_all = "snake_case")]
pub enum CameraFollow {
    Player {
        #[serde(default = "default_follow_distance")]
        distance: i32,
        #[serde(default = "default_follow_height")]
        height: i32,
    },
    Entity {
        entity_key: String,
    },
}

fn default_follow_distance() -> i32 {
    6
}

fn default_follow_height() -> i32 {
    3
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct CameraKeyframe {
    pub time_sec: f64,
    pub position: [f64; 3],
    pub target: [f64; 3],
    #[serde(default = "default_fov")]
    pub fov: f64,
    #[serde(default)]
    pub follow: Option<CameraFollow>,
    #[serde(default)]
    pub easing: CameraEasing,
    #[serde(default)]
    pub caption: Option<String>,
}

fn default_fov() -> f64 {
    60.0
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct CameraShot {
    pub id: String,
    pub name: String,
    #[serde(default = "default_fps")]
    pub fps: u32,
    #[serde(default)]
    pub keyframes: Vec<CameraKeyframe>,
}

fn default_fps() -> u32 {
    24
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct MissionEnvironment {
    #[serde(default = "default_hour")]
    pub hour: u8,
    #[serde(default)]
    pub minute: u8,
    #[serde(default)]
    pub weather: u8,
}

fn default_hour() -> u8 {
    12
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct SceneZone {
    pub id: String,
    pub name: String,
    #[serde(default = "default_zone_role")]
    pub role: String,
    pub center: Vec3,
    #[serde(default = "default_zone_radius")]
    pub radius: f64,
    #[serde(default)]
    pub group: Option<String>,
    #[serde(default)]
    pub description: String,
}

fn default_zone_role() -> String {
    "area".into()
}

fn default_zone_radius() -> f64 {
    25.0
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct MissionEntitySpec {
    pub key: String,
    #[serde(default)]
    pub kind: ElementKind,
    pub model_id: i32,
    pub position: Vec3,
    #[serde(default)]
    pub rotation: RotationDegrees,
    #[serde(default = "default_stream_dist")]
    pub draw_distance: f32,
    #[serde(default = "default_stream_dist")]
    pub stream_distance: f32,
    #[serde(default = "default_world")]
    pub world_id: i32,
    #[serde(default = "default_world")]
    pub interior_id: i32,
    #[serde(default)]
    pub label: Option<String>,
    #[serde(default)]
    pub group: Option<String>,
    #[serde(default)]
    pub zone: Option<String>,
    #[serde(default = "default_true")]
    pub snap_to_ground: bool,
    #[serde(default)]
    pub materials: Vec<MaterialOverride>,
    #[serde(default)]
    pub extra: BTreeMap<String, String>,
}

fn default_stream_dist() -> f32 {
    300.0
}

fn default_world() -> i32 {
    -1
}

fn default_true() -> bool {
    true
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "snake_case")]
pub enum StageTrigger {
    EnterCheckpoint {
        position: Vec3,
        #[serde(default = "default_cp_radius")]
        radius: f32,
        #[serde(default)]
        race: bool,
    },
    Pickup {
        #[serde(default)]
        entity_key: Option<String>,
        #[serde(default)]
        position: Option<Vec3>,
        #[serde(default = "default_pickup_radius")]
        radius: f32,
    },
    InteractActor {
        entity_key: String,
        #[serde(default = "default_interact_radius")]
        radius: f32,
        #[serde(default = "default_interact_prompt")]
        prompt: String,
    },
    EnterVehicle {
        #[serde(default)]
        entity_key: Option<String>,
        #[serde(default)]
        model_id: Option<i32>,
    },
    Command {
        command: String,
    },
    DialogChoice {
        dialog_id: i32,
        #[serde(default = "default_button1")]
        expected_button: u8,
        #[serde(default)]
        listitem: Option<i32>,
    },
    Timer {
        seconds: f32,
    },
}

fn default_cp_radius() -> f32 {
    3.5
}

fn default_pickup_radius() -> f32 {
    2.2
}

fn default_interact_radius() -> f32 {
    3.5
}

fn default_interact_prompt() -> String {
    "Press F/E to talk".into()
}

fn default_button1() -> u8 {
    1
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "snake_case")]
pub enum MissionAction {
    SendMessage {
        #[serde(default = "default_msg_color")]
        color: String,
        text: String,
    },
    GameText {
        text: String,
        #[serde(default = "default_gametext_ms")]
        duration_ms: u32,
        #[serde(default = "default_gametext_style")]
        style: u8,
    },
    ShowDialog {
        dialog_id: i32,
        #[serde(default)]
        style: DialogStyle,
        title: String,
        body: String,
        #[serde(default = "default_btn_ok")]
        button1: String,
        #[serde(default)]
        button2: String,
    },
    SetCheckpoint {
        position: Vec3,
        #[serde(default = "default_cp_radius")]
        radius: f32,
    },
    DisableCheckpoint,
    PlayActorAnim {
        entity_key: String,
        library: String,
        name: String,
        #[serde(default = "default_true")]
        looped: bool,
    },
    MoveObject {
        entity_key: String,
        position: Vec3,
        #[serde(default)]
        rotation: Option<RotationDegrees>,
        #[serde(default = "default_move_speed")]
        speed: f32,
    },
    SetWeatherTime {
        hour: u8,
        #[serde(default)]
        weather: u8,
    },
    GiveReward {
        #[serde(default)]
        money: i32,
        #[serde(default)]
        score: i32,
        #[serde(default)]
        message: Option<String>,
    },
    SetCamera {
        position: Vec3,
        target: Vec3,
    },
    RestoreCamera,
    CompleteMission {
        #[serde(default)]
        summary: Option<String>,
    },
    FailMission {
        reason: String,
    },
}

fn default_msg_color() -> String {
    "0x33CCFFAA".into()
}

fn default_gametext_ms() -> u32 {
    3500
}

fn default_gametext_style() -> u8 {
    4
}

fn default_btn_ok() -> String {
    "OK".into()
}

fn default_move_speed() -> f32 {
    2.5
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct MissionStage {
    pub id: String,
    pub title: String,
    pub objective: String,
    #[serde(default)]
    pub zone: Option<String>,
    pub trigger: StageTrigger,
    #[serde(default)]
    pub on_enter: Vec<MissionAction>,
    #[serde(default)]
    pub on_complete: Vec<MissionAction>,
    #[serde(default)]
    pub next_stage: Option<String>,
    /// Optional branch map keyed by dialog listitem index (as string, e.g. `"0"`, `"1"`) or `"cancel"`.
    #[serde(default)]
    pub branches: BTreeMap<String, String>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct MissionSpec {
    pub id: String,
    pub title: String,
    #[serde(default)]
    pub description: String,
    #[serde(default = "default_author")]
    pub author: String,
    #[serde(default = "default_command")]
    pub command: String,
    #[serde(default = "default_format")]
    pub format: PawnFormat,
    #[serde(default)]
    pub target_runtime: FilterscriptRuntime,
    pub start_position: Vec3,
    #[serde(default)]
    pub start_heading: f64,
    #[serde(default = "default_player_skin")]
    pub player_skin: i32,
    #[serde(default)]
    pub environment: Option<MissionEnvironment>,
    #[serde(default)]
    pub zones: Vec<SceneZone>,
    #[serde(default)]
    pub entities: Vec<MissionEntitySpec>,
    #[serde(default)]
    pub stages: Vec<MissionStage>,
    #[serde(default)]
    pub shots: Vec<CameraShot>,
    #[serde(default)]
    pub custom_pawn_hooks: BTreeMap<String, String>,
    #[serde(default)]
    pub tags: Vec<String>,
}

fn default_author() -> String {
    "Haumea AI Studio".into()
}

fn default_command() -> String {
    "/startmission".into()
}

fn default_format() -> PawnFormat {
    PawnFormat::Streamer
}

fn default_player_skin() -> i32 {
    0
}

impl MissionSpec {
    pub fn normalized_command(&self) -> String {
        let trimmed = self.command.trim();
        if trimmed.is_empty() {
            "/startmission".into()
        } else if trimmed.starts_with('/') {
            trimmed.to_string()
        } else {
            format!("/{trimmed}")
        }
    }

    pub fn stage_by_id(&self, id: &str) -> Option<&MissionStage> {
        self.stages.iter().find(|s| s.id == id)
    }

    pub fn stage_index(&self, id: &str) -> Option<usize> {
        self.stages.iter().position(|s| s.id == id)
    }

    pub fn entity_by_key(&self, key: &str) -> Option<&MissionEntitySpec> {
        self.entities.iter().find(|e| e.key == key)
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum DiagnosticSeverity {
    Error,
    Warning,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct MissionDiagnostic {
    pub severity: DiagnosticSeverity,
    pub code: String,
    pub message: String,
    #[serde(default)]
    pub stage_id: Option<String>,
    #[serde(default)]
    pub entity_key: Option<String>,
}

pub fn sanitize_mission_id(raw: &str) -> String {
    let cleaned: String = raw
        .trim()
        .chars()
        .map(|c| {
            if c.is_ascii_alphanumeric() || c == '_' || c == '-' {
                c.to_ascii_lowercase()
            } else {
                '_'
            }
        })
        .collect();
    let trimmed = cleaned.trim_matches('_');
    if trimmed.is_empty() {
        "mission".into()
    } else {
        trimmed.to_string()
    }
}

/// Validates mission structure, entity references, stage transitions, and camera shots.
pub fn validate_mission(spec: &MissionSpec, doc: Option<&MapDocument>) -> Vec<MissionDiagnostic> {
    let mut diags = Vec::new();

    if spec.id.trim().is_empty() {
        diags.push(MissionDiagnostic {
            severity: DiagnosticSeverity::Error,
            code: "empty_id".into(),
            message: "Mission id must not be empty.".into(),
            stage_id: None,
            entity_key: None,
        });
    }
    if spec.title.trim().is_empty() {
        diags.push(MissionDiagnostic {
            severity: DiagnosticSeverity::Error,
            code: "empty_title".into(),
            message: "Mission title must not be empty.".into(),
            stage_id: None,
            entity_key: None,
        });
    }
    if spec.stages.is_empty() {
        diags.push(MissionDiagnostic {
            severity: DiagnosticSeverity::Error,
            code: "no_stages".into(),
            message: "Mission must define at least one stage.".into(),
            stage_id: None,
            entity_key: None,
        });
    }

    let mut entity_keys = BTreeSet::new();
    for ent in &spec.entities {
        if ent.key.trim().is_empty() {
            diags.push(MissionDiagnostic {
                severity: DiagnosticSeverity::Error,
                code: "empty_entity_key".into(),
                message: "Mission entity key must not be empty.".into(),
                stage_id: None,
                entity_key: None,
            });
        } else if !entity_keys.insert(ent.key.clone()) {
            diags.push(MissionDiagnostic {
                severity: DiagnosticSeverity::Error,
                code: "duplicate_entity_key".into(),
                message: format!("Duplicate entity key '{}'.", ent.key),
                stage_id: None,
                entity_key: Some(ent.key.clone()),
            });
        }
    }
    if let Some(d) = doc {
        for obj in d.objects() {
            if let Some(k) = obj.extra.get("mission_key") {
                entity_keys.insert(k.clone());
            }
        }
    }

    let mut stage_ids = BTreeSet::new();
    for st in &spec.stages {
        if !stage_ids.insert(st.id.clone()) {
            diags.push(MissionDiagnostic {
                severity: DiagnosticSeverity::Error,
                code: "duplicate_stage_id".into(),
                message: format!("Duplicate stage id '{}'.", st.id),
                stage_id: Some(st.id.clone()),
                entity_key: None,
            });
        }
    }

    let zone_ids: BTreeSet<&str> = spec.zones.iter().map(|z| z.id.as_str()).collect();

    for st in &spec.stages {
        if let Some(ref z) = st.zone
            && !zone_ids.is_empty()
            && !zone_ids.contains(z.as_str())
        {
            diags.push(MissionDiagnostic {
                severity: DiagnosticSeverity::Warning,
                code: "unknown_zone".into(),
                message: format!("Stage '{}' references undefined zone '{z}'.", st.id),
                stage_id: Some(st.id.clone()),
                entity_key: None,
            });
        }
        if let Some(ref next) = st.next_stage
            && !stage_ids.contains(next)
        {
            diags.push(MissionDiagnostic {
                severity: DiagnosticSeverity::Error,
                code: "broken_next_stage".into(),
                message: format!("Stage '{}' points to missing next_stage '{next}'.", st.id),
                stage_id: Some(st.id.clone()),
                entity_key: None,
            });
        }
        for (branch_key, target) in &st.branches {
            if !stage_ids.contains(target) {
                diags.push(MissionDiagnostic {
                    severity: DiagnosticSeverity::Error,
                    code: "broken_branch".into(),
                    message: format!(
                        "Stage '{}' branch '{branch_key}' points to missing stage '{target}'.",
                        st.id
                    ),
                    stage_id: Some(st.id.clone()),
                    entity_key: None,
                });
            }
        }

        // Check entity references in trigger & actions
        match &st.trigger {
            StageTrigger::InteractActor { entity_key, .. } => {
                if !entity_keys.contains(entity_key) {
                    diags.push(MissionDiagnostic {
                        severity: DiagnosticSeverity::Error,
                        code: "missing_entity_ref".into(),
                        message: format!(
                            "Stage '{}' interact_actor references missing entity '{entity_key}'.",
                            st.id
                        ),
                        stage_id: Some(st.id.clone()),
                        entity_key: Some(entity_key.clone()),
                    });
                }
            }
            StageTrigger::Pickup {
                entity_key: Some(k),
                ..
            }
            | StageTrigger::EnterVehicle {
                entity_key: Some(k),
                ..
            } => {
                if !entity_keys.contains(k) {
                    diags.push(MissionDiagnostic {
                        severity: DiagnosticSeverity::Error,
                        code: "missing_entity_ref".into(),
                        message: format!("Stage '{}' trigger references missing entity '{k}'.", st.id),
                        stage_id: Some(st.id.clone()),
                        entity_key: Some(k.clone()),
                    });
                }
            }
            StageTrigger::Timer { seconds } if *seconds <= 0.0 => {
                diags.push(MissionDiagnostic {
                    severity: DiagnosticSeverity::Warning,
                    code: "non_positive_timer".into(),
                    message: format!("Stage '{}' timer seconds ({seconds}) should be > 0.", st.id),
                    stage_id: Some(st.id.clone()),
                    entity_key: None,
                });
            }
            _ => {}
        }

        for act in st.on_enter.iter().chain(st.on_complete.iter()) {
            if let MissionAction::PlayActorAnim { entity_key, .. }
            | MissionAction::MoveObject { entity_key, .. } = act
                && !entity_keys.contains(entity_key)
            {
                diags.push(MissionDiagnostic {
                    severity: DiagnosticSeverity::Error,
                    code: "missing_entity_ref".into(),
                    message: format!(
                        "Stage '{}' action references missing entity '{entity_key}'.",
                        st.id
                    ),
                    stage_id: Some(st.id.clone()),
                    entity_key: Some(entity_key.clone()),
                });
            }
        }
    }

    // Reachability check from first stage
    if let Some(first) = spec.stages.first() {
        let mut visited = BTreeSet::new();
        let mut stack = vec![first.id.clone()];
        while let Some(cur) = stack.pop() {
            if !visited.insert(cur.clone()) {
                continue;
            }
            if let Some(st) = spec.stage_by_id(&cur) {
                if let Some(ref next) = st.next_stage {
                    stack.push(next.clone());
                }
                for target in st.branches.values() {
                    stack.push(target.clone());
                }
            }
        }
        for st in &spec.stages {
            if !visited.contains(&st.id) {
                diags.push(MissionDiagnostic {
                    severity: DiagnosticSeverity::Warning,
                    code: "unreachable_stage".into(),
                    message: format!("Stage '{}' is unreachable from '{}'.", st.id, first.id),
                    stage_id: Some(st.id.clone()),
                    entity_key: None,
                });
            }
        }
    }

    diags
}

/// Syncs `spec.entities` into `doc`, optionally replacing previous mission-tagged elements and
/// snapping grounded entities onto real GTA SA / placed collision surfaces.
/// Returns `entity_key -> instance_id`.
pub fn sync_mission_entities_to_document(
    spec: &MissionSpec,
    doc: &mut MapDocument,
    game: Option<&GameMount>,
    replace_existing: bool,
) -> BTreeMap<String, u64> {
    doc.set_format(spec.format);
    if replace_existing {
        let existing_ids: Vec<u64> = doc
            .objects()
            .iter()
            .filter(|o| o.extra.contains_key("mission_key"))
            .map(|o| o.id)
            .collect();
        for id in existing_ids {
            let _ = doc.delete_object(id);
        }
    }

    let mut key_to_id = BTreeMap::new();
    for ent in &spec.entities {
        let mut extra = ent.extra.clone();
        extra.insert("mission_key".into(), ent.key.clone());
        if let Some(ref z) = ent.zone {
            extra.insert("zone".into(), z.clone());
        }
        let group = ent
            .group
            .clone()
            .or_else(|| ent.zone.clone())
            .or_else(|| Some(spec.id.clone()));
        if let Some(g) = group {
            extra.insert("group".into(), g);
        }
        let label = ent.label.clone().unwrap_or_else(|| ent.key.clone());
        extra.insert("name".into(), label);
        extra.insert("world".into(), ent.world_id.to_string());
        extra.insert("interior".into(), ent.interior_id.to_string());
        extra.insert("draw_distance".into(), ent.draw_distance.to_string());
        extra.insert("stream_distance".into(), ent.stream_distance.to_string());

        let mut pos = ent.position;
        if ent.snap_to_ground
            && let Some(g) = game
            && let Some(z) = snap_z_for_element(
                ent.kind,
                ent.model_id,
                None,
                SupportScope::new(ent.world_id, ent.interior_id),
                pos.x,
                pos.y,
                pos.z,
                doc.objects(),
                doc.removals(),
                g,
            )
        {
            pos.z = z;
        }

        // Update existing object with same mission_key if not replaced, else insert new
        let existing_id = doc
            .objects()
            .iter()
            .find(|o| o.extra.get("mission_key").map(String::as_str) == Some(ent.key.as_str()))
            .map(|o| o.id);

        if let Some(id) = existing_id {
            let _ = doc.delete_object(id);
        }
        let added = doc.add_element(ent.kind, ent.model_id, pos, ent.rotation, extra);
        for mat in &ent.materials {
            let _ = doc.set_material(added.id, mat.clone());
        }
        key_to_id.insert(ent.key.clone(), added.id);
    }

    key_to_id
}

/// Resolves an entity's live position from the `MapDocument` (by `mission_key`) or falls back to `MissionSpec`.
pub fn resolve_entity_position(
    entity_key: &str,
    spec: &MissionSpec,
    doc: &MapDocument,
) -> Option<Vec3> {
    if let Some(obj) = doc
        .objects()
        .iter()
        .find(|o| o.extra.get("mission_key").map(String::as_str) == Some(entity_key))
    {
        return Some(obj.position);
    }
    spec.entity_by_key(entity_key).map(|e| e.position)
}
