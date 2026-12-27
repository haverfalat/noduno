use crate::tunnel;
use base64::Engine as _;
use ironrdp::connector::sspi::generator::NetworkRequest;
use ironrdp::connector::{
    AudioPlaybackMode, BitmapConfig, ClientConnector, Config, ConnectorError, ConnectorErrorExt,
    ConnectorResult, Credentials, DesktopSize, ServerName,
};
use ironrdp::graphics::image_processing::PixelFormat;
use ironrdp::input::{Database, MouseButton, MousePosition, Operation, Scancode, WheelRotations};
use ironrdp::pdu::gcc;
use ironrdp::pdu::rdp::capability_sets::{BitmapCodecs, MajorPlatformType, RailSupportLevel};
use ironrdp::pdu::rdp::client_info::{PerformanceFlags, TimezoneInfo};
use ironrdp::session::image::DecodedImage;
use ironrdp::session::{ActiveStageBuilder, ActiveStageOutput};
use ironrdp_tokio::{
    FramedWrite as _, TokioFramed, connect_begin, connect_finalize, mark_as_upgraded,
};
use jpeg_encoder::{ColorType, Encoder};
use serde::Serialize;
use std::collections::HashMap;
use std::sync::{Mutex, OnceLock};
use std::time::{Duration, Instant};
use tauri::{AppHandle, Emitter};
use tokio::net::TcpStream;
use tokio::sync::mpsc;

#[derive(Clone, Serialize)]
pub struct EmbeddedRdpInfo {
    pub session_key: String,
    pub local_port: u16,
    pub target: String,
    pub width: u16,
    pub height: u16,
}

#[derive(Clone, Serialize)]
struct RdpStatusEvent {
    session_key: String,
    state: String,
    width: u16,
    height: u16,
    message: String,
}

#[derive(Clone, Serialize)]
struct RdpFrameEvent {
    session_key: String,
    width: u16,
    height: u16,
    jpeg_b64: String,
}

enum RdpCmd {
    MouseMove { x: u16, y: u16 },
    MouseButton { button: u8, pressed: bool },
    Wheel { vertical: bool, delta: i16 },
    Key { scancode: u16, pressed: bool },
    Unicode { ch: char, pressed: bool },
    UnicodeTap { ch: char },
    CtrlAltDel,
    Disconnect,
}

static SESSIONS: OnceLock<Mutex<HashMap<String, mpsc::UnboundedSender<RdpCmd>>>> = OnceLock::new();

fn sessions() -> &'static Mutex<HashMap<String, mpsc::UnboundedSender<RdpCmd>>> {
    SESSIONS.get_or_init(|| Mutex::new(HashMap::new()))
}

struct NoopNetworkClient;

impl ironrdp_tokio::NetworkClient for NoopNetworkClient {
    async fn send(&mut self, _network_request: &NetworkRequest) -> ConnectorResult<Vec<u8>> {
        Err(ConnectorError::general(
            "KDC proxy network requests are not configured",
        ))
    }
}

#[allow(clippy::too_many_arguments)]
#[tauri::command]
pub fn start_embedded_rdp(
    app: AppHandle,
    server: String,
    token: String,
    device_id: i64,
    remote_host: String,
    remote_port: u16,
    username: String,
    password: String,
    domain: String,
    width: u16,
    height: u16,
) -> Result<EmbeddedRdpInfo, String> {
    let host = if remote_host.trim().is_empty() {
        "127.0.0.1".to_string()
    } else {
        remote_host.trim().to_string()
    };
    let port = if remote_port == 0 { 3389 } else { remote_port };
    let w = width.clamp(640, 3840);
    let h = height.clamp(480, 2160);
    let session_key = format!("rdp-inapp:{device_id}");
    let tunnel_key = format!("rdp-inapp-tun:{device_id}");

    // Stop any previous embedded RDP session on this device.
    let _ = stop_embedded_rdp(session_key.clone());

    let info = tunnel::start_port_forward_internal(
        tunnel_key.clone(),
        "rdp".to_string(),
        server,
        token,
        device_id,
        0,
        host.clone(),
        port,
    )?;

    let (tx, rx) = mpsc::unbounded_channel();
    if let Ok(mut map) = sessions().lock() {
        map.insert(session_key.clone(), tx);
    }

    let local_port = info.local_port;
    let target = info.target.clone();
    let sk = session_key.clone();
    let dom = if domain.trim().is_empty() {
        None
    } else {
        Some(domain.trim().to_string())
    };
    let user = username.trim().to_string();

    std::thread::spawn(move || {
        let rt = match tokio::runtime::Builder::new_current_thread()
            .enable_all()
            .build()
        {
            Ok(rt) => rt,
            Err(e) => {
                emit_status(&app, &sk, "error", w, h, format!("runtime error: {e}"));
                cleanup_session(&sk, &tunnel_key);
                return;
            }
        };
        let res = rt.block_on(run_rdp_session(
            &app,
            &sk,
            local_port,
            &host,
            user,
            password,
            dom,
            w,
            h,
            rx,
        ));
        match res {
            Ok(msg) => emit_status(&app, &sk, "disconnected", w, h, msg),
            Err(e) => emit_status(&app, &sk, "error", w, h, e),
        }
        cleanup_session(&sk, &tunnel_key);
    });

    Ok(EmbeddedRdpInfo {
        session_key,
        local_port,
        target,
        width: w,
        height: h,
    })
}

