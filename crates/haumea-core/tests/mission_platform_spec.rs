use haumea_core::architecture::analyze_scene_architecture;
use haumea_core::filterscript::{analyze_filterscript, generate_filterscript};
use haumea_core::math::{RotationDegrees, Vec3};
use haumea_core::mission::{
    CameraEasing, CameraKeyframe, CameraShot, DialogStyle, FilterscriptRuntime, MissionAction,
    MissionEntitySpec, MissionEnvironment, MissionSpec, MissionStage, SceneZone, StageTrigger,
    sync_mission_entities_to_document, validate_mission,
};
use haumea_core::playtest::{PlayInput, PlaytestAssertion, PlaytestScript, run_playtest_script};
use haumea_core::scene::{ElementKind, MapDocument, PawnFormat};
use std::collections::BTreeMap;

fn sample_grove_mission() -> MissionSpec {
    let mut branches = BTreeMap::new();
    branches.insert("0".into(), "pickup_package".into());
    branches.insert("1".into(), "drive_delivery".into());

    MissionSpec {
        id: "grove_express".into(),
        title: "Grove Express Delivery".into(),
        description: "Talk to Sweet, pick a route, grab the package, drive the Infernus to the checkpoint.".into(),
        author: "Haumea Test".into(),
        command: "/groveexpress".into(),
        format: PawnFormat::Streamer,
        target_runtime: FilterscriptRuntime::OpenMp,
        start_position: Vec3::new(2492.0, -1668.0, 13.34),
        start_heading: 90.0,
        player_skin: 105,
        environment: Some(MissionEnvironment {
            hour: 18,
            minute: 0,
            weather: 1,
        }),
        zones: vec![
            SceneZone {
                id: "grove_hub".into(),
                name: "Grove Street Hub".into(),
                role: "briefing".into(),
                center: Vec3::new(2495.0, -1670.0, 13.34),
                radius: 30.0,
                group: Some("GroveHub".into()),
                description: "Mission briefing & vehicle spawn".into(),
            },
            SceneZone {
                id: "dropoff".into(),
                name: "Idlewood Dropoff".into(),
                role: "objective".into(),
                center: Vec3::new(2520.0, -1670.0, 13.34),
                radius: 20.0,
                group: Some("Dropoff".into()),
                description: "Final delivery zone".into(),
            },
        ],
        entities: vec![
            MissionEntitySpec {
                key: "boss_actor".into(),
                kind: ElementKind::Actor,
                model_id: 270,
                position: Vec3::new(2495.0, -1668.0, 13.34),
                rotation: RotationDegrees::new(0.0, 0.0, 180.0),
                draw_distance: 300.0,
                stream_distance: 300.0,
                world_id: -1,
                interior_id: 0,
                label: Some("Sweet".into()),
                group: Some("GroveHub".into()),
                zone: Some("grove_hub".into()),
                snap_to_ground: false,
                materials: Vec::new(),
                extra: BTreeMap::new(),
            },
            MissionEntitySpec {
                key: "cargo_pickup".into(),
                kind: ElementKind::Pickup,
                model_id: 1279,
                position: Vec3::new(2502.0, -1668.0, 13.34),
                rotation: RotationDegrees::default(),
                draw_distance: 200.0,
                stream_distance: 200.0,
                world_id: -1,
                interior_id: 0,
                label: Some("Parcel".into()),
                group: Some("GroveHub".into()),
                zone: Some("grove_hub".into()),
                snap_to_ground: false,
                materials: Vec::new(),
                extra: BTreeMap::new(),
            },
            MissionEntitySpec {
                key: "getaway_car".into(),
                kind: ElementKind::Vehicle,
                model_id: 411,
                position: Vec3::new(2506.0, -1668.0, 13.34),
                rotation: RotationDegrees::new(0.0, 0.0, 270.0),
                draw_distance: 300.0,
                stream_distance: 300.0,
                world_id: -1,
                interior_id: 0,
                label: Some("Infernus".into()),
                group: Some("GroveHub".into()),
                zone: Some("grove_hub".into()),
                snap_to_ground: false,
                materials: Vec::new(),
                extra: BTreeMap::from([("plate".into(), "GROVE-01".into())]),
            },
        ],
        stages: vec![
            MissionStage {
                id: "briefing".into(),
                title: "Talk to Sweet".into(),
                objective: "Approach Sweet and press F/E.".into(),
                zone: Some("grove_hub".into()),
                trigger: StageTrigger::InteractActor {
                    entity_key: "boss_actor".into(),
                    radius: 4.0,
                    prompt: "Press F to talk to Sweet".into(),
                },
                on_enter: vec![MissionAction::PlayActorAnim {
                    entity_key: "boss_actor".into(),
                    library: "PED".into(),
                    name: "IDLE_chat".into(),
                    looped: true,
                }],
                on_complete: vec![MissionAction::ShowDialog {
                    dialog_id: 901,
                    style: DialogStyle::List,
                    title: "Choose Route".into(),
                    body: "Full Cargo Run (+$5000)\nExpress Skip (+$2000)".into(),
                    button1: "Select".into(),
                    button2: "Cancel".into(),
                }],
                next_stage: Some("choose_route".into()),
                branches: BTreeMap::new(),
            },
            MissionStage {
                id: "choose_route".into(),
                title: "Select Delivery Route".into(),
                objective: "Pick a route from the dialog.".into(),
                zone: Some("grove_hub".into()),
                trigger: StageTrigger::DialogChoice {
                    dialog_id: 901,
                    expected_button: 1,
                    listitem: None,
                },
                on_enter: Vec::new(),
                on_complete: Vec::new(),
                next_stage: Some("pickup_package".into()),
                branches,
            },
            MissionStage {
                id: "pickup_package".into(),
                title: "Collect Cargo".into(),
                objective: "Pick up the parcel on Grove Street.".into(),
                zone: Some("grove_hub".into()),
                trigger: StageTrigger::Pickup {
                    entity_key: Some("cargo_pickup".into()),
                    position: None,
                    radius: 2.5,
                },
                on_enter: Vec::new(),
                on_complete: vec![MissionAction::SendMessage {
                    color: "0x33CCFFFF".into(),
                    text: "Cargo secured! Grab the Infernus.".into(),
                }],
                next_stage: Some("enter_car".into()),
                branches: BTreeMap::new(),
            },
            MissionStage {
                id: "enter_car".into(),
                title: "Board the Infernus".into(),
                objective: "Get into the parked Infernus.".into(),
                zone: Some("grove_hub".into()),
                trigger: StageTrigger::EnterVehicle {
                    entity_key: Some("getaway_car".into()),
                    model_id: Some(411),
                },
                on_enter: Vec::new(),
                on_complete: Vec::new(),
                next_stage: Some("drive_delivery".into()),
                branches: BTreeMap::new(),
            },
            MissionStage {
                id: "drive_delivery".into(),
                title: "Deliver to Dropoff".into(),
                objective: "Drive to the Idlewood checkpoint.".into(),
                zone: Some("dropoff".into()),
                trigger: StageTrigger::EnterCheckpoint {
                    position: Vec3::new(2520.0, -1668.0, 13.34),
                    radius: 4.0,
                    race: false,
                },
                on_enter: Vec::new(),
                on_complete: vec![MissionAction::GiveReward {
                    money: 5000,
                    score: 10,
                    message: Some("Delivered! Reward: $5,000".into()),
                }],
                next_stage: None,
                branches: BTreeMap::new(),
            },
        ],
        shots: vec![CameraShot {
            id: "intro_pan".into(),
            name: "Grove Street Intro".into(),
            fps: 12,
            keyframes: vec![
                CameraKeyframe {
                    time_sec: 0.0,
                    position: [2482.0, -1680.0, 18.0],
                    target: [2496.0, -1668.0, 14.0],
                    fov: 60.0,
                    follow: None,
                    easing: CameraEasing::Smoothstep,
                    caption: Some("Grove Express".into()),
                },
                CameraKeyframe {
                    time_sec: 1.5,
                    position: [2512.0, -1682.0, 19.0],
                    target: [2502.0, -1668.0, 14.0],
                    fov: 56.0,
                    follow: None,
                    easing: CameraEasing::Smoothstep,
                    caption: Some("Ready for launch".into()),
                },
            ],
        }],
        custom_pawn_hooks: BTreeMap::new(),
        tags: vec!["delivery".into(), "grove".into()],
    }
}

