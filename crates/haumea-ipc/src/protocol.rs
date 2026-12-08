use crate::dispatch::handle_command;
use crate::state::EngineState;
use std::fs;
use std::io::{self, Read, Write};
use std::net::{TcpListener, TcpStream};
#[cfg(unix)]
use std::os::unix::fs::PermissionsExt;
#[cfg(unix)]
use std::os::unix::net::{UnixListener, UnixStream};
use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::thread::{self, JoinHandle};
use std::time::Duration;

pub const PROTOCOL_VERSION: u32 = 1;
pub const MAX_REQUEST_BYTES: usize = 1_048_576;
pub const MAX_RESPONSE_BYTES: usize = 4_194_304;

#[derive(Debug, Clone)]
pub enum TransportConfig {
    Unix(PathBuf),
    Tcp { port: u16, token: String },
}

pub struct IpcServerHandle {
    stop: Arc<AtomicBool>,
    join: Option<JoinHandle<()>>,
    socket_path: Option<PathBuf>,
    bound_port: Option<u16>,
}

impl IpcServerHandle {
    pub fn bound_port(&self) -> Option<u16> {
        self.bound_port
    }

    pub fn socket_path(&self) -> Option<&PathBuf> {
        self.socket_path.as_ref()
    }

    pub fn stop(&mut self) {
        self.stop.store(true, Ordering::SeqCst);
        // Poke listener to unblock accept if needed
        if let Some(port) = self.bound_port {
            let _ = TcpStream::connect(("127.0.0.1", port));
        }
        #[cfg(unix)]
        if let Some(ref p) = self.socket_path {
            let _ = UnixStream::connect(p);
        }
        if let Some(handle) = self.join.take() {
            let _ = handle.join();
        }
        if let Some(ref p) = self.socket_path {
            let _ = fs::remove_file(p);
        }
    }
}

impl Drop for IpcServerHandle {
    fn drop(&mut self) {
        self.stop();
    }
}

pub fn default_unix_socket_path() -> PathBuf {
    if let Ok(custom) = std::env::var("HAUMEA_ENGINE_SOCKET")
        && !custom.trim().is_empty()
    {
        return PathBuf::from(custom);
    }
    let home = std::env::var("HOME").unwrap_or_else(|_| "/tmp".into());
    PathBuf::from(home).join(".cache").join("haumea-agent.sock")
}

const MAX_CONCURRENT_IPC_WORKERS: usize = 8;

struct WorkerSlotGuard(Arc<AtomicUsize>);

impl Drop for WorkerSlotGuard {
    fn drop(&mut self) {
        self.0.fetch_sub(1, Ordering::AcqRel);
    }
}

fn spawn_bounded_worker<F>(active_workers: &Arc<AtomicUsize>, task: F)
where
    F: FnOnce() + Send + 'static,
{
    let prev = active_workers.fetch_add(1, Ordering::AcqRel);
    if prev >= MAX_CONCURRENT_IPC_WORKERS {
        active_workers.fetch_sub(1, Ordering::AcqRel);
        task();
        return;
    }
    let guard = WorkerSlotGuard(Arc::clone(active_workers));
    thread::spawn(move || {
        let _guard = guard;
        task();
    });
}