#[allow(clippy::too_many_arguments)]
#[tauri::command]
pub fn rdp_send_input(
    session_key: String,
    kind: String,
    x: Option<u16>,
    y: Option<u16>,
    button: Option<u8>,
    scancode: Option<u16>,
    pressed: Option<bool>,
    delta: Option<i16>,
    vertical: Option<bool>,
    text: Option<String>,
) -> Result<(), String> {
    let tx = {
        let map = sessions().lock().map_err(|e| e.to_string())?;
        map.get(&session_key).cloned()
    }
    .ok_or_else(|| "RDP session not active".to_string())?;

    match kind.as_str() {
        "mousemove" => {
            let _ = tx.send(RdpCmd::MouseMove {
                x: x.unwrap_or(0),
                y: y.unwrap_or(0),
            });
        }
        "mousebutton" => {
            let _ = tx.send(RdpCmd::MouseButton {
                button: button.unwrap_or(0),
                pressed: pressed.unwrap_or(false),
            });
        }
        "wheel" => {
            let _ = tx.send(RdpCmd::Wheel {
                vertical: vertical.unwrap_or(true),
                delta: delta.unwrap_or(0),
            });
        }
        "key" => {
            let _ = tx.send(RdpCmd::Key {
                scancode: scancode.unwrap_or(0),
                pressed: pressed.unwrap_or(false),
            });
        }
        "unicode" => {
            if let Some(s) = text {
                let is_down = pressed.unwrap_or(true);
                for ch in s.chars() {
                    let _ = tx.send(RdpCmd::Unicode {
                        ch,
                        pressed: is_down,
                    });
                }
            }
        }
        "unicode_tap" => {
            if let Some(s) = text {
                for ch in s.chars() {
                    let _ = tx.send(RdpCmd::UnicodeTap { ch });
                }
            }
        }
        "ctrl_alt_del" => {
            let _ = tx.send(RdpCmd::CtrlAltDel);
        }
        _ => {}
    }
    Ok(())
}

#[tauri::command]
pub fn stop_embedded_rdp(session_key: String) -> Result<(), String> {
    if let Ok(mut map) = sessions().lock() {
        if let Some(tx) = map.remove(&session_key) {
            let _ = tx.send(RdpCmd::Disconnect);
        }
    }
    Ok(())
}

fn cleanup_session(session_key: &str, tunnel_key: &str) {
    if let Ok(mut map) = sessions().lock() {
        map.remove(session_key);
    }
    let _ = tunnel::stop_tunnel(tunnel_key.to_string());
}

fn emit_status(app: &AppHandle, session_key: &str, state: &str, width: u16, height: u16, message: String) {
    let _ = app.emit(
        "rdp-status",
        RdpStatusEvent {
            session_key: session_key.to_string(),
            state: state.to_string(),
            width,
            height,
            message,
        },
    );
}

#[allow(clippy::too_many_arguments, deprecated)]
fn build_config(
    username: String,
    password: String,
    domain: Option<String>,
    width: u16,
    height: u16,
) -> Config {
    Config {
        desktop_size: DesktopSize { width, height },
        monitor_layout: None,
        desktop_scale_factor: 100,
        desktop_physical_size: None,
        desktop_orientation: None,
        device_scale_factor: None,
        monitor_extended_layout: None,
        relative_mouse_input: false,
        enable_tls: true,
        enable_credssp: true,
        enable_standard_rdp_security: true,
        credentials: Credentials::UsernamePassword { username, password },
        domain,
        client_build: 0,
        client_name: "noduno-admin".to_string(),
        keyboard_type: gcc::KeyboardType::IBM_ENHANCED,
        keyboard_subtype: 0,
        keyboard_functional_keys_count: 12,
        keyboard_layout: 0x0409,
        connection_type: gcc::ConnectionType::Lan,
        ime_file_name: String::new(),
        bitmap: Some(BitmapConfig {
            lossy_compression: true,
            color_depth: 32,
            codecs: BitmapCodecs(Vec::new()),
            drawing_orders: false,
        }),
        dig_product_id: String::new(),
        client_dir: "C:\\Windows\\System32\\mstscax.dll".to_string(),
        alternate_shell: String::new(),
        work_dir: String::new(),
        remote_application_mode: false,
        rail_support_level: RailSupportLevel::empty(),
        platform: MajorPlatformType::WINDOWS,
        hardware_id: None,
        request_data: None,
        autologon: false,
        enable_audio_playback: false,
        enable_audio_capture: false,
        redirect_multiple_audio_devices: false,
        audio_playback_mode: Some(AudioPlaybackMode::Disabled),
        performance_flags: PerformanceFlags::default(),
        license_cache: None,
        timezone_info: TimezoneInfo::default(),
        dynamic_time_zone: None,
        compression_type: None,
        enable_server_pointer: true,
        pointer_software_rendering: true,
        multitransport_flags: None,
        support_dyn_vc_gfx_protocol: false,
        rdp_version: gcc::RdpVersion::V5_PLUS,
    }
}

