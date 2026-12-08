use crate::game::GameMount;
use crate::mapcheck::{SupportScope, find_support_surface_z};
use crate::math::Vec3;
use crate::mission::{DialogStyle, MissionAction, MissionSpec, StageTrigger, resolve_entity_position};
use crate::scene::{ElementKind, MapDocument};
use serde::{Deserialize, Serialize};
use std::collections::{BTreeMap, BTreeSet};

const PLAYER_EYE_GROUND_OFFSET: f64 = 1.0;
const WALK_SPEED_MPS: f64 = 4.6;
const SPRINT_SPEED_MPS: f64 = 7.4;
const VEHICLE_SPEED_MPS: f64 = 18.0;
const MAX_STEP_UP_M: f64 = 1.35;

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct ActiveCheckpoint {
    pub position: Vec3,
    pub radius: f32,
    pub race: bool,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct ActiveDialog {
    pub dialog_id: i32,
    pub style: DialogStyle,
    pub title: String,
    pub body: String,
    pub button1: String,
    pub button2: String,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct ChatEntry {
    pub time_sec: f64,
    pub color: String,
    pub text: String,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct PlayEvent {
    pub time_sec: f64,
    pub kind: String,
    pub detail: String,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct ReplaySample {
    pub time_sec: f64,
    pub player_pos: Vec3,
    pub player_heading: f64,
    #[serde(default)]
    pub in_vehicle_id: Option<u64>,
    pub in_vehicle_model: Option<i32>,
    pub stage_id: Option<String>,
    pub objective: String,
    pub game_text: Option<String>,
    pub camera_override: Option<([f64; 3], [f64; 3])>,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub struct PlaySession {
    pub active: bool,
    pub mission_id: Option<String>,
    pub player_pos: Vec3,
    pub player_heading: f64,
    pub player_skin: i32,
    pub in_vehicle_id: Option<u64>,
    pub in_vehicle_model: Option<i32>,
    pub health: f32,
    pub money: i32,
    pub score: i32,
    pub elapsed_sec: f64,
    pub current_stage_id: Option<String>,
    pub reached_stages: Vec<String>,
    pub completed: bool,
    pub failed_reason: Option<String>,
    pub active_checkpoint: Option<ActiveCheckpoint>,
    pub active_dialog: Option<ActiveDialog>,
    pub objective: String,
    pub game_text: Option<String>,
    pub camera_override: Option<([f64; 3], [f64; 3])>,
    pub chat_log: Vec<ChatEntry>,
    pub events: Vec<PlayEvent>,
    pub replay_frames: Vec<ReplaySample>,
    pub vars: BTreeMap<String, String>,
    pub stage_timer_remaining: Option<f64>,
    pub collision_blocks: usize,
    pub shown_dialogs: BTreeSet<i32>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(tag = "action", rename_all = "snake_case")]
pub enum PlayInput {
    MoveVector {
        dx: f64,
        dy: f64,
        #[serde(default)]
        sprint: bool,
        #[serde(default = "default_dt")]
        dt: f64,
    },
    MoveTo {
        target: Vec3,
        #[serde(default)]
        speed: Option<f64>,
        #[serde(default = "default_max_sec")]
        max_sec: f64,
    },
    Teleport {
        position: Vec3,
        #[serde(default)]
        heading: Option<f64>,
    },
    Command {
        text: String,
    },
    Interact,
    EnterVehicle {
        #[serde(default)]
        entity_key: Option<String>,
    },
    ExitVehicle,
    DialogRespond {
        #[serde(default = "default_btn")]
        button: u8,
        #[serde(default)]
        listitem: i32,
        #[serde(default)]
        input_text: String,
    },
    Tick {
        #[serde(default = "default_tick_dt")]
        dt: f64,
    },
}

fn default_dt() -> f64 {
    0.05
}

fn default_tick_dt() -> f64 {
    0.5
}

fn default_max_sec() -> f64 {
    30.0
}

fn default_btn() -> u8 {
    1
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "snake_case")]
pub enum PlaytestAssertion {
    StageReached { stage_id: String },
    CurrentStage { stage_id: String },
    MissionCompleted,
    MissionFailed,
    ChatContains { substring: String },
    MoneyAtLeast { amount: i32 },
    ScoreAtLeast { amount: i32 },
    DialogShown { dialog_id: i32 },
    InVehicle,
    MaxCollisionBlocks { max: usize },
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct AssertionResult {
    pub assertion: PlaytestAssertion,
    pub passed: bool,
    pub detail: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct PlaytestScript {
    #[serde(default = "default_true")]
    pub auto_start_command: bool,
    pub steps: Vec<PlayInput>,
    #[serde(default)]
    pub assertions: Vec<PlaytestAssertion>,
}

fn default_true() -> bool {
    true
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct PlaytestReport {
    pub passed: bool,
    pub duration_sec: f64,
    pub assertions: Vec<AssertionResult>,
    pub final_state: PlaySession,
}

impl PlaySession {
    pub fn start(mission: Option<&MissionSpec>, doc: &MapDocument, game: Option<&GameMount>) -> Self {
        let mut pos = mission
            .map(|m| m.start_position)
            .or_else(|| doc.objects().first().map(|o| o.position))
            .unwrap_or(Vec3::new(2495.0, -1670.0, 13.34));
        if let Some(g) = game
            && let Some(ground) = find_support_surface_z(
                pos.x,
                pos.y,
                pos.z - PLAYER_EYE_GROUND_OFFSET,
                pos.z,
                None,
                SupportScope::ANY,
                doc.objects(),
                doc.removals(),
                g,
            )
        {
            pos.z = ground + PLAYER_EYE_GROUND_OFFSET;
        }
        let heading = mission.map(|m| m.start_heading).unwrap_or(0.0);
        let skin = mission.map(|m| m.player_skin).unwrap_or(0);

        let mut session = Self {
            active: true,
            mission_id: mission.map(|m| m.id.clone()),
            player_pos: pos,
            player_heading: heading,
            player_skin: skin,
            health: 100.0,
            objective: mission
                .map(|m| format!("Type {} to start '{}'", m.normalized_command(), m.title))
                .unwrap_or_else(|| "Free roam sandbox".into()),
            ..Self::default()
        };
        session.record_event("session_start", "Entered Play Mode");
        session.record_replay_sample();
        session
    }

    pub fn push_chat(&mut self, color: impl Into<String>, text: impl Into<String>) {
        let text = text.into();
        self.chat_log.push(ChatEntry {
            time_sec: self.elapsed_sec,
            color: color.into(),
            text: text.clone(),
        });
        if self.chat_log.len() > 80 {
            self.chat_log.remove(0);
        }
        self.record_event("chat", text);
    }

    pub fn record_event(&mut self, kind: impl Into<String>, detail: impl Into<String>) {
        self.events.push(PlayEvent {
            time_sec: self.elapsed_sec,
            kind: kind.into(),
            detail: detail.into(),
        });
    }

    pub fn record_replay_sample(&mut self) {
        self.replay_frames.push(ReplaySample {
            time_sec: self.elapsed_sec,
            player_pos: self.player_pos,
            player_heading: self.player_heading,
            in_vehicle_id: self.in_vehicle_id,
            in_vehicle_model: self.in_vehicle_model,
            stage_id: self.current_stage_id.clone(),
            objective: self.objective.clone(),
            game_text: self.game_text.clone(),
            camera_override: self.camera_override,
        });
    }

    /// Computes a smooth third-person chase camera behind the player (or active camera override).
    pub fn follow_camera(&self) -> ([f64; 3], [f64; 3]) {
        if let Some(ov) = self.camera_override {
            return ov;
        }
        let rad = self.player_heading.to_radians();
        // SA-MP heading 0 = North (+Y), 90 = West (-X)
        let fwd_x = -rad.sin();
        let fwd_y = rad.cos();
        let dist = if self.in_vehicle_id.is_some() { 8.5 } else { 5.2 };
        let height = if self.in_vehicle_id.is_some() { 3.2 } else { 2.1 };
        let cam_pos = [
            self.player_pos.x - fwd_x * dist,
            self.player_pos.y - fwd_y * dist,
            self.player_pos.z + height,
        ];
        let target = [
            self.player_pos.x + fwd_x * 2.5,
            self.player_pos.y + fwd_y * 2.5,
            self.player_pos.z + 0.6,
        ];
        (cam_pos, target)
    }

    pub fn apply_input(
        &mut self,
        input: PlayInput,
        mission: Option<&MissionSpec>,
        doc: &mut MapDocument,
        game: Option<&GameMount>,
    ) {
        if !self.active {
            return;
        }
        match input {
            PlayInput::MoveVector { dx, dy, sprint, dt } => {
                let dt = dt.clamp(0.005, 0.5);
                let len = dx.hypot(dy);
                self.elapsed_sec += dt;
                if len > 1e-6 {
                    let nx = dx / len;
                    let ny = dy / len;
                    let speed = if self.in_vehicle_id.is_some() {
                        VEHICLE_SPEED_MPS
                    } else if sprint {
                        SPRINT_SPEED_MPS
                    } else {
                        WALK_SPEED_MPS
                    };
                    self.player_heading = (-nx).atan2(ny).to_degrees().rem_euclid(360.0);
                    let next_x = self.player_pos.x + nx * speed * dt;
                    let next_y = self.player_pos.y + ny * speed * dt;
                    self.step_position(next_x, next_y, doc, game);
                }
                self.check_proximity_triggers(mission, doc);
                self.advance_timer(dt, mission, doc);
                self.record_replay_sample();
            }
            PlayInput::MoveTo {
                target,
                speed,
                max_sec,
            } => {
                let move_speed = speed.unwrap_or(if self.in_vehicle_id.is_some() {
                    VEHICLE_SPEED_MPS
                } else {
                    SPRINT_SPEED_MPS
                });
                let dt = 0.1;
                let mut elapsed = 0.0;
                while elapsed < max_sec {
                    let dx = target.x - self.player_pos.x;
                    let dy = target.y - self.player_pos.y;
                    let dist = dx.hypot(dy);
                    if dist <= 0.6 {
                        self.step_position(target.x, target.y, doc, game);
                        self.check_proximity_triggers(mission, doc);
                        self.record_replay_sample();
                        break;
                    }
                    let step = (move_speed * dt).min(dist);
                    let nx = dx / dist;
                    let ny = dy / dist;
                    self.player_heading = (-nx).atan2(ny).to_degrees().rem_euclid(360.0);
                    let blocked = !self.step_position(
                        self.player_pos.x + nx * step,
                        self.player_pos.y + ny * step,
                        doc,
                        game,
                    );
                    self.elapsed_sec += dt;
                    elapsed += dt;
                    self.check_proximity_triggers(mission, doc);
                    self.advance_timer(dt, mission, doc);
                    self.record_replay_sample();
                    if blocked {
                        break;
                    }
                }
            }
            PlayInput::Teleport { position, heading } => {
                self.player_pos = position;
                if let Some(h) = heading {
                    self.player_heading = h.rem_euclid(360.0);
                }
                self.sync_driven_vehicle(doc);
                self.record_event(
                    "teleport",
                    format!("{:.2}, {:.2}, {:.2}", position.x, position.y, position.z),
                );
                self.check_proximity_triggers(mission, doc);
                self.record_replay_sample();
            }
            PlayInput::Command { text } => {
                let cmd = text.trim();
                self.push_chat("0xDDDDDDFF", format!("> {cmd}"));
                if cmd.eq_ignore_ascii_case("/stopmission") {
                    self.current_stage_id = None;
                    self.active_checkpoint = None;
                    self.active_dialog = None;
                    self.stage_timer_remaining = None;
                    self.objective = "Mission aborted.".into();
                    self.push_chat("0xFF6666FF", "[Mission] Aborted.");
                    self.record_replay_sample();
                    return;
                }
                if let Some(m) = mission {
                    if cmd.eq_ignore_ascii_case(&m.normalized_command()) {
                        self.completed = false;
                        self.failed_reason = None;
                        self.reached_stages.clear();
                        self.active_checkpoint = None;
                        self.active_dialog = None;
                        self.camera_override = None;
                        self.game_text = None;
                        self.stage_timer_remaining = None;
                        let mut start_pos = m.start_position;
                        if let Some(g) = game
                            && let Some(ground) = find_support_surface_z(
                                start_pos.x,
                                start_pos.y,
                                start_pos.z - PLAYER_EYE_GROUND_OFFSET,
                                start_pos.z,
                                None,
                                SupportScope::ANY,
                                doc.objects(),
                                doc.removals(),
                                g,
                            )
                        {
                            start_pos.z = ground + PLAYER_EYE_GROUND_OFFSET;
                        }
                        self.player_pos = start_pos;
                        self.player_heading = m.start_heading;
                        if let Some(first) = m.stages.first() {
                            self.enter_stage(&first.id.clone(), m, doc);
                        }
                        self.record_replay_sample();
                        return;
                    }
                    if let Some(cur_id) = self.current_stage_id.clone()
                        && let Some(st) = m.stage_by_id(&cur_id)
                        && let StageTrigger::Command { command } = &st.trigger
                        && cmd
                            .trim_start_matches('/')
                            .eq_ignore_ascii_case(command.trim_start_matches('/'))
                    {
                        self.complete_stage(&cur_id, None, m, doc);
                    }
                }
                self.record_replay_sample();
            }
            PlayInput::Interact => {
                // First check InteractActor trigger on current stage
                if let Some(m) = mission
                    && let Some(cur_id) = self.current_stage_id.clone()
                    && let Some(st) = m.stage_by_id(&cur_id)
                    && let StageTrigger::InteractActor {
                        entity_key, radius, ..
                    } = &st.trigger
                    && let Some(pos) = resolve_entity_position(entity_key, m, doc)
                    && dist_2d(self.player_pos, pos) <= f64::from(*radius) + 0.5
                {
                    self.record_event("interact_actor", entity_key.clone());
                    self.complete_stage(&cur_id, None, m, doc);
                    self.record_replay_sample();
                    return;
                }
                // Otherwise toggle nearest vehicle within 5m
                if self.in_vehicle_id.is_some() {
                    self.exit_vehicle();
                } else {
                    self.try_enter_vehicle(None, mission, doc);
                }
                self.record_replay_sample();
            }
            PlayInput::EnterVehicle { entity_key } => {
                self.try_enter_vehicle(entity_key.as_deref(), mission, doc);
                self.record_replay_sample();
            }
            PlayInput::ExitVehicle => {
                self.exit_vehicle();
                self.record_replay_sample();
            }
            PlayInput::DialogRespond {
                button,
                listitem,
                input_text,
            } => {
                let Some(dlg) = self.active_dialog.take() else {
                    return;
                };
                self.record_event(
                    "dialog_response",
                    format!(
                        "dialog={} button={} listitem={} input='{}'",
                        dlg.dialog_id, button, listitem, input_text
                    ),
                );
                if let Some(m) = mission
                    && let Some(cur_id) = self.current_stage_id.clone()
                    && let Some(st) = m.stage_by_id(&cur_id)
                    && let StageTrigger::DialogChoice {
                        dialog_id,
                        expected_button,
                        listitem: expected_item,
                    } = &st.trigger
                    && *dialog_id == dlg.dialog_id
                {
                    let branch_target = if button == 0 {
                        st.branches.get("cancel").cloned()
                    } else {
                        st.branches.get(&listitem.to_string()).cloned()
                    };
                    if let Some(target) = branch_target {
                        self.complete_stage(&cur_id, Some(target), m, doc);
                    } else if button == *expected_button
                        && expected_item.is_none_or(|exp| exp == listitem)
                    {
                        self.complete_stage(&cur_id, None, m, doc);
                    }
                }
                self.record_replay_sample();
            }
            PlayInput::Tick { dt } => {
                let dt = dt.clamp(0.01, 60.0);
                self.elapsed_sec += dt;
                self.advance_timer(dt, mission, doc);
                self.check_proximity_triggers(mission, doc);
                self.record_replay_sample();
            }
        }
    }

    fn step_position(
        &mut self,
        next_x: f64,
        next_y: f64,
        doc: &mut MapDocument,
        game: Option<&GameMount>,
    ) -> bool {
        let mut next_z = self.player_pos.z;
        if let Some(g) = game
            && let Some(ground) = find_support_surface_z(
                next_x,
                next_y,
                self.player_pos.z - PLAYER_EYE_GROUND_OFFSET,
                self.player_pos.z,
                self.in_vehicle_id,
                SupportScope::ANY,
                doc.objects(),
                doc.removals(),
                g,
            )
        {
            let target_z = ground + PLAYER_EYE_GROUND_OFFSET;
            if target_z - self.player_pos.z > MAX_STEP_UP_M {
                self.collision_blocks += 1;
                self.record_event(
                    "collision_block",
                    format!("Steep obstacle at ({next_x:.2}, {next_y:.2}), delta={:.2}m", target_z - self.player_pos.z),
                );
                return false;
            }
            next_z = target_z;
        }
        self.player_pos = Vec3::new(next_x, next_y, next_z);
        self.sync_driven_vehicle(doc);
        true
    }

    fn sync_driven_vehicle(&self, doc: &mut MapDocument) {
        if let Some(vid) = self.in_vehicle_id {
            let _ = doc.update_transform(
                vid,
                Vec3::new(
                    self.player_pos.x,
                    self.player_pos.y,
                    self.player_pos.z - 0.25,
                ),
                crate::math::RotationDegrees::new(0.0, 0.0, self.player_heading),
            );
        }
    }

    fn try_enter_vehicle(
        &mut self,
        entity_key: Option<&str>,
        mission: Option<&MissionSpec>,
        doc: &mut MapDocument,
    ) {
        let chosen = doc
            .objects()
            .iter()
            .filter(|o| o.kind == ElementKind::Vehicle)
            .filter(|o| match entity_key {
                Some(k) => o.extra.get("mission_key").map(String::as_str) == Some(k),
                None => dist_2d(self.player_pos, o.position) <= 6.0,
            })
            .min_by(|a, b| {
                dist_2d(self.player_pos, a.position)
                    .partial_cmp(&dist_2d(self.player_pos, b.position))
                    .unwrap_or(std::cmp::Ordering::Equal)
            })
            .cloned();

        let Some(veh) = chosen else {
            return;
        };
        self.in_vehicle_id = Some(veh.id);
        self.in_vehicle_model = Some(veh.model_id);
        self.player_pos = Vec3::new(veh.position.x, veh.position.y, veh.position.z + 0.25);
        self.player_heading = veh.rotation.z;
        self.record_event("enter_vehicle", format!("id={} model={}", veh.id, veh.model_id));

        if let Some(m) = mission
            && let Some(cur_id) = self.current_stage_id.clone()
            && let Some(st) = m.stage_by_id(&cur_id)
            && let StageTrigger::EnterVehicle {
                entity_key: req_key,
                model_id: req_model,
            } = &st.trigger
        {
            let key_ok = req_key.as_ref().is_none_or(|k| {
                veh.extra.get("mission_key").map(String::as_str) == Some(k.as_str())
            });
            let model_ok = req_model.is_none_or(|rm| rm == veh.model_id);
            if key_ok && model_ok {
                self.complete_stage(&cur_id, None, m, doc);
            }
        }
    }

    fn exit_vehicle(&mut self) {
        if let Some(vid) = self.in_vehicle_id.take() {
            self.in_vehicle_model = None;
            self.player_pos.x += 2.0;
            self.record_event("exit_vehicle", format!("id={vid}"));
        }
    }

    fn check_proximity_triggers(&mut self, mission: Option<&MissionSpec>, doc: &mut MapDocument) {
        let Some(m) = mission else { return };
        let Some(cur_id) = self.current_stage_id.clone() else {
            return;
        };
        let Some(st) = m.stage_by_id(&cur_id) else {
            return;
        };
        match &st.trigger {
            StageTrigger::EnterCheckpoint {
                position, radius, ..
            } => {
                if dist_2d(self.player_pos, *position) <= f64::from(*radius).max(1.5) {
                    self.record_event("enter_checkpoint", cur_id.clone());
                    self.complete_stage(&cur_id, None, m, doc);
                }
            }
            StageTrigger::Pickup {
                entity_key,
                position,
                radius,
            } => {
                let target = entity_key
                    .as_deref()
                    .and_then(|k| resolve_entity_position(k, m, doc))
                    .or(*position);
                if let Some(pos) = target
                    && dist_2d(self.player_pos, pos) <= f64::from(*radius).max(1.5)
                {
                    self.record_event("pickup", cur_id.clone());
                    self.complete_stage(&cur_id, None, m, doc);
                }
            }
            _ => {}
        }
    }

    fn advance_timer(&mut self, dt: f64, mission: Option<&MissionSpec>, doc: &mut MapDocument) {
        if let Some(rem) = self.stage_timer_remaining.as_mut() {
            *rem -= dt;
            if *rem <= 0.0 {
                self.stage_timer_remaining = None;
                if let Some(m) = mission
                    && let Some(cur_id) = self.current_stage_id.clone()
                {
                    self.record_event("stage_timer_fired", cur_id.clone());
                    self.complete_stage(&cur_id, None, m, doc);
                }
            }
        }
    }

    fn enter_stage(&mut self, stage_id: &str, mission: &MissionSpec, doc: &mut MapDocument) {
        let Some(st) = mission.stage_by_id(stage_id) else {
            return;
        };
        self.current_stage_id = Some(st.id.clone());
        if !self.reached_stages.contains(&st.id) {
            self.reached_stages.push(st.id.clone());
        }
        self.objective = st.objective.clone();
        self.game_text = None;
        self.stage_timer_remaining = None;
        self.record_event("stage_enter", format!("{}: {}", st.id, st.title));
        self.push_chat(
            "0xFFCC33FF",
            format!("[Mission] {}: {}", st.title, st.objective),
        );

        match &st.trigger {
            StageTrigger::EnterCheckpoint {
                position,
                radius,
                race,
            } => {
                self.active_checkpoint = Some(ActiveCheckpoint {
                    position: *position,
                    radius: *radius,
                    race: *race,
                });
            }
            StageTrigger::Timer { seconds } => {
                self.stage_timer_remaining = Some(f64::from(seconds.max(0.05)));
            }
            StageTrigger::InteractActor { prompt, .. } => {
                self.game_text = Some(prompt.clone());
            }
            _ => {}
        }

        let actions = st.on_enter.clone();
        self.execute_actions(&actions, doc);
    }

    fn complete_stage(
        &mut self,
        stage_id: &str,
        next_override: Option<String>,
        mission: &MissionSpec,
        doc: &mut MapDocument,
    ) {
        let Some(st) = mission.stage_by_id(stage_id) else {
            return;
        };
        if matches!(st.trigger, StageTrigger::EnterCheckpoint { .. }) {
            self.active_checkpoint = None;
        }
        self.record_event("stage_complete", st.id.clone());
        let actions = st.on_complete.clone();
        let next = next_override.or_else(|| st.next_stage.clone());
        self.execute_actions(&actions, doc);

        if self.failed_reason.is_some() || self.completed {
            return;
        }
        if let Some(next_id) = next {
            self.enter_stage(&next_id, mission, doc);
        } else {
            self.current_stage_id = None;
            self.completed = true;
            self.objective = format!("Completed: {}", mission.title);
            self.game_text = Some("~g~MISSION PASSED!".into());
            self.push_chat("0x33FF66FF", format!("[Mission] Completed: {}!", mission.title));
            self.record_event("mission_completed", mission.title.clone());
        }
    }

    fn execute_actions(&mut self, actions: &[MissionAction], doc: &mut MapDocument) {
        for act in actions {
            match act {
                MissionAction::SendMessage { color, text } => {
                    self.push_chat(color.clone(), text.clone());
                }
                MissionAction::GameText { text, .. } => {
                    self.game_text = Some(text.clone());
                    self.record_event("game_text", text.clone());
                }
                MissionAction::ShowDialog {
                    dialog_id,
                    style,
                    title,
                    body,
                    button1,
                    button2,
                } => {
                    self.shown_dialogs.insert(*dialog_id);
                    self.active_dialog = Some(ActiveDialog {
                        dialog_id: *dialog_id,
                        style: *style,
                        title: title.clone(),
                        body: body.clone(),
                        button1: button1.clone(),
                        button2: button2.clone(),
                    });
                    self.record_event("show_dialog", format!("id={dialog_id} title={title}"));
                }
                MissionAction::SetCheckpoint { position, radius } => {
                    self.active_checkpoint = Some(ActiveCheckpoint {
                        position: *position,
                        radius: *radius,
                        race: false,
                    });
                }
                MissionAction::DisableCheckpoint => {
                    self.active_checkpoint = None;
                }
                MissionAction::PlayActorAnim {
                    entity_key,
                    library,
                    name,
                    ..
                } => {
                    if let Some(id) = doc
                        .objects()
                        .iter()
                        .find(|o| {
                            o.extra.get("mission_key").map(String::as_str)
                                == Some(entity_key.as_str())
                        })
                        .map(|o| o.id)
                    {
                        let mut props = BTreeMap::new();
                        props.insert("anim_lib".into(), library.clone());
                        props.insert("anim_name".into(), name.clone());
                        let _ = doc.update_properties(id, &props);
                    }
                    self.record_event("actor_anim", format!("{entity_key}: {library}/{name}"));
                }
                MissionAction::MoveObject {
                    entity_key,
                    position,
                    rotation,
                    ..
                } => {
                    if let Some(obj) = doc
                        .objects()
                        .iter()
                        .find(|o| {
                            o.extra.get("mission_key").map(String::as_str)
                                == Some(entity_key.as_str())
                        })
                        .cloned()
                    {
                        let _ = doc.update_transform(
                            obj.id,
                            *position,
                            rotation.unwrap_or(obj.rotation),
                        );
                    }
                    self.record_event("move_object", entity_key.clone());
                }
                MissionAction::SetWeatherTime { hour, weather } => {
                    self.vars.insert("hour".into(), hour.to_string());
                    self.vars.insert("weather".into(), weather.to_string());
                }
                MissionAction::GiveReward {
                    money,
                    score,
                    message,
                } => {
                    self.money += *money;
                    self.score += *score;
                    self.record_event("reward", format!("money=+{money} score=+{score}"));
                    if let Some(msg) = message {
                        self.push_chat("0x33FF66FF", msg.clone());
                    }
                }
                MissionAction::SetCamera { position, target } => {
                    self.camera_override = Some((
                        [position.x, position.y, position.z],
                        [target.x, target.y, target.z],
                    ));
                }
                MissionAction::RestoreCamera => {
                    self.camera_override = None;
                }
                MissionAction::CompleteMission { summary } => {
                    self.completed = true;
                    self.current_stage_id = None;
                    if let Some(s) = summary {
                        self.game_text = Some(s.clone());
                    }
                    self.record_event("mission_completed", "action");
                }
                MissionAction::FailMission { reason } => {
                    self.failed_reason = Some(reason.clone());
                    self.current_stage_id = None;
                    self.active_checkpoint = None;
                    self.push_chat("0xFF4444FF", format!("[Mission Failed] {reason}"));
                    self.record_event("mission_failed", reason.clone());
                }
            }
        }
    }
}

/// Runs a complete autonomous playtest script against a cloned document (never corrupting editor state)
/// and evaluates all assertions.
pub fn run_playtest_script(
    script: &PlaytestScript,
    mission: &MissionSpec,
    doc: &MapDocument,
    game: Option<&GameMount>,
) -> PlaytestReport {
    let mut sim_doc = doc.clone();
    let mut session = PlaySession::start(Some(mission), &sim_doc, game);
    if script.auto_start_command {
        session.apply_input(
            PlayInput::Command {
                text: mission.normalized_command(),
            },
            Some(mission),
            &mut sim_doc,
            game,
        );
    }
    for step in &script.steps {
        session.apply_input(step.clone(), Some(mission), &mut sim_doc, game);
    }

    let assertions: Vec<AssertionResult> = script
        .assertions
        .iter()
        .map(|a| evaluate_assertion(a, &session))
        .collect();
    let passed = assertions.iter().all(|r| r.passed);
    let duration_sec = session.elapsed_sec;

    PlaytestReport {
        passed,
        duration_sec,
        assertions,
        final_state: session,
    }
}

fn evaluate_assertion(assertion: &PlaytestAssertion, s: &PlaySession) -> AssertionResult {
    match assertion {
        PlaytestAssertion::StageReached { stage_id } => {
            let ok = s.reached_stages.iter().any(|x| x == stage_id);
            AssertionResult {
                assertion: assertion.clone(),
                passed: ok,
                detail: if ok {
                    format!("Reached stage '{stage_id}'.")
                } else {
                    format!(
                        "Stage '{stage_id}' was never reached (reached: {:?}).",
                        s.reached_stages
                    )
                },
            }
        }
        PlaytestAssertion::CurrentStage { stage_id } => {
            let ok = s.current_stage_id.as_deref() == Some(stage_id.as_str());
            AssertionResult {
                assertion: assertion.clone(),
                passed: ok,
                detail: format!("current_stage={:?}, expected='{stage_id}'.", s.current_stage_id),
            }
        }
        PlaytestAssertion::MissionCompleted => AssertionResult {
            assertion: assertion.clone(),
            passed: s.completed,
            detail: if s.completed {
                "Mission completed.".into()
            } else {
                format!(
                    "Mission did not complete (stage={:?}, failed={:?}).",
                    s.current_stage_id, s.failed_reason
                )
            },
        },
        PlaytestAssertion::MissionFailed => AssertionResult {
            assertion: assertion.clone(),
            passed: s.failed_reason.is_some(),
            detail: format!("failed_reason={:?}", s.failed_reason),
        },
        PlaytestAssertion::ChatContains { substring } => {
            let needle = substring.to_ascii_lowercase();
            let ok = s
                .chat_log
                .iter()
                .any(|c| c.text.to_ascii_lowercase().contains(&needle));
            AssertionResult {
                assertion: assertion.clone(),
                passed: ok,
                detail: if ok {
                    format!("Found chat line matching '{substring}'.")
                } else {
                    format!("No chat line contained '{substring}'.")
                },
            }
        }
        PlaytestAssertion::MoneyAtLeast { amount } => AssertionResult {
            assertion: assertion.clone(),
            passed: s.money >= *amount,
            detail: format!("money={}, expected>={amount}.", s.money),
        },
        PlaytestAssertion::ScoreAtLeast { amount } => AssertionResult {
            assertion: assertion.clone(),
            passed: s.score >= *amount,
            detail: format!("score={}, expected>={amount}.", s.score),
        },
        PlaytestAssertion::DialogShown { dialog_id } => {
            let ok = s.shown_dialogs.contains(dialog_id);
            AssertionResult {
                assertion: assertion.clone(),
                passed: ok,
                detail: if ok {
                    format!("Dialog {dialog_id} was shown.")
                } else {
                    format!("Dialog {dialog_id} was never shown (shown: {:?}).", s.shown_dialogs)
                },
            }
        }
        PlaytestAssertion::InVehicle => AssertionResult {
            assertion: assertion.clone(),
            passed: s.in_vehicle_id.is_some(),
            detail: format!("in_vehicle_id={:?}", s.in_vehicle_id),
        },
        PlaytestAssertion::MaxCollisionBlocks { max } => AssertionResult {
            assertion: assertion.clone(),
            passed: s.collision_blocks <= *max,
            detail: format!("collision_blocks={}, max={max}.", s.collision_blocks),
        },
    }
}

fn dist_2d(a: Vec3, b: Vec3) -> f64 {
    (a.x - b.x).hypot(a.y - b.y)
}
