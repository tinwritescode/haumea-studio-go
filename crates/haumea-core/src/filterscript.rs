use crate::mission::{
    DiagnosticSeverity, FilterscriptRuntime, MissionAction, MissionDiagnostic, MissionSpec,
    StageTrigger, sanitize_mission_id,
};
use crate::pawn::{PawnImportReport, parse_pawn};
use crate::scene::{ElementKind, MapDocument, MaterialOverride, PawnFormat, PlacedObject};
use serde::{Deserialize, Serialize};
use std::collections::{BTreeMap, BTreeSet};
use std::fmt::Write;
use std::path::Path;
use std::process::Command;

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct FilterscriptAnalysis {
    pub is_filterscript: bool,
    pub uses_streamer: bool,
    pub includes: Vec<String>,
    pub callbacks: Vec<String>,
    pub commands: Vec<String>,
    pub dialogs: Vec<i32>,
    pub timers: Vec<String>,
    pub import_report: PawnImportReport,
    pub entity_counts: BTreeMap<String, usize>,
    pub diagnostics: Vec<MissionDiagnostic>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(tag = "status", rename_all = "snake_case")]
pub enum PawnCompileResult {
    Success {
        compiler: String,
        output_amx: String,
        stdout: String,
        stderr: String,
    },
    Failed {
        compiler: String,
        exit_code: Option<i32>,
        stdout: String,
        stderr: String,
    },
    Unavailable {
        reason: String,
    },
}

fn escape_pawn_string(input: &str) -> String {
    let mut out = String::with_capacity(input.len() + 8);
    for ch in input.chars() {
        match ch {
            '\\' => out.push_str("\\\\"),
            '"' => out.push_str("\\\""),
            '\n' => out.push_str("\\n"),
            '\r' => {}
            other => out.push(other),
        }
    }
    out
}

fn pawn_ident(raw: &str) -> String {
    let mut out = String::new();
    for ch in raw.chars() {
        if ch.is_ascii_alphanumeric() {
            out.push(ch.to_ascii_uppercase());
        } else {
            out.push('_');
        }
    }
    if out.is_empty() || out.chars().next().is_some_and(|c| c.is_ascii_digit()) {
        format!("ENT_{out}")
    } else {
        out
    }
}

fn format_color_hex(raw: &str, fallback: &str) -> String {
    let trimmed = raw.trim();
    if trimmed.starts_with("0x") || trimmed.starts_with("0X") {
        trimmed.to_string()
    } else if trimmed.len() == 6 && trimmed.chars().all(|c| c.is_ascii_hexdigit()) {
        format!("0x{trimmed}FF")
    } else if trimmed.len() == 8 && trimmed.chars().all(|c| c.is_ascii_hexdigit()) {
        format!("0x{trimmed}")
    } else {
        fallback.to_string()
    }
}