pub fn start_ipc_server(
    state: Arc<Mutex<EngineState>>,
    config: TransportConfig,
) -> io::Result<IpcServerHandle> {
    let stop = Arc::new(AtomicBool::new(false));
    let stop_flag = Arc::clone(&stop);
    let active_workers = Arc::new(AtomicUsize::new(0));

    match config {
        TransportConfig::Unix(path) => {
            #[cfg(unix)]
            {
                if let Some(parent) = path.parent()
                    && !parent.as_os_str().is_empty()
                {
                    let existed = parent.exists();
                    fs::create_dir_all(parent)?;
                    if !existed {
                        let _ = fs::set_permissions(parent, fs::Permissions::from_mode(0o700));
                    }
                }
                let _ = fs::remove_file(&path);
                let listener = UnixListener::bind(&path)?;
                fs::set_permissions(&path, fs::Permissions::from_mode(0o600))?;
                listener.set_nonblocking(true)?;
                if let Ok(mut g) = state.lock() {
                    g.transport_name = "unix-stream-framed-v1".into();
                }

                let join = thread::spawn(move || {
                    while !stop_flag.load(Ordering::SeqCst) {
                        match listener.accept() {
                            Ok((mut stream, _)) => {
                                let st = Arc::clone(&state);
                                spawn_bounded_worker(&active_workers, move || {
                                    let _ = stream.set_nonblocking(false);
                                    let _ = stream.set_read_timeout(Some(Duration::from_secs(120)));
                                    let _ = stream.set_write_timeout(Some(Duration::from_secs(120)));
                                    let _ = serve_stream(&mut stream, &st, None);
                                });
                            }
                            Err(e) if e.kind() == io::ErrorKind::WouldBlock => {
                                thread::sleep(Duration::from_millis(10));
                            }
                            Err(_) => break,
                        }
                    }
                });

                Ok(IpcServerHandle {
                    stop,
                    join: Some(join),
                    socket_path: Some(path),
                    bound_port: None,
                })
            }
            #[cfg(not(unix))]
            {
                let _ = path;
                Err(io::Error::new(
                    io::ErrorKind::Unsupported,
                    "AF_UNIX sockets require Unix",
                ))
            }
        }
        TransportConfig::Tcp { port, token } => {
            if !(32..=256).contains(&token.len()) || token.contains(['\r', '\n']) {
                return Err(io::Error::new(
                    io::ErrorKind::InvalidInput,
                    "HAUMEA_ENGINE_TOKEN must be 32..=256 bytes without CR/LF",
                ));
            }
            let listener = TcpListener::bind(("127.0.0.1", port))?;
            let bound_port = listener.local_addr()?.port();
            listener.set_nonblocking(true)?;
            if let Ok(mut g) = state.lock() {
                g.transport_name = "tcp-loopback-auth-framed-v1".into();
            }
            let token_arc = Arc::new(token);

            let join = thread::spawn(move || {
                while !stop_flag.load(Ordering::SeqCst) {
                    match listener.accept() {
                        Ok((mut stream, _)) => {
                            let st = Arc::clone(&state);
                            let tok = Arc::clone(&token_arc);
                            spawn_bounded_worker(&active_workers, move || {
                                let _ = stream.set_nonblocking(false);
                                let _ = stream.set_read_timeout(Some(Duration::from_secs(120)));
                                let _ = stream.set_write_timeout(Some(Duration::from_secs(120)));
                                let _ = serve_stream(&mut stream, &st, Some(tok.as_str()));
                            });
                        }
                        Err(e) if e.kind() == io::ErrorKind::WouldBlock => {
                            thread::sleep(Duration::from_millis(10));
                        }
                        Err(_) => break,
                    }
                }
            });

            Ok(IpcServerHandle {
                stop,
                join: Some(join),
                socket_path: None,
                bound_port: Some(bound_port),
            })
        }
    }
}

fn serve_stream<S: Read + Write>(
    stream: &mut S,
    state: &Arc<Mutex<EngineState>>,
    required_token: Option<&str>,
) -> io::Result<()> {
    let mut header = [0u8; 4];
    stream.read_exact(&mut header)?;
    let size = u32::from_be_bytes(header) as usize;
    if size == 0 || size > MAX_REQUEST_BYTES {
        return Ok(());
    }
    let mut payload = vec![0u8; size];
    stream.read_exact(&mut payload)?;

    let text = String::from_utf8_lossy(&payload);
    let response_json = process_request_text(&text, state, required_token);
    let mut response_bytes = serde_json::to_vec(&response_json).unwrap_or_else(|_| {
        b"{\"protocol_version\":1,\"scene_revision\":0,\"request_id\":\"unknown\",\"ok\":false,\"error\":\"serialization failure\"}".to_vec()
    });
    response_bytes.push(b'\n');

    if response_bytes.len() > MAX_RESPONSE_BYTES {
        let fallback = serde_json::json!({
            "protocol_version": PROTOCOL_VERSION,
            "scene_revision": 0,
            "request_id": response_json.get("request_id").and_then(|v| v.as_str()).unwrap_or("unknown"),
            "ok": false,
            "error": "response exceeds 4 MiB framing limit",
        });
        response_bytes = serde_json::to_vec(&fallback).unwrap_or_default();
        response_bytes.push(b'\n');
    }

    let len = (response_bytes.len() as u32).to_be_bytes();
    stream.write_all(&len)?;
    stream.write_all(&response_bytes)?;
    stream.flush()
}

