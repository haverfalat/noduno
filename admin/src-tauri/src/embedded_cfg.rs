use serde::Deserialize;
use std::env;
use std::fs::File;
use std::io::{Read, Seek, SeekFrom};

const EMBEDDED_MAGIC: &[u8] = b"NODUNOCFG1";
const MAX_TRAILER_JSON: u64 = 16 * 1024;

#[derive(Deserialize)]
struct EmbeddedConfig {
    #[serde(default)]
    server: String,
}

pub fn read_embedded_server() -> Option<String> {
    let exe = env::current_exe().ok()?;
    let mut f = File::open(exe).ok()?;
    let size = f.metadata().ok()?.len();
    let tail_len = 4u64 + EMBEDDED_MAGIC.len() as u64;
    if size <= tail_len {
        return None;
    }

    f.seek(SeekFrom::Start(size - tail_len)).ok()?;
    let mut tail = vec![0u8; tail_len as usize];
    f.read_exact(&mut tail).ok()?;
    if &tail[4..] != EMBEDDED_MAGIC {
        return None;
    }

    let n = u32::from_be_bytes([tail[0], tail[1], tail[2], tail[3]]) as u64;
    if n == 0 || n > MAX_TRAILER_JSON || size < tail_len + n {
        return None;
    }

    f.seek(SeekFrom::Start(size - tail_len - n)).ok()?;
    let mut raw = vec![0u8; n as usize];
    f.read_exact(&mut raw).ok()?;

    let cfg: EmbeddedConfig = serde_json::from_slice(&raw).ok()?;
    let trimmed = cfg.server.trim().trim_end_matches('/').to_string();
    if trimmed.is_empty() {
        None
    } else {
        Some(trimmed)
    }
}

#[tauri::command]
pub fn get_embedded_server() -> Option<String> {
    read_embedded_server()
}
