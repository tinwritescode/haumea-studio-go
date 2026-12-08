use crate::game::GameMount;
use crate::mapcheck::{
    GroundStatus, MAX_GANGZONES, MAX_MAPICONS, MAX_NATIVE_OBJECTS, MAX_PICKUPS, MAX_VEHICLES,
    evaluate_ground_support,
};
use crate::math::Vec3;
use crate::mission::{
    DiagnosticSeverity, MissionAction, MissionSpec, StageTrigger, validate_mission,
};
use crate::scene::{ElementKind, MapDocument, PawnFormat};
use serde::{Deserialize, Serialize};
use std::collections::{BTreeMap, BTreeSet};
use std::fmt::Write;

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct BudgetMetric {
    pub kind: String,
    pub count: usize,
    pub limit: Option<usize>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct GroundingSummary {
    pub grounded: usize,
    pub floating: usize,
    pub buried: usize,
    pub no_ground: usize,
    pub exempt: usize,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ArchitectureSummary {
    pub map_name: String,
    pub format: PawnFormat,
    pub total_elements: usize,
    pub total_removals: usize,
    pub bounds_min: Option<[f64; 3]>,
    pub bounds_max: Option<[f64; 3]>,
    pub budgets: Vec<BudgetMetric>,
    pub grounding: GroundingSummary,
    pub mission_id: Option<String>,
    pub mission_title: Option<String>,
    pub stage_count: usize,
    pub shot_count: usize,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ArchitectureGroup {
    pub name: String,
    pub element_ids: Vec<u64>,
    pub counts_by_kind: BTreeMap<String, usize>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ArchitectureZone {
    pub id: String,
    pub name: String,
    pub role: String,
    pub description: String,
    pub center: [f64; 3],
    pub radius: f64,
    pub element_ids: Vec<u64>,
    pub groups: Vec<ArchitectureGroup>,
    pub warning_count: usize,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct FlowNode {
    pub id: String,
    pub kind: String,
    pub label: String,
    pub subtitle: String,
    pub zone: Option<String>,
    pub position: Option<[f64; 3]>,
    pub layer: usize,
    pub lane: usize,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct FlowEdge {
    pub from: String,
    pub to: String,
    pub label: String,
    pub kind: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ArchitectureIssue {
    pub severity: DiagnosticSeverity,
    pub code: String,
    pub message: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct SceneArchitecture {
    pub summary: ArchitectureSummary,
    pub zones: Vec<ArchitectureZone>,
    pub flow_nodes: Vec<FlowNode>,
    pub flow_edges: Vec<FlowEdge>,
    pub issues: Vec<ArchitectureIssue>,
    pub mermaid: String,
}

/// Computes the complete hierarchical Scene Architecture (Zones -> Groups -> Entities),
/// Mission Flow Graph, SA-MP limits & grounding health, diagnostics, and Mermaid diagram.
pub fn analyze_scene_architecture(
    doc: &MapDocument,
    mission: Option<&MissionSpec>,
    game: Option<&GameMount>,
) -> SceneArchitecture {
    let mut counts: BTreeMap<ElementKind, usize> = BTreeMap::new();
    let mut bmin = [f64::INFINITY; 3];
    let mut bmax = [f64::NEG_INFINITY; 3];
    let mut grounding = GroundingSummary {
        grounded: 0,
        floating: 0,
        buried: 0,
        no_ground: 0,
        exempt: 0,
    };
    let mut warned_ids = BTreeSet::new();

    for obj in doc.objects() {
        *counts.entry(obj.kind).or_insert(0) += 1;
        bmin[0] = bmin[0].min(obj.position.x);
        bmin[1] = bmin[1].min(obj.position.y);
        bmin[2] = bmin[2].min(obj.position.z);
        bmax[0] = bmax[0].max(obj.position.x);
        bmax[1] = bmax[1].max(obj.position.y);
        bmax[2] = bmax[2].max(obj.position.z);

        if let Some(g) = game {
            let eval = evaluate_ground_support(obj, doc.objects(), doc.removals(), g);
            match eval.status {
                GroundStatus::Grounded => grounding.grounded += 1,
                GroundStatus::Floating => {
                    grounding.floating += 1;
                    warned_ids.insert(obj.id);
                }
                GroundStatus::Buried => {
                    grounding.buried += 1;
                    warned_ids.insert(obj.id);
                }
                GroundStatus::NoGroundBelow => {
                    grounding.no_ground += 1;
                    warned_ids.insert(obj.id);
                }
                GroundStatus::Exempt => grounding.exempt += 1,
            }
        }
    }

    let obj_limit = if doc.format() == PawnFormat::Native {
        Some(MAX_NATIVE_OBJECTS)
    } else {
        None
    };
    let budgets = vec![
        BudgetMetric {
            kind: "object".into(),
            count: *counts.get(&ElementKind::Object).unwrap_or(&0),
            limit: obj_limit,
        },
        BudgetMetric {
            kind: "vehicle".into(),
            count: *counts.get(&ElementKind::Vehicle).unwrap_or(&0),
            limit: Some(MAX_VEHICLES),
        },
        BudgetMetric {
            kind: "actor".into(),
            count: *counts.get(&ElementKind::Actor).unwrap_or(&0)
                + *counts.get(&ElementKind::Npc).unwrap_or(&0),
            limit: Some(1000),
        },
        BudgetMetric {
            kind: "pickup".into(),
            count: *counts.get(&ElementKind::Pickup).unwrap_or(&0),
            limit: Some(MAX_PICKUPS),
        },
        BudgetMetric {
            kind: "label".into(),
            count: *counts.get(&ElementKind::Label).unwrap_or(&0),
            limit: Some(1024),
        },
        BudgetMetric {
            kind: "checkpoint".into(),
            count: *counts.get(&ElementKind::Checkpoint).unwrap_or(&0),
            limit: None,
        },
        BudgetMetric {
            kind: "mapicon".into(),
            count: *counts.get(&ElementKind::Mapicon).unwrap_or(&0),
            limit: Some(MAX_MAPICONS),
        },
        BudgetMetric {
            kind: "gangzone".into(),
            count: *counts.get(&ElementKind::Gangzone).unwrap_or(&0),
            limit: Some(MAX_GANGZONES),
        },
    ];

    // Build Zones: explicit MissionSpec zones first, then auto-groups for remaining objects
    let mut assigned = BTreeSet::new();
    let mut zones: Vec<ArchitectureZone> = Vec::new();

    if let Some(m) = mission {
        for z in &m.zones {
            let mut members = Vec::new();
            let mut group_map: BTreeMap<String, Vec<(u64, ElementKind)>> = BTreeMap::new();
            let mut warning_count = 0;

            for obj in doc.objects() {
                let explicit_zone = obj.extra.get("zone").map(String::as_str) == Some(z.id.as_str());
                let explicit_group = z
                    .group
                    .as_deref()
                    .is_some_and(|zg| obj.group.as_deref() == Some(zg));
                let in_radius =
                    (obj.position.x - z.center.x).hypot(obj.position.y - z.center.y) <= z.radius;
                if explicit_zone || explicit_group || in_radius {
                    assigned.insert(obj.id);
                    members.push(obj.id);
                    if warned_ids.contains(&obj.id) {
                        warning_count += 1;
                    }
                    let gname = obj
                        .group
                        .clone()
                        .unwrap_or_else(|| "ungrouped".into());
                    group_map.entry(gname).or_default().push((obj.id, obj.kind));
                }
            }
            zones.push(ArchitectureZone {
                id: z.id.clone(),
                name: z.name.clone(),
                role: z.role.clone(),
                description: z.description.clone(),
                center: [z.center.x, z.center.y, z.center.z],
                radius: z.radius,
                element_ids: members,
                groups: build_groups(group_map),
                warning_count,
            });
        }
    }

    // Group remaining unassigned objects by `group` (or "scene_root")
    let mut fallback_zones: BTreeMap<String, Vec<&crate::scene::PlacedObject>> = BTreeMap::new();
    for obj in doc.objects() {
        if !assigned.contains(&obj.id) {
            let key = obj
                .extra
                .get("zone")
                .cloned()
                .or_else(|| obj.group.clone())
                .unwrap_or_else(|| "scene_root".into());
            fallback_zones.entry(key).or_default().push(obj);
        }
    }

    for (zname, objs) in fallback_zones {
        let mut sum = Vec3::default();
        let mut warning_count = 0;
        let mut group_map: BTreeMap<String, Vec<(u64, ElementKind)>> = BTreeMap::new();
        for o in &objs {
            sum.x += o.position.x;
            sum.y += o.position.y;
            sum.z += o.position.z;
            if warned_ids.contains(&o.id) {
                warning_count += 1;
            }
            let gname = o.group.clone().unwrap_or_else(|| "default".into());
            group_map.entry(gname).or_default().push((o.id, o.kind));
        }
        let n = objs.len().max(1) as f64;
        let center = [sum.x / n, sum.y / n, sum.z / n];
        let radius = objs
            .iter()
            .map(|o| (o.position.x - center[0]).hypot(o.position.y - center[1]))
            .fold(10.0_f64, f64::max);
        zones.push(ArchitectureZone {
            id: format!("zone_{}", zname.to_ascii_lowercase().replace(' ', "_")),
            name: zname,
            role: "cluster".into(),
            description: "Auto-clustered from scene groups".into(),
            center,
            radius,
            element_ids: objs.iter().map(|o| o.id).collect(),
            groups: build_groups(group_map),
            warning_count,
        });
    }

    // Build Mission Flow Graph (DAG)
    let mut flow_nodes = Vec::new();
    let mut flow_edges = Vec::new();
    let mut issues = Vec::new();

    if let Some(m) = mission {
        for d in validate_mission(m, Some(doc)) {
            issues.push(ArchitectureIssue {
                severity: d.severity,
                code: d.code,
                message: d.message,
            });
        }

        flow_nodes.push(FlowNode {
            id: "mission_start".into(),
            kind: "start".into(),
            label: m.normalized_command(),
            subtitle: m.title.clone(),
            zone: m.zones.first().map(|z| z.id.clone()),
            position: Some([m.start_position.x, m.start_position.y, m.start_position.z]),
            layer: 0,
            lane: 0,
        });

        if let Some(first) = m.stages.first() {
            flow_edges.push(FlowEdge {
                from: "mission_start".into(),
                to: format!("stage:{}", first.id),
                label: "start".into(),
                kind: "transition".into(),
            });
        }

        for (idx, st) in m.stages.iter().enumerate() {
            let node_id = format!("stage:{}", st.id);
            let (trigger_label, pos, linked_entity) = match &st.trigger {
                StageTrigger::EnterCheckpoint { position, .. } => (
                    "checkpoint".into(),
                    Some([position.x, position.y, position.z]),
                    None,
                ),
                StageTrigger::Pickup {
                    entity_key,
                    position,
                    ..
                } => (
                    "pickup".into(),
                    position.map(|p| [p.x, p.y, p.z]),
                    entity_key.clone(),
                ),
                StageTrigger::InteractActor { entity_key, .. } => {
                    ("interact_actor".into(), None, Some(entity_key.clone()))
                }
                StageTrigger::EnterVehicle { entity_key, .. } => {
                    ("enter_vehicle".into(), None, entity_key.clone())
                }
                StageTrigger::Command { command } => (format!("cmd {command}"), None, None),
                StageTrigger::DialogChoice { dialog_id, .. } => {
                    (format!("dialog #{dialog_id}"), None, None)
                }
                StageTrigger::Timer { seconds } => (format!("timer {seconds:.1}s"), None, None),
            };
            let resolved_pos = pos.or_else(|| {
                linked_entity
                    .as_deref()
                    .and_then(|k| crate::mission::resolve_entity_position(k, m, doc))
                    .map(|p| [p.x, p.y, p.z])
            });

            flow_nodes.push(FlowNode {
                id: node_id.clone(),
                kind: "stage".into(),
                label: st.title.clone(),
                subtitle: format!("{trigger_label} — {}", st.objective),
                zone: st.zone.clone(),
                position: resolved_pos,
                layer: idx + 1,
                lane: 0,
            });

            if let Some(ref ek) = linked_entity {
                let ent_node_id = format!("entity:{ek}");
                if !flow_nodes.iter().any(|n| n.id == ent_node_id) {
                    flow_nodes.push(FlowNode {
                        id: ent_node_id.clone(),
                        kind: "entity".into(),
                        label: ek.clone(),
                        subtitle: "Linked mission entity".into(),
                        zone: st.zone.clone(),
                        position: resolved_pos,
                        layer: idx + 1,
                        lane: 1,
                    });
                }
                flow_edges.push(FlowEdge {
                    from: node_id.clone(),
                    to: ent_node_id,
                    label: trigger_label.clone(),
                    kind: "uses_entity".into(),
                });
            }

            for act in st.on_enter.iter().chain(st.on_complete.iter()) {
                if let MissionAction::MoveObject { entity_key, .. }
                | MissionAction::PlayActorAnim { entity_key, .. } = act
                {
                    let ent_node_id = format!("entity:{entity_key}");
                    if !flow_nodes.iter().any(|n| n.id == ent_node_id) {
                        flow_nodes.push(FlowNode {
                            id: ent_node_id.clone(),
                            kind: "entity".into(),
                            label: entity_key.clone(),
                            subtitle: "Action target".into(),
                            zone: st.zone.clone(),
                            position: crate::mission::resolve_entity_position(entity_key, m, doc)
                                .map(|p| [p.x, p.y, p.z]),
                            layer: idx + 1,
                            lane: 1,
                        });
                    }
                    flow_edges.push(FlowEdge {
                        from: node_id.clone(),
                        to: ent_node_id,
                        label: "act".into(),
                        kind: "uses_entity".into(),
                    });
                }
            }

            if let Some(ref next) = st.next_stage {
                flow_edges.push(FlowEdge {
                    from: node_id.clone(),
                    to: format!("stage:{next}"),
                    label: trigger_label.clone(),
                    kind: "transition".into(),
                });
            } else if st.branches.is_empty() {
                flow_edges.push(FlowEdge {
                    from: node_id.clone(),
                    to: "mission_complete".into(),
                    label: "complete".into(),
                    kind: "transition".into(),
                });
            }

            for (bkey, target) in &st.branches {
                flow_edges.push(FlowEdge {
                    from: node_id.clone(),
                    to: format!("stage:{target}"),
                    label: format!("choice:{bkey}"),
                    kind: "branch".into(),
                });
            }
        }

        flow_nodes.push(FlowNode {
            id: "mission_complete".into(),
            kind: "complete".into(),
            label: "Mission Passed".into(),
            subtitle: m.title.clone(),
            zone: None,
            position: None,
            layer: m.stages.len() + 1,
            lane: 0,
        });
    }

    if grounding.floating > 0 || grounding.buried > 0 || grounding.no_ground > 0 {
        issues.push(ArchitectureIssue {
            severity: DiagnosticSeverity::Warning,
            code: "grounding_warnings".into(),
            message: format!(
                "Grounding issues: {} floating, {} buried, {} unsupported.",
                grounding.floating, grounding.buried, grounding.no_ground
            ),
        });
    }

    let summary = ArchitectureSummary {
        map_name: doc.map_name().to_string(),
        format: doc.format(),
        total_elements: doc.objects().len(),
        total_removals: doc.removals().len(),
        bounds_min: (!doc.objects().is_empty()).then_some(bmin),
        bounds_max: (!doc.objects().is_empty()).then_some(bmax),
        budgets,
        grounding,
        mission_id: mission.map(|m| m.id.clone()),
        mission_title: mission.map(|m| m.title.clone()),
        stage_count: mission.map(|m| m.stages.len()).unwrap_or(0),
        shot_count: mission.map(|m| m.shots.len()).unwrap_or(0),
    };

    let mermaid = render_mermaid(&zones, &flow_nodes, &flow_edges);

    SceneArchitecture {
        summary,
        zones,
        flow_nodes,
        flow_edges,
        issues,
        mermaid,
    }
}

fn build_groups(map: BTreeMap<String, Vec<(u64, ElementKind)>>) -> Vec<ArchitectureGroup> {
    map.into_iter()
        .map(|(name, items)| {
            let mut counts_by_kind = BTreeMap::new();
            let mut element_ids = Vec::with_capacity(items.len());
            for (id, kind) in items {
                element_ids.push(id);
                *counts_by_kind.entry(kind.as_str().into()).or_insert(0) += 1;
            }
            ArchitectureGroup {
                name,
                element_ids,
                counts_by_kind,
            }
        })
        .collect()
}

fn mermaid_id(raw: &str) -> String {
    raw.chars()
        .map(|c| if c.is_ascii_alphanumeric() { c } else { '_' })
        .collect()
}

fn mermaid_label(raw: &str) -> String {
    raw.replace('"', "'").replace('\n', " ")
}

fn render_mermaid(
    zones: &[ArchitectureZone],
    nodes: &[FlowNode],
    edges: &[FlowEdge],
) -> String {
    let mut out = String::from("flowchart TD\n");
    for z in zones {
        let zid = mermaid_id(&z.id);
        let _ = writeln!(
            out,
            "    subgraph {zid}[\"Zone: {} ({} items)\"]",
            mermaid_label(&z.name),
            z.element_ids.len()
        );
        for g in &z.groups {
            let gid = format!("{zid}_{}", mermaid_id(&g.name));
            let _ = writeln!(
                out,
                "        {gid}[\"{} ({})\"]",
                mermaid_label(&g.name),
                g.element_ids.len()
            );
        }
        let _ = writeln!(out, "    end");
    }
    for n in nodes {
        let nid = mermaid_id(&n.id);
        let _ = writeln!(
            out,
            "    {nid}[\"{}: {}\"]",
            mermaid_label(&n.kind),
            mermaid_label(&n.label)
        );
    }
    for e in edges {
        let from = mermaid_id(&e.from);
        let to = mermaid_id(&e.to);
        let arrow = if e.kind == "uses_entity" { "-.->" } else { "-->" };
        let _ = writeln!(
            out,
            "    {from} {arrow}|\"{}\"| {to}",
            mermaid_label(&e.label)
        );
    }
    out
}