pub fn process_request_text(
    text: &str,
    state: &Arc<Mutex<EngineState>>,
    required_token: Option<&str>,
) -> serde_json::Value {
    let mut rest = text;
    if let Some(expected) = required_token {
        let expected_line = format!("HAUMEA_AUTH/1 {expected}");
        let auth_ok = rest.split_once('\n').is_some_and(|(first, tail)| {
            if constant_time_eq(first.as_bytes(), expected_line.as_bytes()) {
                rest = tail;
                true
            } else {
                false
            }
        });
        if !auth_ok {
            let rev = state.lock().map(|g| g.scene_revision).unwrap_or(0);
            return serde_json::json!({
                "protocol_version": PROTOCOL_VERSION,
                "scene_revision": rev,
                "request_id": "unknown",
                "ok": false,
                "error": "authentication failed",
            });
        }
    }

    let trimmed = rest.strip_suffix('\n').unwrap_or(rest);
    let lines: Vec<&str> = trimmed
        .split('\n')
        .map(|l| l.strip_suffix('\r').unwrap_or(l))
        .collect();

    if lines.first().copied() != Some("HAUMEA_IPC/1") {
        let rev = state.lock().map(|g| g.scene_revision).unwrap_or(0);
        return serde_json::json!({
            "protocol_version": PROTOCOL_VERSION,
            "scene_revision": rev,
            "request_id": lines.get(1).copied().unwrap_or("unknown"),
            "ok": false,
            "error": "expected HAUMEA_IPC/1 header",
        });
    }

    if lines.len() < 3 {
        let rev = state.lock().map(|g| g.scene_revision).unwrap_or(0);
        return serde_json::json!({
            "protocol_version": PROTOCOL_VERSION,
            "scene_revision": rev,
            "request_id": lines.get(1).copied().unwrap_or("unknown"),
            "ok": false,
            "error": "incomplete IPC request",
        });
    }

    let request_id = lines[1];
    let command = lines[2];
    let fields = &lines[3..];
    let agent = request_id
        .split_once('@')
        .map(|(_, a)| a)
        .unwrap_or("");

    // Execute video-heavy commands outside `Mutex<EngineState>` so live Desktop UI never freezes
    if command == "record_video" {
        let (rev, prep) = {
            let Ok(guard) = state.lock() else {
                return serde_json::json!({
                    "protocol_version": PROTOCOL_VERSION,
                    "scene_revision": 0,
                    "request_id": request_id,
                    "ok": false,
                    "error": "engine state lock poisoned",
                });
            };
            (
                guard.scene_revision,
                crate::mission_ops::prepare_record_video(&guard, fields),
            )
        };
        return match prep.and_then(|(snap, req)| crate::recorder::record_video(&snap, &req)) {
            Ok(rec) => {
                let mut body = match serde_json::to_value(rec) {
                    Ok(serde_json::Value::Object(m)) => m,
                    _ => serde_json::Map::new(),
                };
                body.insert("protocol_version".into(), serde_json::json!(PROTOCOL_VERSION));
                body.insert("scene_revision".into(), serde_json::json!(rev));
                body.insert("request_id".into(), serde_json::json!(request_id));
                body.insert("ok".into(), serde_json::json!(true));
                serde_json::Value::Object(body)
            }
            Err(err) => serde_json::json!({
                "protocol_version": PROTOCOL_VERSION,
                "scene_revision": rev,
                "request_id": request_id,
                "ok": false,
                "error": err,
            }),
        };
    }

    if command == "playtest_run" {
        let (rev, prep, notify_cb) = {
            let Ok(mut guard) = state.lock() else {
                return serde_json::json!({
                    "protocol_version": PROTOCOL_VERSION,
                    "scene_revision": 0,
                    "request_id": request_id,
                    "ok": false,
                    "error": "engine state lock poisoned",
                });
            };
            let res = crate::mission_ops::prepare_playtest_run(&mut guard, fields);
            let rev = guard.scene_revision;
            let cb = guard.take_notify();
            (rev, res, cb)
        };
        if let Some(cb) = notify_cb {
            cb();
        }
        return match prep {
            Ok((report_json, deferred_rec)) => {
                let recording = match deferred_rec {
                    Some((snap, req)) => match crate::recorder::record_video(&snap, &req) {
                        Ok(r) => serde_json::to_value(r).unwrap_or(serde_json::Value::Null),
                        Err(err) => {
                            return serde_json::json!({
                                "protocol_version": PROTOCOL_VERSION,
                                "scene_revision": rev,
                                "request_id": request_id,
                                "ok": false,
                                "error": err,
                            });
                        }
                    },
                    None => serde_json::Value::Null,
                };
                serde_json::json!({
                    "protocol_version": PROTOCOL_VERSION,
                    "scene_revision": rev,
                    "request_id": request_id,
                    "ok": true,
                    "report": report_json,
                    "recording": recording,
                })
            }
            Err(err) => serde_json::json!({
                "protocol_version": PROTOCOL_VERSION,
                "scene_revision": rev,
                "request_id": request_id,
                "ok": false,
                "error": err,
            }),
        };
    }

    let (response, notify_cb) = {
        let Ok(mut guard) = state.lock() else {
            return serde_json::json!({
                "protocol_version": PROTOCOL_VERSION,
                "scene_revision": 0,
                "request_id": request_id,
                "ok": false,
                "error": "engine state lock poisoned",
            });
        };
        let resp = handle_command(&mut guard, request_id, agent, command, fields);
        let cb = guard.take_notify();
        (resp, cb)
    };

    if let Some(cb) = notify_cb {
        cb();
    }
    response
}

