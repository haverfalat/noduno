mod embedded_cfg;
mod pac;
mod screen_cap;
mod shortcut;
mod tunnel;
mod tunnel_proxy;
mod tunnel_ws;
mod updater;

use std::fs;
use std::io::Cursor;
use std::path::PathBuf;
use std::time::{SystemTime, UNIX_EPOCH};

fn sanitize(s: &str) -> String {
    let trimmed = s.trim();
    if trimmed.is_empty() {
        return "device".to_string();
    }
    trimmed
        .chars()
        .map(|c| {
            if c.is_ascii_alphanumeric() || c == '-' || c == '_' || c == '.' {
                c
            } else {
                '_'
            }
        })
        .collect()
}

fn today_utc() -> String {
    let secs = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_secs() as i64)
        .unwrap_or(0);
    let days = secs.div_euclid(86400);
    // Civil date from Unix days (Howard Hinnant algorithm)
    let z = days + 719468;
    let era = if z >= 0 { z } else { z - 146096 } / 146097;
    let doe = (z - era * 146097) as u64;
    let yoe = (doe - doe / 1460 + doe / 36524 - doe / 146096) / 365;
    let y = (yoe as i64) + era * 400;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let d = doy - (153 * mp + 2) / 5 + 1;
    let m = if mp < 10 { mp + 3 } else { mp - 9 };
    let y = if m <= 2 { y + 1 } else { y };
    format!("{:04}-{:02}-{:02}", y, m, d)
}

#[tauri::command]
fn save_recording(host: String, filename: String, data: Vec<u8>) -> Result<String, String> {
    let base = std::env::var("USERPROFILE")
        .or_else(|_| std::env::var("HOME"))
        .map(PathBuf::from)
        .unwrap_or_else(|_| std::env::temp_dir());
    let dir = base
        .join("Documents")
        .join("NodunoAdmin")
        .join("Recordings")
        .join(sanitize(&host))
        .join(today_utc());
    fs::create_dir_all(&dir).map_err(|e| e.to_string())?;
    let path = dir.join(sanitize(&filename));
    fs::write(&path, data).map_err(|e| e.to_string())?;
    Ok(path.to_string_lossy().to_string())
}

#[tauri::command]
fn save_file_as(default_name: String, data: Vec<u8>) -> Result<Option<String>, String> {
    let picked = rfd::FileDialog::new()
        .set_file_name(&default_name)
        .save_file();
    let Some(path) = picked else {
        return Ok(None);
    };
    fs::write(&path, data).map_err(|e| e.to_string())?;
    Ok(Some(path.to_string_lossy().to_string()))
}

#[tauri::command]
fn save_zip_as_folder(folder_name: String, data: Vec<u8>) -> Result<Option<String>, String> {
    let picked = rfd::FileDialog::new()
        .set_title("Select destination folder")
        .pick_folder();
    let Some(base_dir) = picked else {
        return Ok(None);
    };
    let target_dir = if folder_name.trim().is_empty() {
        base_dir
    } else {
        base_dir.join(sanitize(&folder_name))
    };
    fs::create_dir_all(&target_dir).map_err(|e| e.to_string())?;
    let mut archive = zip::ZipArchive::new(Cursor::new(data)).map_err(|e| e.to_string())?;
    for i in 0..archive.len() {
        let mut entry = archive.by_index(i).map_err(|e| e.to_string())?;
        let Some(rel) = entry.enclosed_name() else {
            continue;
        };
        let out_path = target_dir.join(rel);
        if entry.is_dir() {
            fs::create_dir_all(&out_path).map_err(|e| e.to_string())?;
        } else {
            if let Some(parent) = out_path.parent() {
                fs::create_dir_all(parent).map_err(|e| e.to_string())?;
            }
            let mut out = fs::File::create(&out_path).map_err(|e| e.to_string())?;
            std::io::copy(&mut entry, &mut out).map_err(|e| e.to_string())?;
        }
    }
    Ok(Some(target_dir.to_string_lossy().to_string()))
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    updater::cleanup_old();
    shortcut::ensure_start_menu_shortcut();
    tauri::Builder::default()
        .invoke_handler(tauri::generate_handler![
            save_recording,
            save_file_as,
            save_zip_as_folder,
            screen_cap::list_monitors,
            screen_cap::capture_monitor_jpeg,
            shortcut::install_start_menu_shortcut,
            embedded_cfg::get_embedded_server,
            tunnel::start_port_forward,
            tunnel::start_cidr_proxy,
            tunnel::stop_tunnel,
            tunnel::list_tunnels,
            updater::app_platform_info,
            updater::apply_admin_update
        ])
        .build(tauri::generate_context!())
        .expect("error while building Noduno Admin")
        .run(|_app, event| {
            if let tauri::RunEvent::Exit = event {
                tunnel::stop_all_tunnels();
            }
        });
}