#[test]
fn mission_validation_sync_filterscript_and_playtest_end_to_end() {
    let spec = sample_grove_mission();
    let mut doc = MapDocument::new("grove_express", PawnFormat::Streamer);
    let mapping = sync_mission_entities_to_document(&spec, &mut doc, None, true);
    assert_eq!(mapping.len(), 3);
    assert_eq!(doc.objects().len(), 3);

    let diags = validate_mission(&spec, Some(&doc));
    assert!(diags.is_empty(), "expected clean validation, got: {diags:?}");

    // Generate Filterscript & analyze it back!
    let pwn = generate_filterscript(&spec, &doc);
    assert!(pwn.contains("#define FILTERSCRIPT"));
    assert!(pwn.contains("#include <open.mp>"));
    assert!(pwn.contains("#include <streamer>"));
    assert!(pwn.contains("public OnFilterScriptInit()"));
    assert!(pwn.contains("public OnFilterScriptExit()"));
    assert!(pwn.contains("CreateDynamicActor(270,"));
    assert!(pwn.contains("CreateDynamicPickup(1279,"));
    assert!(pwn.contains("CreateVehicle(411,"));
    assert!(pwn.contains("if (!strcmp(cmdtext, \"/groveexpress\", true))"));
    assert!(pwn.contains("ShowPlayerDialog(playerid, 901, DIALOG_STYLE_LIST"));
    assert!(pwn.contains("GivePlayerMoney(playerid, 5000);"));

    let (reimported_doc, analysis) = analyze_filterscript("grove_express", &pwn);
    assert!(analysis.is_filterscript);
    assert!(analysis.uses_streamer);
    assert!(analysis.commands.iter().any(|c| c == "/groveexpress"));
    assert!(analysis.dialogs.contains(&901));
    assert!(
        analysis.diagnostics.is_empty(),
        "generated filterscript should have 0 static diagnostics, got: {:?}",
        analysis.diagnostics
    );
    assert_eq!(reimported_doc.objects().len(), 3);

    // Run autonomous Playtest through all 5 stages!
    let script = PlaytestScript {
        auto_start_command: true,
        steps: vec![
            PlayInput::MoveTo {
                target: Vec3::new(2495.0, -1668.0, 13.34),
                speed: Some(6.0),
                max_sec: 10.0,
            },
            PlayInput::Interact,
            PlayInput::DialogRespond {
                button: 1,
                listitem: 0,
                input_text: String::new(),
            },
            PlayInput::MoveTo {
                target: Vec3::new(2502.0, -1668.0, 13.34),
                speed: Some(6.0),
                max_sec: 10.0,
            },
            PlayInput::MoveTo {
                target: Vec3::new(2506.0, -1668.0, 13.34),
                speed: Some(6.0),
                max_sec: 10.0,
            },
            PlayInput::EnterVehicle {
                entity_key: Some("getaway_car".into()),
            },
            PlayInput::MoveTo {
                target: Vec3::new(2520.0, -1668.0, 13.34),
                speed: Some(15.0),
                max_sec: 10.0,
            },
        ],
        assertions: vec![
            PlaytestAssertion::DialogShown { dialog_id: 901 },
            PlaytestAssertion::StageReached {
                stage_id: "pickup_package".into(),
            },
            PlaytestAssertion::InVehicle,
            PlaytestAssertion::ChatContains {
                substring: "Cargo secured".into(),
            },
            PlaytestAssertion::MoneyAtLeast { amount: 5000 },
            PlaytestAssertion::ScoreAtLeast { amount: 10 },
            PlaytestAssertion::MissionCompleted,
            PlaytestAssertion::MaxCollisionBlocks { max: 0 },
        ],
    };

    let report = run_playtest_script(&script, &spec, &doc, None);
    assert!(
        report.passed,
        "playtest should pass all assertions: {:#?}",
        report.assertions
    );
    assert!(report.final_state.replay_frames.len() >= 10);

    // Scene Architecture analysis & Mermaid diagram
    let arch = analyze_scene_architecture(&doc, Some(&spec), None);
    assert_eq!(arch.summary.total_elements, 3);
    assert_eq!(arch.summary.stage_count, 5);
    assert_eq!(arch.zones.len(), 2);
    assert!(arch.flow_nodes.len() >= 7);
    assert!(arch.mermaid.contains("flowchart TD"));
    assert!(arch.mermaid.contains("Grove Street Hub"));
    assert!(arch.mermaid.contains("stage_drive_delivery"));
}

