use std::env;
use std::path::Path;

#[cfg(target_os = "windows")]
pub fn install_shortcut() -> Result<(), String> {
    use std::os::windows::process::CommandExt;
    use std::process::Command;

    const CREATE_NO_WINDOW: u32 = 0x0800_0000;
    let exe = env::current_exe().map_err(|e| e.to_string())?;
    let exe_str = exe.to_string_lossy();
    // Skip temporary/target directories so dev runs do not hijack the shortcut.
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
    let work_dir = exe
        .parent()
        .map(|p| p.to_string_lossy().to_string())
        .unwrap_or_default();

    let esc = |s: &str| s.replace('\'', "''");
    let script = format!(
        "$ws=New-Object -ComObject WScript.Shell; \
         $p='{lnk}'; \
         if (Test-Path $p) {{ $cur=$ws.CreateShortcut($p); if ($cur.TargetPath -ieq '{exe}') {{ exit 0 }} }}; \
         $s=$ws.CreateShortcut($p); \
         $s.TargetPath='{exe}'; \
         $s.WorkingDirectory='{wd}'; \
         $s.IconLocation='{exe},0'; \
         $s.Description='Noduno Admin Console'; \
         $s.Save()",
        lnk = esc(&shortcut.to_string_lossy()),
        exe = esc(&exe_str),
        wd = esc(&work_dir),
    );
    let status = Command::new("powershell.exe")
        .args(["-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", &script])
        .creation_flags(CREATE_NO_WINDOW)
        .status()
        .map_err(|e| e.to_string())?;
    if !status.success() {
        return Err(format!("shortcut command exited with {status}"));
    }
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
