use haumea_core::game::{GameMount, read_text_lossy};
use haumea_core::pawn::{export_pawn, parse_map_file};
use haumea_ipc::protocol::default_unix_socket_path;
use haumea_ipc::{EngineState, TransportConfig, start_ipc_server};
use std::env;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};
use std::thread;
use std::time::Duration;

fn main() {
    let args: Vec<String> = env::args().collect();
    let mut game_dir: Option<String> = env::var("HAUMEA_GAME_DIR").ok();
    let mut workspace_dir: Option<String> = None;
    let mut open_map: Option<String> = None;
    let mut agent_socket: Option<PathBuf> = None;
    let mut roundtrip: Option<(String, String)> = None;

    let mut i = 1;
    while i < args.len() {
        match args[i].as_str() {
            "--game" if i + 1 < args.len() => {
                game_dir = Some(args[i + 1].clone());
                i += 2;
            }
            "--workspace" if i + 1 < args.len() => {
                workspace_dir = Some(args[i + 1].clone());
                i += 2;
            }
            "--open" if i + 1 < args.len() => {
                open_map = Some(args[i + 1].clone());
                i += 2;
            }
            "--agent-socket" if i + 1 < args.len() => {
                agent_socket = Some(PathBuf::from(&args[i + 1]));
                i += 2;
            }
            "--pawn-roundtrip" if i + 2 < args.len() => {
                roundtrip = Some((args[i + 1].clone(), args[i + 2].clone()));
                i += 3;
            }
            _ => i += 1,
        }
    }

    // Drop-in compatibility with C++ Haumea's `--pawn-roundtrip in.pwn out.pwn` CLI flag
    if let Some((in_path, out_path)) = roundtrip {
        let source = read_text_lossy(Path::new(&in_path)).unwrap_or_else(|e| {
            eprintln!("failed to read {in_path}: {e}");
            std::process::exit(1);
        });
        let parsed = parse_map_file(Path::new(&in_path), &source);
        let code = export_pawn(&parsed.document);
        if let Some(parent) = Path::new(&out_path).parent() {
            let _ = fs::create_dir_all(parent);
        }
        fs::write(&out_path, code).unwrap_or_else(|e| {
            eprintln!("failed to write {out_path}: {e}");
            std::process::exit(1);
        });
        return;
    }

    let mut engine = EngineState::default();
    engine.workspace_dir = workspace_dir;

    if let Some(ref gd) = game_dir {
        match GameMount::open(gd) {
            Ok(mut mount) => {
                if let Some(ref ws) = engine.workspace_dir {
                    mount.mount_workspace_models(Path::new(ws));
                }
                engine.game = Some(Arc::new(mount));
            }
            Err(e) => {
                eprintln!("warning: could not mount game dir {gd}: {e}");
            }
        }
    }

    if let Some(ref mp) = open_map {
        match read_text_lossy(Path::new(mp)) {
            Ok(source) => {
                let parsed = parse_map_file(Path::new(mp), &source);
                engine.document = parsed.document;
            }
            Err(e) => {
                eprintln!("warning: could not open map {mp}: {e}");
            }
        }
    }

    let transport = if let (Ok(port_str), Ok(token)) = (
        env::var("HAUMEA_ENGINE_TCP_PORT"),
        env::var("HAUMEA_ENGINE_TOKEN"),
    ) && let Ok(port) = port_str.parse::<u16>()
    {
        TransportConfig::Tcp { port, token }
    } else {
        TransportConfig::Unix(agent_socket.unwrap_or_else(default_unix_socket_path))
    };

    let state = Arc::new(Mutex::new(engine));
    let _handle = start_ipc_server(state, transport).unwrap_or_else(|e| {
        eprintln!("failed to start HAUMEA_IPC/1 server: {e}");
        std::process::exit(1);
    });

    // Run until terminated by SIGTERM/SIGINT
    loop {
        thread::sleep(Duration::from_secs(1));
    }
}