#[test]
fn mission_validation_catches_broken_references_and_unreachable_stages() {
    let mut spec = sample_grove_mission();
    spec.stages[0].next_stage = Some("nonexistent_stage".into());
    spec.stages[0].trigger = StageTrigger::InteractActor {
        entity_key: "ghost_actor".into(),
        radius: 3.0,
        prompt: "Talk".into(),
    };
    let diags = validate_mission(&spec, None);
    assert!(diags.iter().any(|d| d.code == "broken_next_stage"));
    assert!(diags.iter().any(|d| d.code == "missing_entity_ref"));
    assert!(diags.iter().any(|d| d.code == "unreachable_stage"));
}

#[test]
fn playtest_diagonal_move_vector_uses_true_euclidean_length() {
    let spec = sample_grove_mission();
    let mut doc = MapDocument::new("diag", PawnFormat::Streamer);
    let mut session = haumea_core::playtest::PlaySession::start(Some(&spec), &doc, None);
    let start = session.player_pos;
    session.apply_input(
        PlayInput::MoveVector {
            dx: 1.0,
            dy: 1.0,
            sprint: false,
            dt: 0.5,
        },
        Some(&spec),
        &mut doc,
        None,
    );
    let moved = (session.player_pos.x - start.x).hypot(session.player_pos.y - start.y);
    // Walk speed is 4.6 m/s * 0.5s = 2.3m regardless of diagonal direction
    assert!((moved - 2.3).abs() < 1e-4, "expected 2.3m diagonal walk, got {moved}");
}