/// Generates a complete, leak-free, compilable SA-MP / open.mp Filterscript (`.pwn`)
/// combining `spec` (mission state machine, commands, triggers, dialogs, rewards) and
/// `doc` (placed objects, materials, vehicles, actors, pickups, labels, mapicons, gangzones, removals).
pub fn generate_filterscript(spec: &MissionSpec, doc: &MapDocument) -> String {
    let streamer = spec.format == PawnFormat::Streamer;
    let is_openmp = spec.target_runtime == FilterscriptRuntime::OpenMp;
    let slug = sanitize_mission_id(&spec.id);
    let start_cmd = spec.normalized_command();
    let title_line = spec.title.replace(['\r', '\n'], " ");
    let author_line = spec.author.replace(['\r', '\n'], " ");
    let mut out = String::with_capacity(8192);

    let _ = writeln!(out, "// ==========================================================================");
    let _ = writeln!(out, "// Haumea Studio RS — Generated Playable Filterscript");
    let _ = writeln!(out, "// Mission: {title_line} ({slug})");
    if !spec.description.trim().is_empty() {
        let _ = writeln!(
            out,
            "// Description: {}",
            spec.description.replace(['\r', '\n'], " ")
        );
    }
    let _ = writeln!(out, "// Author: {author_line} | Command: {start_cmd}");
    let _ = writeln!(out, "// ==========================================================================\n");

    let _ = writeln!(out, "#define FILTERSCRIPT");
    let _ = writeln!(out, "#include <{}>", spec.target_runtime.include_name());
    if streamer {
        let _ = writeln!(out, "#include <streamer>");
    }
    let _ = writeln!(out);

    // Partition scene elements by kind
    let mut objects: Vec<&PlacedObject> = Vec::new();
    let mut vehicles: Vec<&PlacedObject> = Vec::new();
    let mut actors: Vec<&PlacedObject> = Vec::new();
    let mut pickups: Vec<&PlacedObject> = Vec::new();
    let mut labels: Vec<&PlacedObject> = Vec::new();
    let mut mapicons: Vec<&PlacedObject> = Vec::new();
    let mut gangzones: Vec<&PlacedObject> = Vec::new();

    for obj in doc.objects() {
        match obj.kind {
            ElementKind::Object => objects.push(obj),
            ElementKind::Vehicle => vehicles.push(obj),
            ElementKind::Actor | ElementKind::Npc => actors.push(obj),
            ElementKind::Pickup => pickups.push(obj),
            ElementKind::Label => labels.push(obj),
            ElementKind::Mapicon => mapicons.push(obj),
            ElementKind::Gangzone => gangzones.push(obj),
            _ => {}
        }
    }

    // Track mission_key -> (kind_prefix, index) for stage actions & triggers
    let mut key_object_idx: BTreeMap<String, usize> = BTreeMap::new();
    let mut key_vehicle_idx: BTreeMap<String, usize> = BTreeMap::new();
    let mut key_actor_idx: BTreeMap<String, usize> = BTreeMap::new();
    let mut key_pickup_idx: BTreeMap<String, usize> = BTreeMap::new();

    for (i, o) in objects.iter().enumerate() {
        if let Some(k) = o.extra.get("mission_key") {
            key_object_idx.insert(k.clone(), i);
        }
    }
    for (i, v) in vehicles.iter().enumerate() {
        if let Some(k) = v.extra.get("mission_key") {
            key_vehicle_idx.insert(k.clone(), i);
        }
    }
    for (i, a) in actors.iter().enumerate() {
        if let Some(k) = a.extra.get("mission_key") {
            key_actor_idx.insert(k.clone(), i);
        }
    }
    for (i, p) in pickups.iter().enumerate() {
        if let Some(k) = p.extra.get("mission_key") {
            key_pickup_idx.insert(k.clone(), i);
        }
    }

    // Constants & storage arrays
    let _ = writeln!(out, "#define MISSION_STAGE_NONE (-1)");
    for (idx, st) in spec.stages.iter().enumerate() {
        let _ = writeln!(out, "#define STAGE_{} ({idx})", pawn_ident(&st.id));
    }
    let _ = writeln!(out);

    if !objects.is_empty() {
        let tag = if streamer { "STREAMER_TAG_OBJECT:" } else { "" };
        let _ = writeln!(out, "new {tag}gFsObjects[{}];", objects.len());
    }
    if !vehicles.is_empty() {
        let _ = writeln!(out, "new gFsVehicles[{}];", vehicles.len());
    }
    if !actors.is_empty() {
        let tag = if streamer { "STREAMER_TAG_ACTOR:" } else { "" };
        let _ = writeln!(out, "new {tag}gFsActors[{}];", actors.len());
    }
    if !pickups.is_empty() {
        let tag = if streamer { "STREAMER_TAG_PICKUP:" } else { "" };
        let _ = writeln!(out, "new {tag}gFsPickups[{}];", pickups.len());
    }
    if !labels.is_empty() {
        let tag = if streamer {
            "STREAMER_TAG_3D_TEXT_LABEL:"
        } else {
            "Text3D:"
        };
        let _ = writeln!(out, "new {tag}gFsLabels[{}];", labels.len());
    }
    if !mapicons.is_empty() && streamer {
        let _ = writeln!(out, "new STREAMER_TAG_MAP_ICON:gFsMapIcons[{}];", mapicons.len());
    }
    if !gangzones.is_empty() {
        let _ = writeln!(out, "new gFsGangZones[{}];", gangzones.len());
    }

    let _ = writeln!(out, "new gMissionStage[MAX_PLAYERS] = {{ MISSION_STAGE_NONE, ... }};");
    let _ = writeln!(out, "new gMissionTimer[MAX_PLAYERS] = {{ -1, ... }};");
    let _ = writeln!(out);

    // Forward declarations
    let _ = writeln!(out, "forward OnMissionStageTimer(playerid, stageIdx);");
    let _ = writeln!(out);

    // OnFilterScriptInit
    let _ = writeln!(out, "public OnFilterScriptInit()");
    let _ = writeln!(out, "{{");
    let _ = writeln!(
        out,
        "    printf(\"[Haumea] Loaded mission filterscript: {} ({}) — {} stages (%d entities)\", {});",
        escape_pawn_string(&spec.title),
        slug,
        spec.stages.len(),
        doc.objects().len()
    );

    if let Some(ref env) = spec.environment {
        let _ = writeln!(out, "    SetWorldTime({});", env.hour);
        let _ = writeln!(out, "    SetWeather({});", env.weather);
    }

    for (i, o) in objects.iter().enumerate() {
        if streamer {
            let _ = writeln!(
                out,
                "    gFsObjects[{i}] = CreateDynamicObject({}, {:.4}, {:.4}, {:.4}, {:.4}, {:.4}, {:.4}, {}, {}, -1, {:.2}, {:.2});",
                o.model_id,
                o.position.x,
                o.position.y,
                o.position.z,
                o.rotation.x,
                o.rotation.y,
                o.rotation.z,
                o.world_id,
                o.interior_id,
                o.stream_distance,
                o.draw_distance
            );
        } else {
            let _ = writeln!(
                out,
                "    gFsObjects[{i}] = CreateObject({}, {:.4}, {:.4}, {:.4}, {:.4}, {:.4}, {:.4}, {:.2});",
                o.model_id,
                o.position.x,
                o.position.y,
                o.position.z,
                o.rotation.x,
                o.rotation.y,
                o.rotation.z,
                o.draw_distance
            );
        }
        for mat in &o.materials {
            match mat {
                MaterialOverride::Texture {
                    slot,
                    source_model,
                    txd_name,
                    texture_name,
                    color_argb,
                } => {
                    let fn_name = if streamer {
                        "SetDynamicObjectMaterial"
                    } else {
                        "SetObjectMaterial"
                    };
                    let _ = writeln!(
                        out,
                        "    {fn_name}(gFsObjects[{i}], {slot}, {source_model}, \"{}\", \"{}\", 0x{color_argb:08X});",
                        escape_pawn_string(txd_name),
                        escape_pawn_string(texture_name)
                    );
                }
                MaterialOverride::Text {
                    slot,
                    text,
                    material_size,
                    font_face,
                    font_size,
                    bold,
                    font_color_argb,
                    back_color_argb,
                    alignment,
                } => {
                    if streamer {
                        let _ = writeln!(
                            out,
                            "    SetDynamicObjectMaterialText(gFsObjects[{i}], {slot}, \"{}\", {material_size}, \"{}\", {font_size}, {}, 0x{font_color_argb:08X}, 0x{back_color_argb:08X}, {alignment});",
                            escape_pawn_string(text),
                            escape_pawn_string(font_face),
                            if *bold { 1 } else { 0 }
                        );
                    } else {
                        // Native SA-MP/open.mp SetObjectMaterialText takes (objectid, text[], materialindex, ...)
                        let _ = writeln!(
                            out,
                            "    SetObjectMaterialText(gFsObjects[{i}], \"{}\", {slot}, {material_size}, \"{}\", {font_size}, {}, 0x{font_color_argb:08X}, 0x{back_color_argb:08X}, {alignment});",
                            escape_pawn_string(text),
                            escape_pawn_string(font_face),
                            if *bold { 1 } else { 0 }
                        );
                    }
                }
            }
        }
    }

    for (i, v) in vehicles.iter().enumerate() {
        let c1 = v
            .extra
            .get("color1")
            .and_then(|s| s.parse::<i32>().ok())
            .unwrap_or(-1);
        let c2 = v
            .extra
            .get("color2")
            .and_then(|s| s.parse::<i32>().ok())
            .unwrap_or(-1);
        let respawn = v
            .extra
            .get("respawn")
            .and_then(|s| s.parse::<i32>().ok())
            .unwrap_or(180);
        let _ = writeln!(
            out,
            "    gFsVehicles[{i}] = CreateVehicle({}, {:.4}, {:.4}, {:.4}, {:.4}, {c1}, {c2}, {respawn});",
            v.model_id, v.position.x, v.position.y, v.position.z, v.rotation.z
        );
        if let Some(plate) = v.extra.get("plate")
            && !plate.trim().is_empty()
        {
            let _ = writeln!(
                out,
                "    SetVehicleNumberPlate(gFsVehicles[{i}], \"{}\");",
                escape_pawn_string(plate)
            );
        }
    }

    for (i, a) in actors.iter().enumerate() {
        if streamer {
            let _ = writeln!(
                out,
                "    gFsActors[{i}] = CreateDynamicActor({}, {:.4}, {:.4}, {:.4}, {:.4}, true, 100.0, {}, {});",
                a.model_id, a.position.x, a.position.y, a.position.z, a.rotation.z, a.world_id, a.interior_id
            );
        } else {
            let _ = writeln!(
                out,
                "    gFsActors[{i}] = CreateActor({}, {:.4}, {:.4}, {:.4}, {:.4});",
                a.model_id, a.position.x, a.position.y, a.position.z, a.rotation.z
            );
        }
        if let (Some(lib), Some(name)) = (a.extra.get("anim_lib"), a.extra.get("anim_name")) {
            let fn_name = if streamer {
                "ApplyDynamicActorAnimation"
            } else {
                "ApplyActorAnimation"
            };
            let (b_true, b_false) = if is_openmp {
                ("true", "false")
            } else {
                ("1", "0")
            };
            let _ = writeln!(
                out,
                "    {fn_name}(gFsActors[{i}], \"{}\", \"{}\", 4.1, {b_true}, {b_false}, {b_false}, {b_false}, 0);",
                escape_pawn_string(lib),
                escape_pawn_string(name)
            );
        }
    }

    for (i, p) in pickups.iter().enumerate() {
        let ptype = p
            .extra
            .get("pickup_type")
            .or_else(|| p.extra.get("type"))
            .and_then(|s| s.parse::<i32>().ok())
            .unwrap_or(1);
        if streamer {
            let _ = writeln!(
                out,
                "    gFsPickups[{i}] = CreateDynamicPickup({}, {ptype}, {:.4}, {:.4}, {:.4}, {}, {});",
                p.model_id, p.position.x, p.position.y, p.position.z, p.world_id, p.interior_id
            );
        } else {
            let _ = writeln!(
                out,
                "    gFsPickups[{i}] = CreatePickup({}, {ptype}, {:.4}, {:.4}, {:.4}, {});",
                p.model_id, p.position.x, p.position.y, p.position.z, p.world_id
            );
        }
    }

    for (i, l) in labels.iter().enumerate() {
        let text = l
            .extra
            .get("text")
            .or(l.label.as_ref())
            .map(String::as_str)
            .unwrap_or("Label");
        let color = l
            .extra
            .get("color")
            .map(|c| format_color_hex(c, "0xFFFFFFFF"))
            .unwrap_or_else(|| "0xFFFFFFFF".into());
        if streamer {
            let _ = writeln!(
                out,
                "    gFsLabels[{i}] = CreateDynamic3DTextLabel(\"{}\", {color}, {:.4}, {:.4}, {:.4}, {:.2}, INVALID_PLAYER_ID, INVALID_VEHICLE_ID, 0, {}, {});",
                escape_pawn_string(text),
                l.position.x,
                l.position.y,
                l.position.z,
                l.draw_distance.max(20.0),
                l.world_id,
                l.interior_id
            );
        } else {
            let _ = writeln!(
                out,
                "    gFsLabels[{i}] = Create3DTextLabel(\"{}\", {color}, {:.4}, {:.4}, {:.4}, {:.2}, {}, 0);",
                escape_pawn_string(text),
                l.position.x,
                l.position.y,
                l.position.z,
                l.draw_distance.max(20.0),
                l.world_id.max(0)
            );
        }
    }

    if streamer {
        for (i, m) in mapicons.iter().enumerate() {
            let icon_type = m
                .extra
                .get("type")
                .and_then(|s| s.parse::<i32>().ok())
                .unwrap_or(0);
            let color = m
                .extra
                .get("color")
                .map(|c| format_color_hex(c, "0xFFFF00FF"))
                .unwrap_or_else(|| "0xFFFF00FF".into());
            let _ = writeln!(
                out,
                "    gFsMapIcons[{i}] = CreateDynamicMapIcon({:.4}, {:.4}, {:.4}, {icon_type}, {color}, {}, {});",
                m.position.x, m.position.y, m.position.z, m.world_id, m.interior_id
            );
        }
    }

    for (i, g) in gangzones.iter().enumerate() {
        let minx = g.extra.get("min_x").and_then(|s| s.parse::<f64>().ok()).unwrap_or(g.position.x - 20.0);
        let miny = g.extra.get("min_y").and_then(|s| s.parse::<f64>().ok()).unwrap_or(g.position.y - 20.0);
        let maxx = g.extra.get("max_x").and_then(|s| s.parse::<f64>().ok()).unwrap_or(g.position.x + 20.0);
        let maxy = g.extra.get("max_y").and_then(|s| s.parse::<f64>().ok()).unwrap_or(g.position.y + 20.0);
        let _ = writeln!(
            out,
            "    gFsGangZones[{i}] = GangZoneCreate({minx:.4}, {miny:.4}, {maxx:.4}, {maxy:.4});"
        );
    }

    if let Some(hook) = spec.custom_pawn_hooks.get("OnFilterScriptInit") {
        let _ = writeln!(out, "    // Custom hook: OnFilterScriptInit");
        for line in hook.lines() {
            let _ = writeln!(out, "    {line}");
        }
    }
    let _ = writeln!(out, "    return 1;");
    let _ = writeln!(out, "}}\n");

    // OnFilterScriptExit — leak-free teardown!
    let _ = writeln!(out, "public OnFilterScriptExit()");
    let _ = writeln!(out, "{{");
    let _ = writeln!(out, "    for (new p = 0; p < MAX_PLAYERS; p++) {{");
    let _ = writeln!(out, "        if (gMissionTimer[p] != -1) {{ KillTimer(gMissionTimer[p]); gMissionTimer[p] = -1; }}");
    let _ = writeln!(out, "        gMissionStage[p] = MISSION_STAGE_NONE;");
    let _ = writeln!(out, "    }}");
    if !objects.is_empty() {
        let destroy = if streamer { "DestroyDynamicObject" } else { "DestroyObject" };
        let _ = writeln!(out, "    for (new i = 0; i < sizeof(gFsObjects); i++) {destroy}(gFsObjects[i]);");
    }
    if !vehicles.is_empty() {
        let _ = writeln!(out, "    for (new i = 0; i < sizeof(gFsVehicles); i++) DestroyVehicle(gFsVehicles[i]);");
    }
    if !actors.is_empty() {
        let destroy = if streamer { "DestroyDynamicActor" } else { "DestroyActor" };
        let _ = writeln!(out, "    for (new i = 0; i < sizeof(gFsActors); i++) {destroy}(gFsActors[i]);");
    }
    if !pickups.is_empty() {
        let destroy = if streamer { "DestroyDynamicPickup" } else { "DestroyPickup" };
        let _ = writeln!(out, "    for (new i = 0; i < sizeof(gFsPickups); i++) {destroy}(gFsPickups[i]);");
    }
    if !labels.is_empty() {
        let destroy = if streamer { "DestroyDynamic3DTextLabel" } else { "Delete3DTextLabel" };
        let _ = writeln!(out, "    for (new i = 0; i < sizeof(gFsLabels); i++) {destroy}(gFsLabels[i]);");
    }
    if !mapicons.is_empty() && streamer {
        let _ = writeln!(out, "    for (new i = 0; i < sizeof(gFsMapIcons); i++) DestroyDynamicMapIcon(gFsMapIcons[i]);");
    }
    if !gangzones.is_empty() {
        let _ = writeln!(out, "    for (new i = 0; i < sizeof(gFsGangZones); i++) GangZoneDestroy(gFsGangZones[i]);");
    }
    let _ = writeln!(out, "    return 1;");
    let _ = writeln!(out, "}}\n");

    // OnPlayerConnect / OnPlayerDisconnect
    let _ = writeln!(out, "public OnPlayerConnect(playerid)");
    let _ = writeln!(out, "{{");
    let _ = writeln!(out, "    gMissionStage[playerid] = MISSION_STAGE_NONE;");
    let _ = writeln!(out, "    gMissionTimer[playerid] = -1;");
    for rem in doc.removals() {
        let _ = writeln!(
            out,
            "    RemoveBuildingForPlayer(playerid, {}, {:.4}, {:.4}, {:.4}, {:.2});",
            rem.model_id, rem.position.x, rem.position.y, rem.position.z, rem.radius
        );
    }
    let _ = writeln!(out, "    return 1;");
    let _ = writeln!(out, "}}\n");

    let _ = writeln!(out, "public OnPlayerDisconnect(playerid, reason)");
    let _ = writeln!(out, "{{");
    let _ = writeln!(out, "    if (gMissionTimer[playerid] != -1) {{ KillTimer(gMissionTimer[playerid]); gMissionTimer[playerid] = -1; }}");
    let _ = writeln!(out, "    gMissionStage[playerid] = MISSION_STAGE_NONE;");
    let _ = writeln!(out, "    return 1;");
    let _ = writeln!(out, "}}\n");

    // Emit EnterMissionStage & CompleteMissionStage helpers
    let _ = writeln!(out, "stock EnterMissionStage(playerid, stageIdx)");
    let _ = writeln!(out, "{{");
    let _ = writeln!(out, "    if (gMissionTimer[playerid] != -1) {{ KillTimer(gMissionTimer[playerid]); gMissionTimer[playerid] = -1; }}");
    let _ = writeln!(out, "    gMissionStage[playerid] = stageIdx;");
    let _ = writeln!(out, "    switch (stageIdx)");
    let _ = writeln!(out, "    {{");
    for (idx, st) in spec.stages.iter().enumerate() {
        let _ = writeln!(out, "        case {idx}: // {}", escape_pawn_string(&st.title));
        let _ = writeln!(out, "        {{");
        let _ = writeln!(
            out,
            "            SendClientMessage(playerid, 0xFFCC33FF, \"[Mission] {}: {}\");",
            escape_pawn_string(&st.title),
            escape_pawn_string(&st.objective)
        );
        match &st.trigger {
            StageTrigger::EnterCheckpoint {
                position, radius, ..
            } => {
                let _ = writeln!(
                    out,
                    "            SetPlayerCheckpoint(playerid, {:.4}, {:.4}, {:.4}, {:.2});",
                    position.x, position.y, position.z, radius
                );
            }
            StageTrigger::Timer { seconds } => {
                let ms = (seconds.max(0.1) * 1000.0).round() as u32;
                let _ = writeln!(
                    out,
                    "            gMissionTimer[playerid] = SetTimerEx(\"OnMissionStageTimer\", {ms}, false, \"ii\", playerid, {idx});"
                );
            }
            StageTrigger::InteractActor { prompt, .. } => {
                let _ = writeln!(
                    out,
                    "            GameTextForPlayer(playerid, \"~w~{}\", 3000, 3);",
                    escape_pawn_string(prompt)
                );
            }
            _ => {}
        }
        emit_actions(
            &mut out,
            &st.on_enter,
            streamer,
            is_openmp,
            &key_object_idx,
            &key_actor_idx,
            "            ",
        );
        let _ = writeln!(out, "        }}");
    }
    let _ = writeln!(out, "    }}");
    let _ = writeln!(out, "    return 1;");
    let _ = writeln!(out, "}}\n");

    let _ = writeln!(out, "stock CompleteMissionStage(playerid, stageIdx, nextOverride = -2)");
    let _ = writeln!(out, "{{");
    let _ = writeln!(out, "    switch (stageIdx)");
    let _ = writeln!(out, "    {{");
    for (idx, st) in spec.stages.iter().enumerate() {
        let _ = writeln!(out, "        case {idx}:");
        let _ = writeln!(out, "        {{");
        if matches!(st.trigger, StageTrigger::EnterCheckpoint { .. }) {
            let _ = writeln!(out, "            DisablePlayerCheckpoint(playerid);");
        }
        emit_actions(
            &mut out,
            &st.on_complete,
            streamer,
            is_openmp,
            &key_object_idx,
            &key_actor_idx,
            "            ",
        );
        let default_next = st
            .next_stage
            .as_deref()
            .and_then(|nid| spec.stage_index(nid))
            .map(|n| n as i32)
            .unwrap_or(-1);
        let _ = writeln!(
            out,
            "            new target = (nextOverride != -2) ? nextOverride : {default_next};"
        );
        let _ = writeln!(out, "            if (target >= 0) EnterMissionStage(playerid, target);");
        let _ = writeln!(out, "            else {{");
        let _ = writeln!(out, "                gMissionStage[playerid] = MISSION_STAGE_NONE;");
        let _ = writeln!(
            out,
            "                SendClientMessage(playerid, 0x33FF66FF, \"[Mission] Completed: {}!\");",
            escape_pawn_string(&spec.title)
        );
        let _ = writeln!(out, "            }}");
        let _ = writeln!(out, "        }}");
    }
    let _ = writeln!(out, "    }}");
    let _ = writeln!(out, "    return 1;");
    let _ = writeln!(out, "}}\n");

    // Timer callback
    let _ = writeln!(out, "public OnMissionStageTimer(playerid, stageIdx)");
    let _ = writeln!(out, "{{");
    let _ = writeln!(out, "    gMissionTimer[playerid] = -1;");
    let _ = writeln!(out, "    if (gMissionStage[playerid] == stageIdx) CompleteMissionStage(playerid, stageIdx);");
    let _ = writeln!(out, "    return 1;");
    let _ = writeln!(out, "}}\n");

    // OnPlayerCommandText
    let _ = writeln!(out, "public OnPlayerCommandText(playerid, cmdtext[])");
    let _ = writeln!(out, "{{");
    let _ = writeln!(
        out,
        "    if (!strcmp(cmdtext, \"{}\", true))",
        escape_pawn_string(&start_cmd)
    );
    let _ = writeln!(out, "    {{");
    let _ = writeln!(
        out,
        "        SetPlayerPos(playerid, {:.4}, {:.4}, {:.4});",
        spec.start_position.x, spec.start_position.y, spec.start_position.z
    );
    let _ = writeln!(out, "        SetPlayerFacingAngle(playerid, {:.2});", spec.start_heading);
    if !spec.stages.is_empty() {
        let _ = writeln!(out, "        EnterMissionStage(playerid, 0);");
    }
    let _ = writeln!(out, "        return 1;");
    let _ = writeln!(out, "    }}");
    let _ = writeln!(out, "    if (!strcmp(cmdtext, \"/stopmission\", true))");
    let _ = writeln!(out, "    {{");
    let _ = writeln!(out, "        if (gMissionTimer[playerid] != -1) {{ KillTimer(gMissionTimer[playerid]); gMissionTimer[playerid] = -1; }}");
    let _ = writeln!(out, "        DisablePlayerCheckpoint(playerid);");
    let _ = writeln!(out, "        gMissionStage[playerid] = MISSION_STAGE_NONE;");
    let _ = writeln!(out, "        SendClientMessage(playerid, 0xFF6666FF, \"[Mission] Aborted.\");");
    let _ = writeln!(out, "        return 1;");
    let _ = writeln!(out, "    }}");

    for (idx, st) in spec.stages.iter().enumerate() {
        if let StageTrigger::Command { command } = &st.trigger {
            let cmd = if command.starts_with('/') {
                command.clone()
            } else {
                format!("/{command}")
            };
            let _ = writeln!(
                out,
                "    if (gMissionStage[playerid] == {idx} && !strcmp(cmdtext, \"{}\", true))",
                escape_pawn_string(&cmd)
            );
            let _ = writeln!(out, "    {{");
            let _ = writeln!(out, "        CompleteMissionStage(playerid, {idx});");
            let _ = writeln!(out, "        return 1;");
            let _ = writeln!(out, "    }}");
        }
    }
    let _ = writeln!(out, "    return 0;");
    let _ = writeln!(out, "}}\n");

    // OnPlayerEnterCheckpoint
    let _ = writeln!(out, "public OnPlayerEnterCheckpoint(playerid)");
    let _ = writeln!(out, "{{");
    for (idx, st) in spec.stages.iter().enumerate() {
        if matches!(st.trigger, StageTrigger::EnterCheckpoint { .. }) {
            let _ = writeln!(
                out,
                "    if (gMissionStage[playerid] == {idx}) {{ CompleteMissionStage(playerid, {idx}); return 1; }}"
            );
        }
    }
    let _ = writeln!(out, "    return 1;");
    let _ = writeln!(out, "}}\n");

    // Pickup callback
    let pickup_cb = if streamer {
        "OnPlayerPickUpDynamicPickup(playerid, STREAMER_TAG_PICKUP:pickupid)"
    } else {
        "OnPlayerPickUpPickup(playerid, pickupid)"
    };
    let _ = writeln!(out, "public {pickup_cb}");
    let _ = writeln!(out, "{{");
    for (idx, st) in spec.stages.iter().enumerate() {
        if let StageTrigger::Pickup { entity_key, .. } = &st.trigger {
            if let Some(k) = entity_key
                && let Some(&pidx) = key_pickup_idx.get(k)
            {
                let _ = writeln!(
                    out,
                    "    if (gMissionStage[playerid] == {idx} && pickupid == gFsPickups[{pidx}]) {{ CompleteMissionStage(playerid, {idx}); return 1; }}"
                );
            } else {
                let _ = writeln!(
                    out,
                    "    if (gMissionStage[playerid] == {idx}) {{ CompleteMissionStage(playerid, {idx}); return 1; }}"
                );
            }
        }
    }
    let _ = writeln!(out, "    return 1;");
    let _ = writeln!(out, "}}\n");

    // Key press callback for Actor interaction (F / Y)
    let key_sig = if is_openmp {
        "public OnPlayerKeyStateChange(playerid, KEY:newkeys, KEY:oldkeys)"
    } else {
        "public OnPlayerKeyStateChange(playerid, newkeys, oldkeys)"
    };
    let _ = writeln!(out, "{key_sig}");
    let _ = writeln!(out, "{{");
    let _ = writeln!(out, "    if ((newkeys & KEY_YES) || (newkeys & KEY_SECONDARY_ATTACK))");
    let _ = writeln!(out, "    {{");
    for (idx, st) in spec.stages.iter().enumerate() {
        if let StageTrigger::InteractActor {
            entity_key, radius, ..
        } = &st.trigger
            && let Some(pos) = crate::mission::resolve_entity_position(entity_key, spec, doc)
        {
            let _ = writeln!(
                out,
                "        if (gMissionStage[playerid] == {idx} && IsPlayerInRangeOfPoint(playerid, {radius:.2}, {:.4}, {:.4}, {:.4})) {{ CompleteMissionStage(playerid, {idx}); return 1; }}",
                pos.x, pos.y, pos.z
            );
        }
    }
    let _ = writeln!(out, "    }}");
    let _ = writeln!(out, "    return 1;");
    let _ = writeln!(out, "}}\n");

    // Vehicle entry callback
    let state_sig = if is_openmp {
        "public OnPlayerStateChange(playerid, PLAYER_STATE:newstate, PLAYER_STATE:oldstate)"
    } else {
        "public OnPlayerStateChange(playerid, newstate, oldstate)"
    };
    let _ = writeln!(out, "{state_sig}");
    let _ = writeln!(out, "{{");
    let _ = writeln!(out, "    if (newstate == PLAYER_STATE_DRIVER)");
    let _ = writeln!(out, "    {{");
    let _ = writeln!(out, "        new vid = GetPlayerVehicleID(playerid);");
    for (idx, st) in spec.stages.iter().enumerate() {
        if let StageTrigger::EnterVehicle {
            entity_key,
            model_id,
        } = &st.trigger
        {
            if let Some(k) = entity_key
                && let Some(&vidx) = key_vehicle_idx.get(k)
            {
                let _ = writeln!(
                    out,
                    "        if (gMissionStage[playerid] == {idx} && vid == gFsVehicles[{vidx}]) {{ CompleteMissionStage(playerid, {idx}); return 1; }}"
                );
            } else if let Some(mid) = model_id {
                let _ = writeln!(
                    out,
                    "        if (gMissionStage[playerid] == {idx} && GetVehicleModel(vid) == {mid}) {{ CompleteMissionStage(playerid, {idx}); return 1; }}"
                );
            } else {
                let _ = writeln!(
                    out,
                    "        if (gMissionStage[playerid] == {idx}) {{ CompleteMissionStage(playerid, {idx}); return 1; }}"
                );
            }
        }
    }
    let _ = writeln!(out, "    }}");
    let _ = writeln!(out, "    return 1;");
    let _ = writeln!(out, "}}\n");

    // Dialog response callback (with branch support!)
    let _ = writeln!(
        out,
        "public OnDialogResponse(playerid, dialogid, response, listitem, inputtext[])"
    );
    let _ = writeln!(out, "{{");
    for (idx, st) in spec.stages.iter().enumerate() {
        if let StageTrigger::DialogChoice {
            dialog_id,
            expected_button,
            listitem,
        } = &st.trigger
        {
            let _ = writeln!(
                out,
                "    if (gMissionStage[playerid] == {idx} && dialogid == {dialog_id})"
            );
            let _ = writeln!(out, "    {{");
            if !st.branches.is_empty() {
                for (bkey, target_id) in &st.branches {
                    if let Some(tidx) = spec.stage_index(target_id) {
                        if bkey == "cancel" {
                            let _ = writeln!(
                                out,
                                "        if (!response) {{ CompleteMissionStage(playerid, {idx}, {tidx}); return 1; }}"
                            );
                        } else if let Ok(li) = bkey.parse::<i32>() {
                            let _ = writeln!(
                                out,
                                "        if (response && listitem == {li}) {{ CompleteMissionStage(playerid, {idx}, {tidx}); return 1; }}"
                            );
                        }
                    }
                }
            }
            let cond = match (expected_button, listitem) {
                (0, _) => "!response".to_string(),
                (_, Some(li)) => format!("response && listitem == {li}"),
                (_, None) => "response".to_string(),
            };
            let _ = writeln!(
                out,
                "        if ({cond}) {{ CompleteMissionStage(playerid, {idx}); return 1; }}"
            );
            let _ = writeln!(out, "        return 1;");
            let _ = writeln!(out, "    }}");
        }
    }
    let _ = writeln!(out, "    return 0;");
    let _ = writeln!(out, "}}");

    out
}

