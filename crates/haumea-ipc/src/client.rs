use crate::protocol::{MAX_RESPONSE_BYTES, TransportConfig};
use serde_json::Value;
use std::io::{self, Read, Write};
use std::net::TcpStream;
#[cfg(unix)]
use std::os::unix::net::UnixStream;
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::Duration;

static NEXT_REQ_ID: AtomicU64 = AtomicU64::new(1);

/// Reusable client for `HAUMEA_IPC/1` over AF_UNIX or authenticated loopback TCP.
#[derive(Debug, Clone)]
pub struct IpcClient {
    config: TransportConfig,
    agent_name: String,
    timeout: Duration,
}

impl IpcClient {
    pub fn new(config: TransportConfig, agent_name: impl Into<String>) -> Self {
        Self {
            config,
            agent_name: agent_name.into(),
            timeout: Duration::from_secs(120),
        }
    }

    pub fn send_fields(&self, command: &str, fields: &[&str]) -> io::Result<Value> {
        let seq = NEXT_REQ_ID.fetch_add(1, Ordering::Relaxed);
        let req_id = format!("req{seq}@{}", self.agent_name);

        let mut body = String::new();
        if let TransportConfig::Tcp { ref token, .. } = self.config {
            body.push_str("HAUMEA_AUTH/1 ");
            body.push_str(token);
            body.push('\n');
        }
        body.push_str("HAUMEA_IPC/1\n");
        body.push_str(&req_id);
        body.push('\n');
        body.push_str(command);
        for f in fields {
            body.push('\n');
            body.push_str(f);
        }
        body.push('\n');

        let bytes = body.as_bytes();
        let len_hdr = (bytes.len() as u32).to_be_bytes();

        match &self.config {
            TransportConfig::Unix(path) => {
                #[cfg(unix)]
                {
                    let mut stream = UnixStream::connect(path)?;
                    stream.set_read_timeout(Some(self.timeout))?;
                    stream.set_write_timeout(Some(self.timeout))?;
                    stream.write_all(&len_hdr)?;
                    stream.write_all(bytes)?;
                    stream.flush()?;
                    read_framed_json(&mut stream)
                }
                #[cfg(not(unix))]
                {
                    let _ = path;
                    Err(io::Error::new(
                        io::ErrorKind::Unsupported,
                        "Unix sockets unsupported on this platform",
                    ))
                }
            }
            TransportConfig::Tcp { port, .. } => {
                let mut stream = TcpStream::connect(("127.0.0.1", *port))?;
                stream.set_read_timeout(Some(self.timeout))?;
                stream.set_write_timeout(Some(self.timeout))?;
                stream.write_all(&len_hdr)?;
                stream.write_all(bytes)?;
                stream.flush()?;
                read_framed_json(&mut stream)
            }
        }
    }

    pub fn send_json(&self, command: &str, payload: &Value) -> io::Result<Value> {
        let encoded = serde_json::to_string(payload)
            .map_err(|e| io::Error::new(io::ErrorKind::InvalidInput, e))?;
        self.send_fields(command, &[&encoded])
    }
}

fn read_framed_json<S: Read>(stream: &mut S) -> io::Result<Value> {
    let mut header = [0u8; 4];
    stream.read_exact(&mut header)?;
    let size = u32::from_be_bytes(header) as usize;
    if size == 0 || size > MAX_RESPONSE_BYTES {
        return Err(io::Error::new(
            io::ErrorKind::InvalidData,
            format!("invalid response frame size: {size}"),
        ));
    }
    let mut buf = vec![0u8; size];
    stream.read_exact(&mut buf)?;
    serde_json::from_slice(&buf).map_err(|e| io::Error::new(io::ErrorKind::InvalidData, e))
}
