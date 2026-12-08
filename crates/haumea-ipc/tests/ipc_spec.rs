use haumea_ipc::{EngineState, TransportConfig, start_ipc_server};
use std::io::{Read, Write};
use std::net::TcpStream;
#[cfg(unix)]
use std::os::unix::net::UnixStream;
use std::sync::{Arc, Mutex};

fn send_framed<S: Read + Write>(stream: &mut S, payload: &str) -> serde_json::Value {
    let bytes = payload.as_bytes();
    stream.write_all(&(bytes.len() as u32).to_be_bytes()).unwrap();
    stream.write_all(bytes).unwrap();
    stream.flush().unwrap();

    let mut hdr = [0u8; 4];
    stream.read_exact(&mut hdr).unwrap();
    let len = u32::from_be_bytes(hdr) as usize;
    let mut resp = vec![0u8; len];
    stream.read_exact(&mut resp).unwrap();
    serde_json::from_slice(&resp).unwrap()
}

#[cfg(unix)]
#[test]
fn unix_socket_ipc_supports_full_namaka_lifecycle_and_png_capture() {
    let dir = tempfile::tempdir().unwrap();
    let sock_path = dir.path().join("haumea.sock");
    let state = Arc::new(Mutex::new(EngineState::default()));
    let mut server = start_ipc_server(state, TransportConfig::Unix(sock_path.clone())).unwrap();

    let send = |cmd_lines: &str| {
        let mut s = UnixStream::connect(&sock_path).unwrap();
        send_framed(&mut s, cmd_lines)
    };

    // 1. ping & editor_info
    let r = send("HAUMEA_IPC/1\nreq1@agent1\nping");
    assert_eq!(r["ok"], true);
    assert_eq!(r["request_id"], "req1@agent1");
    assert_eq!(r["result"], "pong");

    let info = send("HAUMEA_IPC/1\nreq2@agent1\neditor_info");
    assert_eq!(info["ok"], true);
    assert_eq!(info["can_hide_window"], false);

    // 2. Mutation without session is rejected
    let denied = send("HAUMEA_IPC/1\nreq3@agent1\nplace\n19353\n10\n20\n5\n90\n0");
    assert_eq!(denied["ok"], false);

    // 3. Begin session -> place_element -> material -> capture PNG -> commit -> save
    assert_eq!(send("HAUMEA_IPC/1\nreq4@agent1\nsession_begin\ntest-sess")["ok"], true);
    let placed = send(
        "HAUMEA_IPC/1\nreq5@agent1\nplace_element\nobject\n19353\n10\n20\n5\n90\n0\nname=gate\ngroup=Shop",
    );
    assert_eq!(placed["ok"], true);
    let id = placed["instance_id"].as_u64().unwrap();
    assert_eq!(placed["object"]["properties"]["group"], "Shop");

    let mat = send(&format!(
        "HAUMEA_IPC/1\nreq6@agent1\nmaterial\n{id}\n0\n19297\nmatcolours\nwhite\n0xFFFF0000"
    ));
    assert_eq!(mat["ok"], true);

    let png_path = dir.path().join("view.png");
    let cap = send(&format!(
        "HAUMEA_IPC/1\nreq7@agent1\ncapture\n{}\noverview",
        png_path.display()
    ));
    assert_eq!(cap["ok"], true);
    let png_bytes = std::fs::read(&png_path).unwrap();
    assert_eq!(&png_bytes[0..8], b"\x89PNG\r\n\x1a\n");

    assert_eq!(send("HAUMEA_IPC/1\nreq8@agent1\nsession_commit")["ok"], true);

    let out_pwn = dir.path().join("saved.pwn");
    let saved = send(&format!(
        "HAUMEA_IPC/1\nreq9@agent1\nsave\n{}\nstreamer\nutf-8",
        out_pwn.display()
    ));
    assert_eq!(saved["ok"], true);
    let pwn_content = std::fs::read_to_string(&out_pwn).unwrap();
    assert!(pwn_content.contains("CreateDynamicObject(19353"));
    assert!(pwn_content.contains("SetDynamicObjectMaterial("));

    server.stop();
}

