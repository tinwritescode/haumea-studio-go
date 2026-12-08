use crate::game::GameMount;
use crate::math::{Vec3, rotation_degrees_to_basis};
use crate::scene::{ElementKind, MapDocument, PawnFormat, PlacedObject, RemovedBuilding};
use serde::{Deserialize, Serialize};

pub const SA_MP_WORLD_BOUND: f64 = 20_000.0;
pub const MAX_NATIVE_OBJECTS: usize = 1000;
pub const MAX_VEHICLES: usize = 2000;
pub const MAX_PICKUPS: usize = 4096;
pub const MAX_GANGZONES: usize = 1024;
pub const MAX_MAPICONS: usize = 100;

/// Maximum vertical air gap (meters) above a support surface before flagging an element as floating.
pub const FLOATING_THRESHOLD_M: f64 = 0.22;
/// Maximum vertical penetration (meters) below a support surface before flagging an element as buried.
pub const BURIED_THRESHOLD_M: f64 = -0.35;

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum CheckSeverity {
    Error,
    Warning,
    Note,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct MapCheckItem {
    pub severity: CheckSeverity,
    pub category: String,
    pub text: String,
    pub instance_ids: Vec<u64>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct MapCheckReport {
    pub format: PawnFormat,
    pub errors: usize,
    pub warnings: usize,
    pub items: Vec<MapCheckItem>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum GroundStatus {
    Grounded,
    Floating,
    Buried,
    NoGroundBelow,
    Exempt,
}

#[derive(Debug, Clone, Copy, Serialize, Deserialize)]
pub struct GroundSupportEval {
    pub status: GroundStatus,
    pub clearance: f64,
    pub support_z: Option<f64>,
    pub suggested_z: Option<f64>,
    pub explicitly_floating: bool,
}

/// Returns true if the element explicitly declares that it does NOT need to touch the ground
/// (`extra["allow_floating"]` is truthy or `extra["grounded"]` is falsy).
pub fn is_explicitly_floating(obj: &PlacedObject) -> bool {
    if let Some(v) = obj.extra.get("allow_floating")
        && matches!(
            v.trim().to_ascii_lowercase().as_str(),
            "1" | "true" | "yes" | "on"
        )
    {
        return true;
    }
    if let Some(v) = obj.extra.get("grounded")
        && matches!(
            v.trim().to_ascii_lowercase().as_str(),
            "0" | "false" | "no" | "off"
        )
    {
        return true;
    }
    false
}

/// Returns true if this element kind/model is naturally exempt from ground contact (3D text labels,
/// map icons, sounds, areas, pathpoints, hanging SA-MP light bulbs, or explicit `allow_floating`).
pub fn is_ground_exempt(obj: &PlacedObject) -> bool {
    if is_explicitly_floating(obj) {
        return true;
    }
    if matches!(
        obj.kind,
        ElementKind::Label
            | ElementKind::Mapicon
            | ElementKind::Sound
            | ElementKind::Area
            | ElementKind::Pathpoint
            | ElementKind::Gangzone
    ) {
        return true;
    }
    // Direct floating SA-MP point-light bulbs are intentionally placed in mid-air
    obj.kind == ElementKind::Object && matches!(obj.model_id, 19281..=19284 | 19295..=19298)
}

/// Returns the expected distance from the element's origin `position.z` down to its ground contact point.
pub fn element_ground_offset(obj: &PlacedObject, game: &GameMount) -> f64 {
    match obj.kind {
        ElementKind::Actor | ElementKind::Npc | ElementKind::Class => 1.0,
        ElementKind::Vehicle => game
            .get_collision(obj.model_id)
            .map(|c| c.ground_offset())
            .filter(|&o| o > 0.05)
            .unwrap_or(0.75),
        ElementKind::Checkpoint => 0.0,
        _ => game
            .get_collision(obj.model_id)
            .map(|c| c.ground_offset())
            .unwrap_or(0.0),
    }
}

/// Evaluates whether `obj` rests cleanly on GTA world collision or another placed object's surface.
pub fn evaluate_ground_support(
    obj: &PlacedObject,
    all_objects: &[PlacedObject],
    removals: &[RemovedBuilding],
    game: &GameMount,
) -> GroundSupportEval {
    let explicitly_floating = is_explicitly_floating(obj);
    if is_ground_exempt(obj) {
        return GroundSupportEval {
            status: GroundStatus::Exempt,
            clearance: 0.0,
            support_z: None,
            suggested_z: None,
            explicitly_floating,
        };
    }

    let offset = element_ground_offset(obj, game);
    let bottom_z = obj.position.z - offset;
    let probe_top = bottom_z + 0.65;
    let probe_bottom = bottom_z - 120.0;
    let ray_start = Vec3::new(obj.position.x, obj.position.y, probe_top);
    let ray_end = Vec3::new(obj.position.x, obj.position.y, probe_bottom);

    let mut best_support_z: Option<f64> = None;

    // 1. Check removal-filtered GTA world collision directly below
    if let Some(hit) = game.raycast_world_filtered(ray_start, ray_end, removals, None) {
        best_support_z = Some(hit.hit.point.z);
    } else if let Some((gz, _)) =
        game.ground_z_at_filtered(obj.position.x, obj.position.y, obj.position.z, removals)
    {
        best_support_z = Some(gz);
    }

    // 2. Check other placed objects (e.g. tables, floors, custom platforms) so stacked props pass!
    let dir = Vec3::new(0.0, 0.0, -1.0);
    let max_t = probe_top - probe_bottom;
    for other in all_objects {
        if other.id == obj.id || other.kind != ElementKind::Object {
            continue;
        }
        // Quick XY proximity reject before local raycast
        if (other.position.x - obj.position.x).abs() > 35.0
            || (other.position.y - obj.position.y).abs() > 35.0
        {
            continue;
        }
        let Some(col) = game.get_collision(other.model_id) else {
            continue;
        };
        let basis = rotation_degrees_to_basis(other.rotation);
        let rel = Vec3::new(
            ray_start.x - other.position.x,
            ray_start.y - other.position.y,
            ray_start.z - other.position.z,
        );
        let local_origin = Vec3::new(
            rel.x * basis.right.x + rel.y * basis.right.y + rel.z * basis.right.z,
            rel.x * basis.up.x + rel.y * basis.up.y + rel.z * basis.up.z,
            rel.x * basis.at.x + rel.y * basis.at.y + rel.z * basis.at.z,
        );
        let local_dir = Vec3::new(
            dir.x * basis.right.x + dir.y * basis.right.y + dir.z * basis.right.z,
            dir.x * basis.up.x + dir.y * basis.up.y + dir.z * basis.up.z,
            dir.x * basis.at.x + dir.y * basis.at.y + dir.z * basis.at.z,
        );
        if let Some(hit) = col.raycast_local(local_origin, local_dir, max_t) {
            let hit_z = probe_top - hit.t;
            best_support_z = Some(best_support_z.map_or(hit_z, |prev| prev.max(hit_z)));
        }
    }

    let Some(support_z) = best_support_z else {
        return GroundSupportEval {
            status: GroundStatus::NoGroundBelow,
            clearance: 0.0,
            support_z: None,
            suggested_z: None,
            explicitly_floating: false,
        };
    };

    let clearance = bottom_z - support_z;
    let suggested_z = support_z + offset;
    let status = if clearance > FLOATING_THRESHOLD_M {
        GroundStatus::Floating
    } else if clearance < BURIED_THRESHOLD_M {
        GroundStatus::Buried
    } else {
        GroundStatus::Grounded
    };

    GroundSupportEval {
        status,
        clearance,
        support_z: Some(support_z),
        suggested_z: Some(suggested_z),
        explicitly_floating: false,
    }
}

pub fn run_map_check(doc: &MapDocument, game: Option<&GameMount>) -> MapCheckReport {
    let mut items = Vec::new();
    let mut object_ids = Vec::new();
    let mut vehicle_ids = Vec::new();
    let mut pickup_ids = Vec::new();
    let mut gangzone_ids = Vec::new();
    let mut mapicon_ids = Vec::new();
    let mut checkpoint_ids = Vec::new();

    let all_objects = doc.objects();
    let removals = doc.removals();

    for obj in all_objects {
        match obj.kind {
            ElementKind::Object => object_ids.push(obj.id),
            ElementKind::Vehicle => vehicle_ids.push(obj.id),
            ElementKind::Pickup => pickup_ids.push(obj.id),
            ElementKind::Gangzone => gangzone_ids.push(obj.id),
            ElementKind::Mapicon => mapicon_ids.push(obj.id),
            ElementKind::Checkpoint => checkpoint_ids.push(obj.id),
            _ => {}
        }

        // Coordinate validity & bounds
        if !obj.position.x.is_finite()
            || !obj.position.y.is_finite()
            || !obj.position.z.is_finite()
        {
            items.push(MapCheckItem {
                severity: CheckSeverity::Error,
                category: "position".into(),
                text: format!("Element #{} has non-finite coordinates.", obj.id),
                instance_ids: vec![obj.id],
            });
            continue;
        } else if obj.position.x.abs() > SA_MP_WORLD_BOUND
            || obj.position.y.abs() > SA_MP_WORLD_BOUND
        {
            items.push(MapCheckItem {
                severity: CheckSeverity::Warning,
                category: "position".into(),
                text: format!(
                    "Element #{} is outside the SA-MP world boundary (±20,000).",
                    obj.id
                ),
                instance_ids: vec![obj.id],
            });
        }

        // Unknown model check & ground contact validation when game directory is mounted
        if let Some(mount) = game {
            if matches!(obj.kind, ElementKind::Object | ElementKind::Vehicle)
                && obj.model_id >= 0
                && mount.get_model(obj.model_id).is_none()
            {
                items.push(MapCheckItem {
                    severity: CheckSeverity::Warning,
                    category: "model".into(),
                    text: format!(
                        "Element #{} references model {} not found in loaded IDE files.",
                        obj.id, obj.model_id
                    ),
                    instance_ids: vec![obj.id],
                });
            }

            let eval = evaluate_ground_support(obj, all_objects, removals, mount);
            match eval.status {
                GroundStatus::Floating => {
                    items.push(MapCheckItem {
                        severity: CheckSeverity::Warning,
                        category: "grounding".into(),
                        text: format!(
                            "Element #{} ({} #{}) is floating +{:.2}m above ground (snap to ground or set allow_floating=1).",
                            obj.id,
                            obj.kind.as_str(),
                            obj.model_id,
                            eval.clearance
                        ),
                        instance_ids: vec![obj.id],
                    });
                }
                GroundStatus::Buried => {
                    items.push(MapCheckItem {
                        severity: CheckSeverity::Warning,
                        category: "grounding".into(),
                        text: format!(
                            "Element #{} ({} #{}) is buried {:.2}m below ground (snap to ground or set allow_floating=1).",
                            obj.id,
                            obj.kind.as_str(),
                            obj.model_id,
                            -eval.clearance
                        ),
                        instance_ids: vec![obj.id],
                    });
                }
                GroundStatus::NoGroundBelow => {
                    items.push(MapCheckItem {
                        severity: CheckSeverity::Warning,
                        category: "grounding".into(),
                        text: format!(
                            "Element #{} ({} #{}) has no ground/support surface below it (set allow_floating=1 if intentional).",
                            obj.id,
                            obj.kind.as_str(),
                            obj.model_id
                        ),
                        instance_ids: vec![obj.id],
                    });
                }
                GroundStatus::Grounded | GroundStatus::Exempt => {}
            }
        }
    }

    if doc.format() == PawnFormat::Native && object_ids.len() > MAX_NATIVE_OBJECTS {
        items.push(MapCheckItem {
            severity: CheckSeverity::Error,
            category: "limits".into(),
            text: format!(
                "Native format supports at most {MAX_NATIVE_OBJECTS} objects (found {}); switch to streamer format.",
                object_ids.len()
            ),
            instance_ids: object_ids.iter().copied().take(16).collect(),
        });
    }

    if vehicle_ids.len() > MAX_VEHICLES {
        items.push(MapCheckItem {
            severity: CheckSeverity::Error,
            category: "limits".into(),
            text: format!(
                "SA-MP / open.mp supports at most {MAX_VEHICLES} vehicles (found {}).",
                vehicle_ids.len()
            ),
            instance_ids: vehicle_ids.iter().copied().take(16).collect(),
        });
    }

    if pickup_ids.len() > MAX_PICKUPS {
        items.push(MapCheckItem {
            severity: CheckSeverity::Error,
            category: "limits".into(),
            text: format!(
                "Pickup count {} exceeds limit {MAX_PICKUPS}.",
                pickup_ids.len()
            ),
            instance_ids: pickup_ids.iter().copied().take(16).collect(),
        });
    }

    if gangzone_ids.len() > MAX_GANGZONES {
        items.push(MapCheckItem {
            severity: CheckSeverity::Error,
            category: "limits".into(),
            text: format!(
                "GangZone count {} exceeds limit {MAX_GANGZONES}.",
                gangzone_ids.len()
            ),
            instance_ids: gangzone_ids.iter().copied().take(16).collect(),
        });
    }

    if doc.format() == PawnFormat::Native && mapicon_ids.len() > MAX_MAPICONS {
        items.push(MapCheckItem {
            severity: CheckSeverity::Warning,
            category: "limits".into(),
            text: format!(
                "Native map icons are capped at {MAX_MAPICONS} per player (found {}).",
                mapicon_ids.len()
            ),
            instance_ids: mapicon_ids.iter().copied().take(16).collect(),
        });
    }

    if doc.format() == PawnFormat::Native && !checkpoint_ids.is_empty() {
        items.push(MapCheckItem {
            severity: CheckSeverity::Error,
            category: "checkpoints".into(),
            text: "Dynamic checkpoints require streamer format (CreateDynamicCP / CreateDynamicRaceCP).".into(),
            instance_ids: checkpoint_ids,
        });
    }

    items.sort_by_key(|i| match i.severity {
        CheckSeverity::Error => 0u8,
        CheckSeverity::Warning => 1,
        CheckSeverity::Note => 2,
    });

    let errors = items
        .iter()
        .filter(|i| i.severity == CheckSeverity::Error)
        .count();
    let warnings = items
        .iter()
        .filter(|i| i.severity == CheckSeverity::Warning)
        .count();

    MapCheckReport {
        format: doc.format(),
        errors,
        warnings,
        items,
    }
}