#[test]
fn filterscript_native_samp_and_terminal_actions_emit_valid_pawn() {
    let mut spec = sample_grove_mission();
    spec.format = PawnFormat::Native;
    spec.target_runtime = FilterscriptRuntime::Samp;
    spec.entities.push(MissionEntitySpec {
        key: "sign_board".into(),
        kind: ElementKind::Object,
        model_id: 19353,
        position: Vec3::new(2494.0, -1669.0, 14.0),
        rotation: RotationDegrees::default(),
        draw_distance: 200.0,
        stream_distance: 200.0,
        world_id: -1,
        interior_id: -1,
        label: Some("Sign".into()),
        group: None,
        zone: None,
        snap_to_ground: false,
        materials: vec![haumea_core::scene::MaterialOverride::Text {
            slot: 0,
            text: "GROVE".into(),
            material_size: 90,
            font_face: "Arial".into(),
            font_size: 24,
            bold: true,
            font_color_argb: 0xFFFFFFFF,
            back_color_argb: 0xFF000000,
            alignment: 1,
        }],
        extra: BTreeMap::new(),
    });
    spec.stages[0].on_complete.push(MissionAction::FailMission {
        reason: "Busted".into(),
    });

    let mut doc = MapDocument::new("samp_native", PawnFormat::Native);
    sync_mission_entities_to_document(&spec, &mut doc, None, true);
    let pwn = generate_filterscript(&spec, &doc);

    assert!(pwn.contains("#include <a_samp>"));
    // S3: Native SetObjectMaterialText order is (objectid, text, slot, ...)
    assert!(pwn.contains("SetObjectMaterialText(gFsObjects[0], \"GROVE\", 0, 90,"));
    // S4: SA-MP callbacks have no open.mp strong tags
    assert!(pwn.contains("public OnPlayerKeyStateChange(playerid, newkeys, oldkeys)"));
    assert!(pwn.contains("public OnPlayerStateChange(playerid, newstate, oldstate)"));
    assert!(!pwn.contains("KEY:newkeys"));
    // S5: FailMission returns early so CompleteMissionStage does not fall through
    assert!(pwn.contains("[Mission Failed] Busted"));
    assert!(pwn.contains("gMissionStage[playerid] = MISSION_STAGE_NONE;\n            return 1;"));
    // S12: printf has %d placeholder matching entity count arg
    assert!(pwn.contains("(%d entities)"));

    // Also verify Streamer + OpenMp emits matching streamer tags
    spec.format = PawnFormat::Streamer;
    spec.target_runtime = FilterscriptRuntime::OpenMp;
    let pwn_streamer = generate_filterscript(&spec, &doc);
    assert!(pwn_streamer.contains("new STREAMER_TAG_OBJECT:gFsObjects["));
    assert!(pwn_streamer.contains("new STREAMER_TAG_ACTOR:gFsActors["));
    assert!(pwn_streamer.contains("new STREAMER_TAG_PICKUP:gFsPickups["));
    assert!(pwn_streamer.contains("SetDynamicObjectMaterialText(gFsObjects[0], 0, \"GROVE\", 90,"));
}