fn constant_time_eq(a: &[u8], b: &[u8]) -> bool {
    let max_len = a.len().max(b.len());
    let mut diff: usize = a.len() ^ b.len();
    for i in 0..max_len {
        let x = a.get(i).copied().unwrap_or(0);
        let y = b.get(i).copied().unwrap_or(0);
        diff |= usize::from(x ^ y);
    }
    diff == 0
}

/// Decodes backslash-escaped agent text fields (`\\`, `\n`, `\r`, `\t`, `\xHH`) preserving UTF-8.
pub fn decode_agent_text(input: &str) -> String {
    let mut out = Vec::with_capacity(input.len());
    let bytes = input.as_bytes();
    let mut i = 0;
    while i < bytes.len() {
        if bytes[i] == b'\\' && i + 1 < bytes.len() {
            match bytes[i + 1] {
                b'\\' => {
                    out.push(b'\\');
                    i += 2;
                    continue;
                }
                b'n' => {
                    out.push(b'\n');
                    i += 2;
                    continue;
                }
                b'r' => {
                    out.push(b'\r');
                    i += 2;
                    continue;
                }
                b't' => {
                    out.push(b'\t');
                    i += 2;
                    continue;
                }
                b'x' if i + 3 < bytes.len() => {
                    if let Ok(hex) = std::str::from_utf8(&bytes[i + 2..i + 4])
                        && let Ok(val) = u8::from_str_radix(hex, 16)
                    {
                        out.push(val);
                        i += 4;
                        continue;
                    }
                }
                _ => {}
            }
        }
        out.push(bytes[i]);
        i += 1;
    }
    String::from_utf8_lossy(&out).into_owned()
}