#[cfg(unix)]
#[test]
fn ipc_security_utf8_slicing_validation_and_session_exclusivity() {
    // 1. Short TCP token must be refused at server start
    let state_short = Arc::new(Mutex::new(EngineState::default()));
    assert!(
        start_ipc_server(
            state_short,
            TransportConfig::Tcp {
                port: 0,
                token: "too-short".into(),
            },
        )
        .is_err()
    );

    let dir = tempfile::tempdir().unwrap();
    let sock_path = dir.path().join("haumea-sec.sock");
    let state = Arc::new(Mutex::new(EngineState::default()));
    let mut server = start_ipc_server(state, TransportConfig::Unix(sock_path.clone())).unwrap();

    let send = |cmd_lines: &str| {
        let mut s = UnixStream::connect(&sock_path).unwrap();
        send_framed(&mut s, cmd_lines)
    };

    // 2. Single-session exclusivity
    assert_eq!(send("HAUMEA_IPC/1\nr1@agentA\nsession_begin\ns1")["ok"], true);
    assert_eq!(send("HAUMEA_IPC/1\nr2@agentB\nsession_begin\ns2")["ok"], false);

    // 3. Place an object with UTF-8 Vietnamese material text and verify pawn_code slicing never panics
    let placed = send("HAUMEA_IPC/1\nr3@agentA\nplace\n19477\n10\n20\n5\n90\n0");
    let id = placed["instance_id"].as_u64().unwrap();
    let mt = send(&format!(
        "HAUMEA_IPC/1\nr4@agentA\nmaterial_text\n{id}\n0\n130\nArial\n24\n1\n0xFFFFFFFF\n0xFF102030\n1\nKHU TRỌ TIẾNG VIỆT"
    ));
    assert_eq!(mt["ok"], true);

    // Slice right through multi-byte UTF-8 bytes and overflow offset+max_bytes
    let full = send("HAUMEA_IPC/1\nr5a@agentA\npawn_code\nget");
    assert_eq!(full["ok"], true);
    let full_text = full["text"].as_str().unwrap();
    let utf8_pos = full_text.find("KHU TR").unwrap();
    for off in utf8_pos..utf8_pos + 24 {
        let slice = send(&format!(
            "HAUMEA_IPC/1\nr5@agentA\npawn_code\nget\noffset={off}\nmax_bytes=7"
        ));
        assert_eq!(slice["ok"], true);
        assert!(slice["text"].as_str().unwrap().len() <= 7);
    }
    let overflow = send(
        "HAUMEA_IPC/1\nr5b@agentA\npawn_code\nget\noffset=10\nmax_bytes=18446744073709551615",
    );
    assert_eq!(overflow["ok"], true);
    assert_eq!(overflow["text"].as_str().unwrap(), &full_text[10..]);

    // pawn_code set roundtrip must not duplicate RemoveBuildingForPlayer removals
    let with_removal = format!(
        "{}\nRemoveBuildingForPlayer(playerid, 4206, 1479.5, -1639.6, 13.6, 5.0);",
        full_text
    );
    let encoded_set = with_removal
        .replace('%', "%25")
        .replace('\n', "\\x0a");
    let set1 = send(&format!(
        "HAUMEA_IPC/1\nr5c@agentA\npawn_code\nset\ntext={encoded_set}"
    ));
    assert_eq!(set1["ok"], true);
    let set2_src = set1["text"].as_str().unwrap().replace('\n', "\\x0a");
    let set2 = send(&format!(
        "HAUMEA_IPC/1\nr5d@agentA\npawn_code\nset\ntext={set2_src}"
    ));
    assert_eq!(set2["ok"], true);
    let rem_count = set2["text"]
        .as_str()
        .unwrap()
        .matches("RemoveBuildingForPlayer(")
        .count();
    assert_eq!(rem_count, 1, "pawn_code set duplicated RemoveBuildingForPlayer");

    let live_items = send("HAUMEA_IPC/1\nr5e@agentA\nlist_page\n0\n50");
    let id = live_items["items"][0]["instance_id"].as_u64().unwrap();

    // 4. Invalid material slot and truncated transform3d must fail cleanly
    assert_eq!(
        send(&format!(
            "HAUMEA_IPC/1\nr6@agentA\nmaterial\n{id}\n99\n19297\nmatcolours\nwhite\n0"
        ))["ok"],
        false
    );
    assert_eq!(
        send(&format!("HAUMEA_IPC/1\nr7@agentA\ntransform3d\n{id}\n1\n2\n3"))["ok"],
        false
    );

    // 5. Clipboard paste preserves materials on cloned object
    assert_eq!(send(&format!("HAUMEA_IPC/1\nr8@agentA\nclipboard\ncopy\nids={id}"))["ok"], true);
    let pasted = send("HAUMEA_IPC/1\nr9@agentA\nclipboard\npaste_in_place");
    assert_eq!(pasted["ok"], true);
    let cloned_id = pasted["ids"][0].as_u64().unwrap();
    let list = send("HAUMEA_IPC/1\nr10@agentA\nlist_page\n0\n50");
    let cloned = list["items"]
        .as_array()
        .unwrap()
        .iter()
        .find(|o| o["instance_id"].as_u64() == Some(cloned_id))
        .unwrap();
    assert!(!cloned["materials"].as_array().unwrap().is_empty());

    server.stop();
}

