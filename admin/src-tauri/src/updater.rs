use serde::Serialize;
use std::env;
use std::fs;
use std::process::Command;

#[derive(Serialize)]
pub struct AppPlatformInfo {
    pub version: String,
    pub os: String,
    pub arch: String,
}

#[tauri::command]
pub fn app_platform_info() -> AppPlatformInfo {
    let os = match env::consts::OS {
        "macos" => "darwin",
        other => other,
    };
    let arch = match env::consts::ARCH {
        "x86_64" => "amd64",
        "aarch64" => "arm64",
        other => other,
    };
    AppPlatformInfo {
        version: include_str!("../../../VERSION").trim().to_string(),
        os: os.to_string(),
        arch: arch.to_string(),
    }
}

pub fn cleanup_old() {
    if let Ok(exe) = env::current_exe() {
        let old = exe.with_extension(format!(
            "{}.old",
            exe.extension().and_then(|e| e.to_str()).unwrap_or("")
        ));
        let _ = fs::remove_file(old);
    }
}

#[tauri::command]
pub fn apply_admin_update(data: Vec<u8>) -> Result<(), String> {
    if data.is_empty() {
        return Err("Empty update binary".to_string());
    }
    let exe = env::current_exe().map_err(|e| e.to_string())?;
    let ext = exe.extension().and_then(|e| e.to_str()).unwrap_or("");
    let backup = exe.with_extension(if ext.is_empty() {
        "old".to_string()
    } else {
        format!("{}.old", ext)
    });
    let staged = exe.with_extension(if ext.is_empty() {
        "new".to_string()
    } else {
        format!("{}.new", ext)
    });

    fs::write(&staged, &data).map_err(|e| e.to_string())?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let _ = fs::set_permissions(&staged, fs::Permissions::from_mode(0o755));
    }

    let _ = fs::remove_file(&backup);
    fs::rename(&exe, &backup).map_err(|e| {
        let _ = fs::remove_file(&staged);
        e.to_string()
    })?;
    if let Err(e) = fs::rename(&staged, &exe) {
        let _ = fs::rename(&backup, &exe);
        let _ = fs::remove_file(&staged);
        return Err(e.to_string());
    }

    Command::new(&exe).spawn().map_err(|e| e.to_string())?;
    std::process::exit(0);
}
