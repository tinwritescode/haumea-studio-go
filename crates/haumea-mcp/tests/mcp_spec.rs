use haumea_ipc::{EngineState, TransportConfig, start_ipc_server};
use haumea_mcp::{BackendMode, McpConfig, McpServer};
use serde_json::{Value, json};
use std::io::Cursor;
use std::sync::{Arc, Mutex};

#[test]
fn mcp_stdio_end_to_end_mission_playtest_architecture_and_video() {
    let dir = tempfile::tempdir().expect("tempdir");
    let pwn_path = dir.path().join("dock_heist.pwn");
    let video_path = dir.path().join("dock_heist.mp4");
    let sb_path = dir.path().join("dock_heist_board.png");

    let cfg = McpConfig {
        mode: BackendMode::EmbeddedOnly,
        transport: TransportConfig::Unix(dir.path().join("unused.sock")),
        game_dir: None,
        workspace_dir: None,
    };
    let mut server = McpServer::new(cfg);

    let requests = vec![
        json!({ "jsonrpc": "2.0", "id": 1, "method": "initialize", "params": { "protocolVersion": "2024-11-05" } }),
        json!({ "jsonrpc": "2.0", "method": "notifications/initialized" }),
        json!({ "jsonrpc": "2.0", "id": 2, "method": "tools/list" }),
        json!({ "jsonrpc": "2.0", "id": 3, "method": "resources/list" }),
        json!({ "jsonrpc": "2.0", "id": 4, "method": "prompts/get", "params": { "name": "create_mission_filterscript", "arguments": { "theme": "Dock Heist" } } }),
        json!({
            "jsonrpc": "2.0",
            "id": 5,
            "method": "tools/call",
            "params": {
                "name": "haumea_publish_mission",
                "arguments": {
                    "write_filterscript_path": pwn_path.to_string_lossy(),
                    "mission": {
                        "id": "dock_heist",
                        "title": "Ocean Docks Heist",
                        "command": "/dockheist",
                        "format": "streamer",
                        "start_position": { "x": 10.0, "y": 10.0, "z": 10.0 },
                        "zones": [
                            { "id": "docks", "name": "Ocean Docks", "role": "heist", "center": { "x": 15.0, "y": 10.0, "z": 10.0 }, "radius": 30.0 }
                        ],
                        "entities": [
                            { "key": "vault_crate", "kind": "pickup", "model_id": 1279, "position": { "x": 15.0, "y": 10.0, "z": 10.0 }, "snap_to_ground": false, "zone": "docks" }
                        ],
                        "stages": [
                            {
                                "id": "grab_loot",
                                "title": "Grab the Loot",
                                "objective": "Pick up the vault crate",
                                "zone": "docks",
                                "trigger": { "kind": "pickup", "entity_key": "vault_crate", "radius": 2.5 },
                                "on_complete": [
                                    { "kind": "give_reward", "money": 10000, "score": 25, "message": "Loot secured!" }
                                ]
                            }
                        ]
                    }
                }
            }
        }),
        json!({
            "jsonrpc": "2.0",
            "id": 6,
            "method": "tools/call",
            "params": {
                "name": "haumea_playtest_run",
                "arguments": {
                    "record_video_path": video_path.to_string_lossy(),
                    "storyboard_path": sb_path.to_string_lossy(),
                    "width": 240,
                    "height": 136,
                    "fps": 6,
                    "script": {
                        "auto_start_command": true,
                        "steps": [
                            { "action": "move_to", "target": { "x": 15.0, "y": 10.0, "z": 10.0 }, "speed": 6.0, "max_sec": 5.0 }
                        ],
                        "assertions": [
                            { "kind": "money_at_least", "amount": 10000 },
                            { "kind": "mission_completed" }
                        ]
                    }
                }
            }
        }),
        json!({ "jsonrpc": "2.0", "id": 7, "method": "resources/read", "params": { "uri": "haumea://mission/filterscript.pwn" } }),
        json!({ "jsonrpc": "2.0", "id": 8, "method": "resources/read", "params": { "uri": "haumea://scene/architecture" } }),
    ];

    let input_text: String = requests
        .iter()
        .map(|r| format!("{}\n", serde_json::to_string(r).unwrap()))
        .collect();
    let mut out_bytes = Vec::new();
    server
        .run_stdio(Cursor::new(input_text.as_bytes()), &mut out_bytes)
        .expect("run_stdio");

    let lines: Vec<Value> = String::from_utf8(out_bytes)
        .unwrap()
        .lines()
        .map(|l| serde_json::from_str(l).unwrap())
        .collect();

    // Notification produces no output -> 8 responses for 9 incoming messages
    assert_eq!(lines.len(), 8);
    assert_eq!(lines[0]["result"]["serverInfo"]["name"], "haumea-studio-rs");
    assert_eq!(lines[1]["result"]["tools"].as_array().unwrap().len(), 14);
    assert_eq!(lines[2]["result"]["resources"].as_array().unwrap().len(), 4);
    assert!(
        lines[3]["result"]["messages"][0]["content"]["text"]
            .as_str()
            .unwrap()
            .contains("Dock Heist")
    );
    assert_eq!(lines[4]["result"]["isError"], false);
    assert!(pwn_path.exists());
    assert_eq!(lines[5]["result"]["isError"], false);
    assert_eq!(lines[5]["result"]["structuredContent"]["report"]["passed"], true);
    assert!(sb_path.exists());

    let pwn_res = lines[6]["result"]["contents"][0]["text"].as_str().unwrap();
    assert!(pwn_res.contains("#define FILTERSCRIPT"));
    assert!(pwn_res.contains("/dockheist"));

    let arch_res = lines[7]["result"]["contents"][0]["text"].as_str().unwrap();
    assert!(arch_res.contains("Ocean Docks"));
    assert!(arch_res.contains("flowchart TD"));
}