#[test]
fn tcp_loopback_enforces_auth_token_constant_time() {
    let token = "0123456789abcdef0123456789abcdef".to_string();
    let state = Arc::new(Mutex::new(EngineState::default()));
    let mut server = start_ipc_server(
        state,
        TransportConfig::Tcp {
            port: 0,
            token: token.clone(),
        },
    )
    .unwrap();
    let port = server.bound_port().unwrap();

    // Bad token -> authentication failed
    let mut bad = TcpStream::connect(("127.0.0.1", port)).unwrap();
    let r_bad = send_framed(&mut bad, "HAUMEA_AUTH/1 wrong-token\nHAUMEA_IPC/1\nreq1@a\nping");
    assert_eq!(r_bad["ok"], false);
    assert_eq!(r_bad["error"], "authentication failed");

    // Valid token -> pong
    let mut good = TcpStream::connect(("127.0.0.1", port)).unwrap();
    let r_good = send_framed(
        &mut good,
        &format!("HAUMEA_AUTH/1 {token}\nHAUMEA_IPC/1\nreq2@a\nping"),
    );
    assert_eq!(r_good["ok"], true);
    assert_eq!(r_good["result"], "pong");

    server.stop();
}

#[test]
fn capture_asset_preview_and_screen_grid_raycast_work_end_to_end() {
    let dir = tempfile::tempdir().unwrap();
    let sock = dir.path().join("preview.sock");

    let mut engine = EngineState::default();
    engine.document.add_object(
        19353,
        haumea_core::math::Vec3::new(0.0, 0.0, 0.0),
        haumea_core::math::RotationDegrees::default(),
    );
    engine.camera.position = [0.0, -5.0, 0.0];
    engine.camera.target = [0.0, 0.0, 0.0];
    engine.camera.up = [0.0, 0.0, 1.0];
    engine.camera.fov = 60.0;

    let state = Arc::new(Mutex::new(engine));
    let mut server = start_ipc_server(state, TransportConfig::Unix(sock.clone())).unwrap();

    let send = |msg: &str| {
        let mut s = UnixStream::connect(&sock).unwrap();
        send_framed(&mut s, msg)
    };

    // 1. screen_grid hits the placed object at origin (center pixel ray)
    let grid = send("HAUMEA_IPC/1\nr1@agent\nscreen_grid\n3\n3");
    assert_eq!(grid["ok"], true);
    let samples = grid["samples"].as_array().unwrap();
    assert_eq!(samples.len(), 9);
    let obj_hits = samples
        .iter()
        .filter(|s| s["hit"].as_bool() == Some(true) && s["source"].as_str() == Some("object"))
        .count();
    assert!(obj_hits >= 1, "expected screen_grid raycast to hit placed object");

    // 2. capture_pose produces a valid non-empty PNG at 960x540
    let cap_png = dir.path().join("scene.png");
    let cap = send(&format!(
        "HAUMEA_IPC/1\nr2@agent\ncapture_pose\n{}\ntest\n0\n-5\n1\n0\n0\n0\n0\n0\n1\n60",
        cap_png.display()
    ));
    assert_eq!(cap["ok"], true);
    assert_eq!(cap["width"].as_u64(), Some(960));
    assert_eq!(cap["height"].as_u64(), Some(540));
    let png_bytes = std::fs::read(&cap_png).unwrap();
    assert_eq!(&png_bytes[0..8], b"\x89PNG\r\n\x1a\n");

    // 3. asset_preview produces a valid 128x128 studio preview PNG
    let prev_png = dir.path().join("asset.png");
    let prev = send(&format!(
        "HAUMEA_IPC/1\nr3@agent\nasset_preview\n19353\n{}\n0.785\n128",
        prev_png.display()
    ));
    assert_eq!(prev["ok"], true);
    let prev_bytes = std::fs::read(&prev_png).unwrap();
    assert_eq!(&prev_bytes[0..8], b"\x89PNG\r\n\x1a\n");

    server.stop();
}

#[test]
fn active_view_interior_persists_onto_newly_placed_elements() {
    let dir = tempfile::tempdir().unwrap();
    let sock = dir.path().join("interior.sock");
    let state = Arc::new(Mutex::new(EngineState::default()));
    let mut server = start_ipc_server(state.clone(), TransportConfig::Unix(sock.clone())).unwrap();

    let send = |msg: &str| {
        let mut s = UnixStream::connect(&sock).unwrap();
        send_framed(&mut s, msg)
    };

    assert_eq!(
        send("HAUMEA_IPC/1\nr1@agent\nview\nset\ninterior=5")["interior"].as_i64(),
        Some(5)
    );
    assert_eq!(send("HAUMEA_IPC/1\nr2@agent\nsession_begin")["ok"], true);
    assert_eq!(
        send("HAUMEA_IPC/1\nr3@agent\nplace\n19353\n10\n20\n30\n0\n0")["ok"],
        true
    );
    let elem = send("HAUMEA_IPC/1\nr4@agent\nplace_element\nactor\n105\n12\n22\n30\n90\n0");
    assert_eq!(elem["ok"], true);
    assert_eq!(elem["object"]["properties"]["interior"].as_i64(), Some(5));

    let guard = state.lock().unwrap();
    assert_eq!(guard.document.objects().len(), 2);
    assert_eq!(guard.document.objects()[0].interior_id, 5);
    assert_eq!(guard.document.objects()[1].interior_id, 5);
    drop(guard);

    server.stop();
}