#[allow(clippy::too_many_arguments)]
fn emit_actions(
    out: &mut String,
    actions: &[MissionAction],
    streamer: bool,
    is_openmp: bool,
    key_object_idx: &BTreeMap<String, usize>,
    key_actor_idx: &BTreeMap<String, usize>,
    indent: &str,
) {
    for act in actions {
        match act {
            MissionAction::SendMessage { color, text } => {
                let col = format_color_hex(color, "0x33CCFFAA");
                let _ = writeln!(
                    out,
                    "{indent}SendClientMessage(playerid, {col}, \"{}\");",
                    escape_pawn_string(text)
                );
            }
            MissionAction::GameText {
                text,
                duration_ms,
                style,
            } => {
                let _ = writeln!(
                    out,
                    "{indent}GameTextForPlayer(playerid, \"{}\", {duration_ms}, {style});",
                    escape_pawn_string(text)
                );
            }
            MissionAction::ShowDialog {
                dialog_id,
                style,
                title,
                body,
                button1,
                button2,
            } => {
                let _ = writeln!(
                    out,
                    "{indent}ShowPlayerDialog(playerid, {dialog_id}, {}, \"{}\", \"{}\", \"{}\", \"{}\");",
                    style.pawn_constant(),
                    escape_pawn_string(title),
                    escape_pawn_string(body),
                    escape_pawn_string(button1),
                    escape_pawn_string(button2)
                );
            }
            MissionAction::SetCheckpoint { position, radius } => {
                let _ = writeln!(
                    out,
                    "{indent}SetPlayerCheckpoint(playerid, {:.4}, {:.4}, {:.4}, {radius:.2});",
                    position.x, position.y, position.z
                );
            }
            MissionAction::DisableCheckpoint => {
                let _ = writeln!(out, "{indent}DisablePlayerCheckpoint(playerid);");
            }
            MissionAction::PlayActorAnim {
                entity_key,
                library,
                name,
                looped,
            } => {
                if let Some(&aidx) = key_actor_idx.get(entity_key) {
                    let fn_name = if streamer {
                        "ApplyDynamicActorAnimation"
                    } else {
                        "ApplyActorAnimation"
                    };
                    let (b_loop, b_false) = if is_openmp {
                        (if *looped { "true" } else { "false" }, "false")
                    } else {
                        (if *looped { "1" } else { "0" }, "0")
                    };
                    let _ = writeln!(
                        out,
                        "{indent}{fn_name}(gFsActors[{aidx}], \"{}\", \"{}\", 4.1, {b_loop}, {b_false}, {b_false}, {b_false}, 0);",
                        escape_pawn_string(library),
                        escape_pawn_string(name)
                    );
                }
            }
            MissionAction::MoveObject {
                entity_key,
                position,
                rotation,
                speed,
            } => {
                if let Some(&oidx) = key_object_idx.get(entity_key) {
                    let fn_name = if streamer {
                        "MoveDynamicObject"
                    } else {
                        "MoveObject"
                    };
                    let rot = rotation.unwrap_or_default();
                    let _ = writeln!(
                        out,
                        "{indent}{fn_name}(gFsObjects[{oidx}], {:.4}, {:.4}, {:.4}, {speed:.2}, {:.4}, {:.4}, {:.4});",
                        position.x, position.y, position.z, rot.x, rot.y, rot.z
                    );
                }
            }
            MissionAction::SetWeatherTime { hour, weather } => {
                let _ = writeln!(out, "{indent}SetPlayerTime(playerid, {hour}, 0);");
                let _ = writeln!(out, "{indent}SetPlayerWeather(playerid, {weather});");
            }
            MissionAction::GiveReward {
                money,
                score,
                message,
            } => {
                if *money != 0 {
                    let _ = writeln!(out, "{indent}GivePlayerMoney(playerid, {money});");
                }
                if *score != 0 {
                    let _ = writeln!(
                        out,
                        "{indent}SetPlayerScore(playerid, GetPlayerScore(playerid) + {score});"
                    );
                }
                if let Some(msg) = message {
                    let _ = writeln!(
                        out,
                        "{indent}SendClientMessage(playerid, 0x33FF66FF, \"{}\");",
                        escape_pawn_string(msg)
                    );
                }
            }
            MissionAction::SetCamera { position, target } => {
                let _ = writeln!(
                    out,
                    "{indent}SetPlayerCameraPos(playerid, {:.4}, {:.4}, {:.4});",
                    position.x, position.y, position.z
                );
                let _ = writeln!(
                    out,
                    "{indent}SetPlayerCameraLookAt(playerid, {:.4}, {:.4}, {:.4});",
                    target.x, target.y, target.z
                );
            }
            MissionAction::RestoreCamera => {
                let _ = writeln!(out, "{indent}SetCameraBehindPlayer(playerid);");
            }
            MissionAction::CompleteMission { summary } => {
                let _ = writeln!(out, "{indent}if (gMissionTimer[playerid] != -1) {{ KillTimer(gMissionTimer[playerid]); gMissionTimer[playerid] = -1; }}");
                let _ = writeln!(out, "{indent}DisablePlayerCheckpoint(playerid);");
                let _ = writeln!(out, "{indent}gMissionStage[playerid] = MISSION_STAGE_NONE;");
                if let Some(s) = summary {
                    let _ = writeln!(
                        out,
                        "{indent}GameTextForPlayer(playerid, \"~g~{}\", 4000, 3);",
                        escape_pawn_string(s)
                    );
                }
                let _ = writeln!(out, "{indent}return 1;");
            }
            MissionAction::FailMission { reason } => {
                let _ = writeln!(out, "{indent}if (gMissionTimer[playerid] != -1) {{ KillTimer(gMissionTimer[playerid]); gMissionTimer[playerid] = -1; }}");
                let _ = writeln!(out, "{indent}DisablePlayerCheckpoint(playerid);");
                let _ = writeln!(
                    out,
                    "{indent}SendClientMessage(playerid, 0xFF4444FF, \"[Mission Failed] {}\");",
                    escape_pawn_string(reason)
                );
                let _ = writeln!(out, "{indent}gMissionStage[playerid] = MISSION_STAGE_NONE;");
                let _ = writeln!(out, "{indent}return 1;");
            }
        }
    }
}

