use crate::tunnel;
use serde::Serialize;
use std::process::Command;

#[derive(Serialize)]
pub struct RdpSessionInfo {
    pub tunnel_key: String,
    pub local_port: u16,
    pub target: String,
    pub launcher: String,
}

#[tauri::command]
pub fn launch_rdp(
    server: String,
    token: String,
    device_id: i64,
    remote_host: String,
    remote_port: u16,
    username: String,
    domain: String,
    fullscreen: bool,
    width: u32,
    height: u32,
) -> Result<RdpSessionInfo, String> {
    let host = if remote_host.trim().is_empty() {
        "127.0.0.1".to_string()
    } else {
        remote_host.trim().to_string()
    };
    let port = if remote_port == 0 { 3389 } else { remote_port };
    let key = format!("rdp:{device_id}");

    let info = tunnel::start_port_forward_internal(
        key.clone(),
        "rdp".to_string(),
        server,
        token,
        device_id,
        0,
        host,
        port,
    )?;

    let full_user = if !domain.trim().is_empty() && !username.trim().is_empty() {
        format!("{}\\{}", domain.trim(), username.trim())
    } else {
        username.trim().to_string()
    };

    let launcher = spawn_rdp_client(info.local_port, &full_user, fullscreen, width, height)?;
    Ok(RdpSessionInfo {
        tunnel_key: key,
        local_port: info.local_port,
        target: info.target,
        launcher,
    })
}

#[cfg(target_os = "windows")]
fn spawn_rdp_client(
    local_port: u16,
    username: &str,
    fullscreen: bool,
    width: u32,
    height: u32,
) -> Result<String, String> {
    use std::fs;
    let w = if width >= 640 { width } else { 1440 };
    let h = if height >= 480 { height } else { 900 };
    let mode = if fullscreen { 2 } else { 1 };
    let mut content = format!(
        "full address:s:127.0.0.1:{local_port}\r\n\
         prompt for credentials:i:1\r\n\
         screen mode id:i:{mode}\r\n\
         desktopwidth:i:{w}\r\n\
         desktopheight:i:{h}\r\n\
         redirectclipboard:i:1\r\n\
         authentication level:i:2\r\n\
         negotiate security layer:i:1\r\n"
    );
    if !username.is_empty() {
        content.push_str(&format!("username:s:{username}\r\n"));
    }
    let path = std::env::temp_dir().join(format!("noduno-rdp-{local_port}.rdp"));
    fs::write(&path, content).map_err(|e| format!("write rdp file: {e}"))?;
    Command::new("mstsc.exe")
        .arg(&path)
        .spawn()
        .map_err(|e| format!("launch mstsc.exe: {e}"))?;
    Ok("mstsc.exe".to_string())
}

#[cfg(target_os = "macos")]
fn spawn_rdp_client(
    local_port: u16,
    username: &str,
    _fullscreen: bool,
    _width: u32,
    _height: u32,
) -> Result<String, String> {
    let mut uri = format!("rdp://full%20address=s:127.0.0.1:{local_port}&prompt%20for%20credentials=i:1");
    if !username.is_empty() {
        uri.push_str(&format!("&username=s:{username}"));
    }
    Command::new("open")
        .arg(&uri)
        .spawn()
        .map_err(|e| format!("launch RDP client: {e}"))?;
    Ok("open (rdp://)".to_string())
}

#[cfg(target_os = "linux")]
fn spawn_rdp_client(
    local_port: u16,
    username: &str,
    fullscreen: bool,
    width: u32,
    height: u32,
) -> Result<String, String> {
    let w = if width >= 640 { width } else { 1440 };
    let h = if height >= 480 { height } else { 900 };
    for bin in ["xfreerdp3", "xfreerdp"] {
        let mut cmd = Command::new(bin);
        cmd.arg(format!("/v:127.0.0.1:{local_port}"))
            .arg("/cert:tofu")
            .arg("+clipboard");
        if fullscreen {
            cmd.arg("/f");
        } else {
            cmd.arg(format!("/size:{w}x{h}"));
        }
        if !username.is_empty() {
            cmd.arg(format!("/u:{username}"));
        }
        if cmd.spawn().is_ok() {
            return Ok(bin.to_string());
        }
    }
    if Command::new("remmina")
        .arg("-c")
        .arg(format!("rdp://127.0.0.1:{local_port}"))
        .spawn()
        .is_ok()
    {
        return Ok("remmina".to_string());
    }
    Ok("tunnel-only (connect your RDP client to 127.0.0.1)".to_string())
}

#[cfg(not(any(target_os = "windows", target_os = "macos", target_os = "linux")))]
fn spawn_rdp_client(
    _local_port: u16,
    _username: &str,
    _fullscreen: bool,
    _width: u32,
    _height: u32,
) -> Result<String, String> {
    Ok("tunnel-only".to_string())
}