#[allow(clippy::too_many_arguments)]
async fn run_rdp_session(
    app: &AppHandle,
    session_key: &str,
    local_port: u16,
    remote_host: &str,
    username: String,
    password: String,
    domain: Option<String>,
    width: u16,
    height: u16,
    mut cmd_rx: mpsc::UnboundedReceiver<RdpCmd>,
) -> Result<String, String> {
    emit_status(
        app,
        session_key,
        "connecting",
        width,
        height,
        format!("Connecting to {remote_host} via 127.0.0.1:{local_port}..."),
    );

    let stream = TcpStream::connect(("127.0.0.1", local_port))
        .await
        .map_err(|e| format!("TCP connect failed: {e}"))?;
    let client_addr = stream
        .local_addr()
        .map_err(|e| format!("local addr failed: {e}"))?;
    let mut framed = TokioFramed::new(stream);

    let config = build_config(username, password, domain, width, height);
    let mut connector = ClientConnector::new(config, client_addr);

    let should_upgrade = connect_begin(&mut framed, &mut connector)
        .await
        .map_err(|e| format!("RDP handshake failed: {e}"))?;

    let initial_stream = framed.into_inner_no_leftover();
    let server_name_str = if remote_host.is_empty() {
        "localhost"
    } else {
        remote_host
    };
    let (upgraded_stream, server_cert) = ironrdp_tls::upgrade(initial_stream, server_name_str)
        .await
        .map_err(|e| format!("RDP TLS upgrade failed: {e}"))?;

    let server_public_key = ironrdp_tls::extract_tls_server_public_key(&server_cert)
        .ok_or_else(|| "Missing server TLS public key".to_string())?
        .to_vec();

    let upgraded = mark_as_upgraded(should_upgrade, &mut connector);
    let mut framed = TokioFramed::new(upgraded_stream);
    let mut net_client = NoopNetworkClient;

    let outcome = connect_finalize(
        upgraded,
        connector,
        &mut framed,
        &mut net_client,
        ServerName::new(server_name_str),
        server_public_key,
        None,
    )
    .await
    .map_err(|e| format!("RDP authentication/finalization failed: {e}"))?;

    let conn_result = outcome
        .into_connected()
        .map_err(|e| format!("RDP redirection not supported: {e}"))?;

    let actual_w = conn_result.desktop_size.width;
    let actual_h = conn_result.desktop_size.height;

    let mut image = DecodedImage::new(PixelFormat::RgbA32, actual_w, actual_h);
    let mut active_stage = ActiveStageBuilder {
        static_channels: conn_result.static_channels,
        user_channel_id: conn_result.user_channel_id,
        io_channel_id: conn_result.io_channel_id,
        message_channel_id: conn_result.message_channel_id,
        share_id: conn_result.share_id,
        compression_type: conn_result.compression_type,
        enable_server_pointer: true,
        pointer_software_rendering: true,
    }
    .build();

    emit_status(
        app,
        session_key,
        "connected",
        actual_w,
        actual_h,
        format!("Connected ({actual_w}x{actual_h})"),
    );

    let mut input_db = Database::new();
    let mut dirty = false;
    let mut last_emit = Instant::now() - Duration::from_millis(100);
    let mut frame_tick = tokio::time::interval(Duration::from_millis(33));
    frame_tick.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Skip);

    loop {
        tokio::select! {
            pdu_res = framed.read_pdu() => {
                let (action, payload) = match pdu_res {
                    Ok(v) => v,
                    Err(e) => return Err(format!("RDP connection closed: {e}")),
                };
                let outputs = active_stage
                    .process(&mut image, action, &payload, None)
                    .map_err(|e| format!("RDP session error: {e}"))?;

                for out in outputs {
                    match out {
                        ActiveStageOutput::ResponseFrame(frame) => {
                            framed
                                .write_all(&frame)
                                .await
                                .map_err(|e| format!("RDP write failed: {e}"))?;
                        }
                        ActiveStageOutput::GraphicsUpdate(_) => {
                            dirty = true;
                        }
                        ActiveStageOutput::Terminate(reason) => {
                            return Ok(format!("Session ended: {reason}"));
                        }
                        _ => {}
                    }
                }

                if dirty && last_emit.elapsed() >= Duration::from_millis(33) {
                    emit_frame(app, session_key, &image);
                    dirty = false;
                    last_emit = Instant::now();
                }
            }
            _ = frame_tick.tick() => {
                if dirty {
                    emit_frame(app, session_key, &image);
                    dirty = false;
                    last_emit = Instant::now();
                }
            }
            maybe_cmd = cmd_rx.recv() => {
                let Some(cmd) = maybe_cmd else {
                    break;
                };
                if matches!(cmd, RdpCmd::Disconnect) {
                    if let Ok(outputs) = active_stage.graceful_shutdown() {
                        for out in outputs {
                            if let ActiveStageOutput::ResponseFrame(frame) = out {
                                let _ = framed.write_all(&frame).await;
                            }
                        }
                    }
                    return Ok("Disconnected by user".to_string());
                }

                let ops = translate_cmd(cmd);
                if !ops.is_empty() {
                    let events = input_db.apply(ops);
                    if !events.is_empty() {
                        let outputs = active_stage
                            .process_fastpath_input(&mut image, &events)
                            .map_err(|e| format!("RDP input error: {e}"))?;
                        for out in outputs {
                            match out {
                                ActiveStageOutput::ResponseFrame(frame) => {
                                    framed
                                        .write_all(&frame)
                                        .await
                                        .map_err(|e| format!("RDP input write failed: {e}"))?;
                                }
                                ActiveStageOutput::GraphicsUpdate(_) => {
                                    dirty = true;
                                }
                                _ => {}
                            }
                        }
                    }
                }
            }
        }
    }

    Ok("RDP session closed".to_string())
}