#[test]
fn mcp_live_ipc_mode_syncs_directly_to_running_engine() {
    let dir = tempfile::tempdir().expect("tempdir");
    let sock = dir.path().join("live_desktop.sock");
    let state = Arc::new(Mutex::new(EngineState::default()));
    let mut handle =
        start_ipc_server(Arc::clone(&state), TransportConfig::Unix(sock.clone())).expect("ipc");

    let cfg = McpConfig {
        mode: BackendMode::LiveIpcOnly,
        transport: TransportConfig::Unix(sock),
        game_dir: None,
        workspace_dir: None,
    };
    let mut server = McpServer::new(cfg);

    let resp = server
        .handle_jsonrpc(&json!({
            "jsonrpc": "2.0",
            "id": 10,
            "method": "tools/call",
            "params": {
                "name": "haumea_status",
                "arguments": {}
            }
        }))
        .expect("response");

    assert_eq!(resp["result"]["isError"], false);
    assert_eq!(
        resp["result"]["structuredContent"]["backend_mode"],
        "live_ipc"
    );

    // S7: Invalid op inside haumea_scene_batch rolls back scratch session cleanly so next batch succeeds
    let bad_batch = server
        .handle_jsonrpc(&json!({
            "jsonrpc": "2.0",
            "id": 11,
            "method": "tools/call",
            "params": {
                "name": "haumea_scene_batch",
                "arguments": {
                    "operations": [
                        { "op": "place", "kind": "object", "model_id": 19353, "x": 1.0, "y": 2.0, "z": 3.0, "snap": false },
                        { "op": "not_a_real_op" }
                    ]
                }
            }
        }))
        .expect("bad batch response");
    assert_eq!(bad_batch["result"]["isError"], true);
    assert_eq!(state.lock().unwrap().document.objects().len(), 0);

    let good_batch = server
        .handle_jsonrpc(&json!({
            "jsonrpc": "2.0",
            "id": 12,
            "method": "tools/call",
            "params": {
                "name": "haumea_scene_batch",
                "arguments": {
                    "operations": [
                        { "op": "place", "kind": "object", "model_id": 19353, "x": 4.0, "y": 5.0, "z": 6.0, "snap": false }
                    ]
                }
            }
        }))
        .expect("good batch response");
    assert_eq!(good_batch["result"]["isError"], false);
    assert_eq!(state.lock().unwrap().document.objects().len(), 1);

    handle.stop();
}