/// Static analyzer & importer for any SA-MP / open.mp Filterscript `.pwn` source.
pub fn analyze_filterscript(map_name: &str, source: &str) -> (MapDocument, FilterscriptAnalysis) {
    let parsed = parse_pawn(map_name, source);
    let mut includes = Vec::new();
    let mut callbacks = Vec::new();
    let mut commands_set = BTreeSet::new();
    let mut dialogs_set = BTreeSet::new();
    let mut timers = Vec::new();
    let mut is_filterscript = false;
    let mut brace_depth: i32 = 0;

    for raw in source.lines() {
        let line = raw.trim();
        if line.starts_with("//") {
            continue;
        }
        if line.contains("#define") && line.contains("FILTERSCRIPT") {
            is_filterscript = true;
        }
        if let Some(rest) = line.strip_prefix("#include") {
            let inc = rest
                .trim()
                .trim_matches(|c| c == '<' || c == '>' || c == '"')
                .to_string();
            if !inc.is_empty() {
                includes.push(inc);
            }
        }
        if let Some(rest) = line.strip_prefix("public ")
            && let Some(paren) = rest.find('(')
        {
            let name = rest[..paren].trim().to_string();
            if !name.is_empty() {
                callbacks.push(name);
            }
        }
        // Detect CMD:name / YCMD:name / strcmp(cmdtext, "/foo")
        if let Some(idx) = line.find("CMD:") {
            let after = &line[idx + 4..];
            if let Some(end) = after.find('(') {
                let name = after[..end].trim();
                if !name.is_empty() {
                    commands_set.insert(format!("/{name}"));
                }
            }
        }
        if line.contains("strcmp(")
            && let Some(q1) = line.find("\"/")
            && let Some(q2) = line[q1 + 1..].find('"')
        {
            commands_set.insert(line[q1 + 1..q1 + 1 + q2].to_string());
        }
        if let Some(idx) = line.find("ShowPlayerDialog(") {
            let after = &line[idx + "ShowPlayerDialog(".len()..];
            let mut parts = after.split(',');
            let _playerid = parts.next();
            if let Some(did) = parts.next()
                && let Ok(id) = did.trim().parse::<i32>()
            {
                dialogs_set.insert(id);
            }
        }
        if let Some(idx) = line.find("SetTimer")
            && let Some(q1) = line[idx..].find('"')
            && let Some(q2) = line[idx + q1 + 1..].find('"')
        {
            timers.push(line[idx + q1 + 1..idx + q1 + 1 + q2].to_string());
        }
        // Track brace balance outside quoted strings
        let mut in_str = false;
        let mut prev_esc = false;
        for ch in line.chars() {
            if ch == '"' && !prev_esc {
                in_str = !in_str;
            }
            if !in_str {
                if ch == '{' {
                    brace_depth += 1;
                } else if ch == '}' {
                    brace_depth -= 1;
                }
            }
            prev_esc = ch == '\\' && !prev_esc;
        }
    }

    let uses_streamer = includes.iter().any(|i| i.eq_ignore_ascii_case("streamer"))
        || source.contains("CreateDynamic");

    let mut entity_counts: BTreeMap<String, usize> = BTreeMap::new();
    for obj in parsed.document.objects() {
        *entity_counts.entry(obj.kind.as_str().into()).or_insert(0) += 1;
    }

    let mut diagnostics = Vec::new();
    if !is_filterscript {
        diagnostics.push(MissionDiagnostic {
            severity: DiagnosticSeverity::Warning,
            code: "missing_filterscript_define".into(),
            message: "Missing `#define FILTERSCRIPT` before includes.".into(),
            stage_id: None,
            entity_key: None,
        });
    }
    if brace_depth != 0 {
        diagnostics.push(MissionDiagnostic {
            severity: DiagnosticSeverity::Error,
            code: "unbalanced_braces".into(),
            message: format!("Unbalanced curly braces (net depth = {brace_depth})."),
            stage_id: None,
            entity_key: None,
        });
    }
    if !parsed.document.objects().is_empty()
        && !callbacks.iter().any(|c| c == "OnFilterScriptExit")
    {
        diagnostics.push(MissionDiagnostic {
            severity: DiagnosticSeverity::Warning,
            code: "missing_exit_cleanup".into(),
            message: "Filterscript creates map entities without `OnFilterScriptExit()` cleanup — `/rcon reloadfs` will leak entities.".into(),
            stage_id: None,
            entity_key: None,
        });
    }

    let analysis = FilterscriptAnalysis {
        is_filterscript,
        uses_streamer,
        includes,
        callbacks,
        commands: commands_set.into_iter().collect(),
        dialogs: dialogs_set.into_iter().collect(),
        timers,
        import_report: parsed.report,
        entity_counts,
        diagnostics,
    };

    (parsed.document, analysis)
}

