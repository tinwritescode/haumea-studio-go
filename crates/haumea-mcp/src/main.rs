use haumea_ipc::TransportConfig;
use haumea_mcp::{BackendMode, McpConfig, McpServer};
use std::env;
use std::io;
use std::path::PathBuf;

fn main() {
    let args: Vec<String> = env::args().collect();
    let mut config = McpConfig::default();

    let mut i = 1;
    while i < args.len() {
        match args[i].as_str() {
            "--standalone" | "--embedded" => {
                config.mode = BackendMode::EmbeddedOnly;
                i += 1;
            }
            "--live-only" => {
                config.mode = BackendMode::LiveIpcOnly;
                i += 1;
            }
            "--game" if i + 1 < args.len() => {
                config.game_dir = Some(args[i + 1].clone());
                i += 2;
            }
            "--workspace" if i + 1 < args.len() => {
                config.workspace_dir = Some(args[i + 1].clone());
                i += 2;
            }
            "--socket" if i + 1 < args.len() => {
                config.transport = TransportConfig::Unix(PathBuf::from(&args[i + 1]));
                i += 2;
            }
            "--help" | "-h" => {
                eprintln!(
                    "haumea-mcp — Native MCP JSON-RPC 2.0 stdio server for Haumea Studio RS\n\n\
                    Usage:\n  haumea-mcp [--standalone | --live-only] [--game <gta_dir>] [--workspace <server_dir>] [--socket <sock_path>]\n\n\
                    Default mode connects live to running Haumea Desktop IPC (real-time 3D viewport sync)\n\
                    and falls back seamlessly to embedded in-process mode if Desktop is closed."
                );
                return;
            }
            _ => i += 1,
        }
    }

    let mut server = McpServer::new(config);
    let stdin = io::stdin();
    let stdout = io::stdout();
    if let Err(e) = server.run_stdio(stdin.lock(), stdout.lock()) {
        eprintln!("[haumea-mcp] stdio error: {e}");
        std::process::exit(1);
    }
}
