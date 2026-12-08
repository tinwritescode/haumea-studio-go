use haumea_ipc::{EngineState, IpcClient, TransportConfig, start_ipc_server};
use serde_json::json;
use std::sync::{Arc, Mutex};

#[test]
fn ipc_mission_publish_architecture_playtest_and_record_video() {
    let dir = tempfile::tempdir().expect("tempdir");
    let sock = dir.path().join("haumea_test.sock");
    let state = Arc::new(Mutex::new(EngineState::default()));
    let mut handle =
        start_ipc_server(Arc::clone(&state), TransportConfig::Unix(sock.clone())).expect("ipc");

    let client = IpcClient::new(TransportConfig::Unix(sock), "test_mcp");

    let pwn_out = dir.path().join("grove_run.pwn");
    let mission_payload = json!({
        "write_filterscript_path": pwn_out.to_string_lossy(),
        "mission": {
            "id": "grove_run",
            "title": "Grove Run",
            "command": "/groverun",
            "format": "streamer",
            "start_position": { "x": 0.0, "y": 0.0, "z": 10.0 },
            "zones": [
                { "id": "start_zone", "name": "Start Zone", "role": "hub", "center": { "x": 0.0, "y": 0.0, "z": 10.0 }, "radius": 20.0 }
            ],
            "entities": [
                {
                    "key": "guide_npc",
                    "kind": "actor",
                    "model_id": 105,
                    "position": { "x": 2.0, "y": 0.0, "z": 10.0 },
                    "snap_to_ground": false,
                    "zone": "start_zone"
                }
            ],
            "stages": [
                {
                    "id": "talk",
                    "title": "Talk to Guide",
                    "objective": "Approach guide and interact",
                    "zone": "start_zone",
                    "trigger": { "kind": "interact_actor", "entity_key": "guide_npc", "radius": 4.0, "prompt": "Press F" },
                    "next_stage": "finish_cp"
                },
                {
                    "id": "finish_cp",
                    "title": "Reach Finish",
                    "objective": "Run to checkpoint",
                    "zone": "start_zone",
                    "trigger": { "kind": "enter_checkpoint", "position": { "x": 10.0, "y": 0.0, "z": 10.0 }, "radius": 3.0 },
                    "on_complete": [
                        { "kind": "give_reward", "money": 1500, "score": 3, "message": "Well done!" }
                    ]
                }
            ]
        }
    });

    let pub_resp = client
        .send_json("mission_publish", &mission_payload)
        .expect("mission_publish");
    assert_eq!(pub_resp["ok"], true, "publish failed: {pub_resp}");
    assert_eq!(pub_resp["stage_count"], 2);
    assert!(pwn_out.exists(), "filterscript .pwn should be written");

    let arch_resp = client
        .send_json("scene_architecture", &json!({}))
        .expect("scene_architecture");
    assert_eq!(arch_resp["ok"], true);
    assert_eq!(arch_resp["summary"]["total_elements"], 1);
    assert!(
        arch_resp["mermaid"]
            .as_str()
            .unwrap_or("")
            .contains("flowchart TD")
    );

    let video_out = dir.path().join("replay.mp4");
    let sb_out = dir.path().join("storyboard.png");
    let pt_resp = client
        .send_json(
            "playtest_run",
            &json!({
                "record_video_path": video_out.to_string_lossy(),
                "storyboard_path": sb_out.to_string_lossy(),
                "width": 240,
                "height": 136,
                "fps": 6,
                "script": {
                    "auto_start_command": true,
                    "steps": [
                        { "action": "move_to", "target": { "x": 2.0, "y": 0.0, "z": 10.0 }, "speed": 6.0, "max_sec": 5.0 },
                        { "action": "interact" },
                        { "action": "move_to", "target": { "x": 10.0, "y": 0.0, "z": 10.0 }, "speed": 8.0, "max_sec": 5.0 }
                    ],
                    "assertions": [
                        { "kind": "stage_reached", "stage_id": "finish_cp" },
                        { "kind": "money_at_least", "amount": 1500 },
                        { "kind": "mission_completed" }
                    ]
                }
            }),
        )
        .expect("playtest_run");
    assert_eq!(pt_resp["ok"], true, "playtest_run failed: {pt_resp}");
    assert_eq!(pt_resp["report"]["passed"], true);
    assert!(sb_out.exists(), "storyboard png should exist");
    let rec_out_path = pt_resp["recording"]["output_path"].as_str().unwrap_or("");
    assert!(
        std::path::Path::new(rec_out_path).exists(),
        "recorded output should exist at {rec_out_path}"
    );

    // S1 & S9: Orbit height (meters) vs video pixel height (`height_px`), with odd sizes rounded even
    let orbit_out = dir.path().join("orbit_odd.mp4");
    let orbit_resp = client
        .send_json(
            "record_video",
            &json!({
                "mode": "orbit",
                "output_path": orbit_out.to_string_lossy(),
                "center": [0.0, 0.0, 10.0],
                "radius": 15.0,
                "height": 12.0,
                "width": 241,
                "height_px": 135,
                "fps": 6,
                "duration_sec": 0.6
            }),
        )
        .expect("record_video orbit");
    assert_eq!(orbit_resp["ok"], true, "orbit failed: {orbit_resp}");
    assert_eq!(orbit_resp["width"], 240);
    assert_eq!(orbit_resp["height"], 134);

    // S6: Play Mode snapshots & restores editor document and camera on play_stop
    let before_cam = state.lock().unwrap().camera.position;
    let before_undo = state.lock().unwrap().document.undo_len();
    let _ = client.send_json("play_start", &json!({ "auto_start_command": true })).expect("play_start");
    let _ = client
        .send_json("play_step", &json!({ "action": "move_to", "target": { "x": 5.0, "y": 5.0, "z": 10.0 }, "max_sec": 2.0 }))
        .expect("play_step");
    let _ = client.send_json("play_stop", &json!({})).expect("play_stop");
    assert_eq!(state.lock().unwrap().camera.position, before_cam);
    assert_eq!(state.lock().unwrap().document.undo_len(), before_undo);

    // S6 regression: publishing a new mission while Play Mode is active must NOT clobber its entities or camera
    let _ = client.send_json("play_start", &json!({ "auto_start_command": true })).expect("play_start2");
    let publish_during_play = client
        .send_json(
            "mission_publish",
            &json!({
                "mission": {
                    "id": "live_override",
                    "title": "Live Override",
                    "command": "/override",
                    "format": "streamer",
                    "start_position": { "x": 100.0, "y": 200.0, "z": 15.0 },
                    "entities": [
                        {
                            "key": "fresh_marker",
                            "kind": "object",
                            "model_id": 19353,
                            "position": { "x": 102.0, "y": 200.0, "z": 15.0 },
                            "snap_to_ground": false
                        }
                    ],
                    "stages": [
                        {
                            "id": "s1",
                            "title": "Done",
                            "objective": "Reach point",
                            "trigger": { "kind": "enter_checkpoint", "position": { "x": 102.0, "y": 200.0, "z": 15.0 }, "radius": 3.0 }
                        }
                    ]
                }
            }),
        )
        .expect("publish_during_play");
    assert_eq!(publish_during_play["ok"], true);
    let g = state.lock().unwrap();
    assert!(g.play_session.is_none());
    assert!(
        g.document
            .objects()
            .iter()
            .any(|o| o.extra.get("mission_key").map(String::as_str) == Some("fresh_marker")),
        "newly published mission entity must survive publishing while Play Mode was active"
    );
    assert_eq!(g.camera.target, [100.0, 200.0, 16.0]);
    drop(g);

    handle.stop();
}