fn translate_cmd(cmd: RdpCmd) -> Vec<Operation> {
    match cmd {
        RdpCmd::MouseMove { x, y } => vec![Operation::MouseMove(MousePosition { x, y })],
        RdpCmd::MouseButton { button, pressed } => {
            let btn = match button {
                0 => MouseButton::Left,
                1 => MouseButton::Middle,
                2 => MouseButton::Right,
                3 => MouseButton::X1,
                4 => MouseButton::X2,
                _ => return Vec::new(),
            };
            if pressed {
                vec![Operation::MouseButtonPressed(btn)]
            } else {
                vec![Operation::MouseButtonReleased(btn)]
            }
        }
        RdpCmd::Wheel { vertical, delta } => vec![Operation::WheelRotations(WheelRotations {
            is_vertical: vertical,
            rotation_units: delta,
        })],
        RdpCmd::Key { scancode, pressed } => {
            let sc = Scancode::from_u16(scancode);
            if pressed {
                vec![Operation::KeyPressed(sc)]
            } else {
                vec![Operation::KeyReleased(sc)]
            }
        }
        RdpCmd::Unicode { ch, pressed } => {
            if pressed {
                vec![Operation::UnicodeKeyPressed(ch)]
            } else {
                vec![Operation::UnicodeKeyReleased(ch)]
            }
        }
        RdpCmd::UnicodeTap { ch } => vec![
            Operation::UnicodeKeyPressed(ch),
            Operation::UnicodeKeyReleased(ch),
        ],
        RdpCmd::CtrlAltDel => {
            let ctrl = Scancode::from_u16(0x001D);
            let alt = Scancode::from_u16(0x0038);
            let del = Scancode::from_u16(0xE053);
            vec![
                Operation::KeyPressed(ctrl),
                Operation::KeyPressed(alt),
                Operation::KeyPressed(del),
                Operation::KeyReleased(del),
                Operation::KeyReleased(alt),
                Operation::KeyReleased(ctrl),
            ]
        }
        RdpCmd::Disconnect => Vec::new(),
    }
}

fn emit_frame(app: &AppHandle, session_key: &str, image: &DecodedImage) {
    let w = image.width();
    let h = image.height();
    if w == 0 || h == 0 {
        return;
    }
    let mut jpeg = Vec::with_capacity((usize::from(w) * usize::from(h)) / 6);
    let encoder = Encoder::new(&mut jpeg, 78);
    if encoder.encode(image.data(), w, h, ColorType::Rgba).is_err() {
        return;
    }
    let jpeg_b64 = base64::engine::general_purpose::STANDARD.encode(&jpeg);
    let _ = app.emit(
        "rdp-frame",
        RdpFrameEvent {
            session_key: session_key.to_string(),
            width: w,
            height: h,
            jpeg_b64,
        },
    );
}