/// Attempts to compile `pwn_path` with a local `pawncc` compiler if available and runnable on the host OS.
pub fn try_compile_pawncc(pwn_path: &Path, workspace_dir: Option<&Path>) -> PawnCompileResult {
    let mut candidates = Vec::new();
    if let Ok(env_path) = std::env::var("PAWNCC_PATH")
        && !env_path.trim().is_empty()
    {
        candidates.push(env_path);
    }
    if let Some(ws) = workspace_dir {
        candidates.push(ws.join("qawno/pawncc").to_string_lossy().into_owned());
        candidates.push(ws.join("pawno/pawncc").to_string_lossy().into_owned());
    }
    candidates.push("pawncc".into());

    let amx_path = pwn_path.with_extension("amx");
    let mut last_reason = "No runnable `pawncc` compiler found on PATH or workspace.".to_string();

    for compiler in candidates {
        let mut cmd = Command::new(&compiler);
        cmd.arg(pwn_path);
        cmd.arg(format!("-o{}", amx_path.display()));
        if let Some(ws) = workspace_dir {
            let inc = ws.join("qawno/include");
            if inc.is_dir() {
                cmd.arg(format!("-i{}", inc.display()));
            }
        }
        match cmd.output() {
            Ok(out) => {
                let stdout = String::from_utf8_lossy(&out.stdout).into_owned();
                let stderr = String::from_utf8_lossy(&out.stderr).into_owned();
                if out.status.success() {
                    return PawnCompileResult::Success {
                        compiler,
                        output_amx: amx_path.display().to_string(),
                        stdout,
                        stderr,
                    };
                }
                return PawnCompileResult::Failed {
                    compiler,
                    exit_code: out.status.code(),
                    stdout,
                    stderr,
                };
            }
            Err(e) => {
                last_reason = format!("Compiler `{compiler}` not runnable on this host: {e}");
            }
        }
    }

    PawnCompileResult::Unavailable {
        reason: last_reason,
    }
}
