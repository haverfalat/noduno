use std::env;
use std::path::Path;

#[cfg(target_os = "windows")]
pub fn install_shortcut() -> Result<(), String> {
    let exe = env::current_exe().map_err(|e| e.to_string())?;
    let exe_str = exe.to_string_lossy();
    let lower = exe_str.to_lowercase();
    if lower.contains("\\temp\\") || lower.contains("\\target\\debug\\") {
        return Ok(());
    }
    let appdata = env::var("APPDATA").map_err(|e| e.to_string())?;
    let shortcut = Path::new(&appdata)
        .join("Microsoft")
        .join("Windows")
        .join("Start Menu")
        .join("Programs")
        .join("Noduno Admin.lnk");

    let mut sl = mslnk::ShellLink::new(&exe).map_err(|e| format!("create shortcut: {e}"))?;
    sl.set_name(Some("Noduno Admin Console".to_string()));
    if let Some(dir) = exe.parent() {
        sl.set_working_dir(Some(dir.to_string_lossy().to_string()));
    }
    sl.set_icon_location(Some(exe_str.to_string()));
    sl.create_lnk(&shortcut)
        .map_err(|e| format!("write shortcut: {e}"))?;
    Ok(())
}

#[cfg(target_os = "linux")]
pub fn install_shortcut() -> Result<(), String> {
    use std::fs;
    let exe = env::current_exe().map_err(|e| e.to_string())?;
    let exe_str = exe.to_string_lossy();
    let lower = exe_str.to_lowercase();
    if lower.contains("/tmp/") || lower.contains("/target/debug/") {
        return Ok(());
    }
    let home = env::var("HOME").map_err(|e| e.to_string())?;
    let dir = Path::new(&home).join(".local").join("share").join("applications");
    fs::create_dir_all(&dir).map_err(|e| e.to_string())?;
    let desktop = dir.join("noduno-admin.desktop");
    let content = format!(
        "[Desktop Entry]\nType=Application\nName=Noduno Admin\nExec=\"{}\"\nTerminal=false\nCategories=Network;System;\n",
        exe_str.replace('"', "\\\"")
    );
    if fs::read_to_string(&desktop).ok().as_deref() == Some(content.as_str()) {
        return Ok(());
    }
    fs::write(&desktop, content).map_err(|e| e.to_string())?;
    Ok(())
}

#[cfg(not(any(target_os = "windows", target_os = "linux")))]
pub fn install_shortcut() -> Result<(), String> {
    Ok(())
}

pub fn ensure_start_menu_shortcut() {
    let _ = std::thread::spawn(|| {
        let _ = install_shortcut();
    });
}

#[tauri::command]
pub fn install_start_menu_shortcut() -> Result<(), String> {
    install_shortcut()
}
