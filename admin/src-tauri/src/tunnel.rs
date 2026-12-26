use futures_util::{SinkExt, StreamExt};
use serde::{Deserialize, Serialize};
use std::collections::HashMap;
use std::net::{Ipv4Addr, SocketAddr};
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex, OnceLock};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::{TcpListener, TcpStream};
use tokio::sync::oneshot;
use tokio_tungstenite::tungstenite::client::IntoClientRequest;
use tokio_tungstenite::tungstenite::http::header::AUTHORIZATION;
use tokio_tungstenite::tungstenite::Message;

#[derive(Serialize, Clone)]
pub struct TunnelInfo {
    pub key: String,
    pub kind: String,
    pub device_id: i64,
    pub local_port: u16,
    pub target: String,
    pub active_conns: u64,
    pub bytes_in: u64,
    pub bytes_out: u64,
}

struct ActiveTunnel {
    info: TunnelInfo,
    active_conns: Arc<AtomicU64>,
    bytes_in: Arc<AtomicU64>,
    bytes_out: Arc<AtomicU64>,
    stop_tx: Option<oneshot::Sender<()>>,
}

static TUNNELS: OnceLock<Mutex<HashMap<String, ActiveTunnel>>> = OnceLock::new();
static RUNTIME: OnceLock<tokio::runtime::Runtime> = OnceLock::new();

fn tunnels() -> &'static Mutex<HashMap<String, ActiveTunnel>> {
    TUNNELS.get_or_init(|| Mutex::new(HashMap::new()))
}

pub fn runtime() -> &'static tokio::runtime::Runtime {
    RUNTIME.get_or_init(|| {
        tokio::runtime::Builder::new_multi_thread()
            .enable_all()
            .build()
            .expect("tokio runtime")
    })
}

#[derive(Deserialize)]
struct SessionResp {
    #[serde(alias = "ID", alias = "id")]
    id: String,
}

#[derive(Deserialize)]
struct PortForwardReply {
    kind: String,
    #[serde(default)]
    error: String,
}

fn ws_url(server: &str, session_id: &str) -> String {
    let base = server.trim().trim_end_matches('/');
    let ws = if let Some(rest) = base.strip_prefix("https://") {
        format!("wss://{rest}")
    } else if let Some(rest) = base.strip_prefix("http://") {
        format!("ws://{rest}")
    } else {
        format!("ws://{base}")
    };
    format!("{ws}/admin/sessions/{session_id}")
}

async fn open_agent_tcp_ws(
    server: &str,
    token: &str,
    device_id: i64,
    remote_host: &str,
    remote_port: u16,
) -> Result<
    tokio_tungstenite::WebSocketStream<tokio_tungstenite::MaybeTlsStream<TcpStream>>,
    String,
> {
    let client = reqwest::Client::new();
    let url = format!(
        "{}/devices/{}/sessions",
        server.trim().trim_end_matches('/'),
        device_id
    );
    let resp = client
        .post(&url)
        .header(AUTHORIZATION, format!("Bearer {token}"))
        .json(&serde_json::json!({ "Kind": "port_forward" }))
        .send()
        .await
        .map_err(|e| format!("session request failed: {e}"))?;
    if !resp.status().is_success() {
        return Err(format!("session creation failed: HTTP {}", resp.status()));
    }
    let s: SessionResp = resp.json().await.map_err(|e| e.to_string())?;
    let ws_endpoint = ws_url(server, &s.id);
    let mut req = ws_endpoint
        .into_client_request()
        .map_err(|e| e.to_string())?;
    req.headers_mut().insert(
        AUTHORIZATION,
        format!("Bearer {token}").parse().map_err(|e: _| format!("{e}"))?,
    );

    let (mut ws, _) = tokio_tungstenite::connect_async(req)
        .await
        .map_err(|e| format!("ws connect failed: {e}"))?;

    let open_msg = serde_json::json!({
        "kind": "open",
        "host": remote_host,
        "port": remote_port
    })
    .to_string();
    ws.send(Message::Text(open_msg.into()))
        .await
        .map_err(|e| format!("open send failed: {e}"))?;

    while let Some(msg) = ws.next().await {
        match msg.map_err(|e| e.to_string())? {
            Message::Text(txt) => {
                let rep: PortForwardReply =
                    serde_json::from_str(&txt).map_err(|e| e.to_string())?;
                if rep.kind == "ready" {
                    return Ok(ws);
                }
                if rep.kind == "error" {
                    return Err(if rep.error.is_empty() {
                        "remote dial failed".to_string()
                    } else {
                        rep.error
                    });
                }
            }
            Message::Close(_) => return Err("session closed before ready".to_string()),
            _ => {}
        }
    }
    Err("session ended before ready".to_string())
}

async fn relay_tcp_ws(
    mut tcp: TcpStream,
    ws: tokio_tungstenite::WebSocketStream<tokio_tungstenite::MaybeTlsStream<TcpStream>>,
    bytes_in: Arc<AtomicU64>,
    bytes_out: Arc<AtomicU64>,
) {
    let _ = tcp.set_nodelay(true);
    let (mut tcp_r, mut tcp_w) = tcp.into_split();
    let (mut ws_w, mut ws_r) = ws.split();

    let to_ws = async {
        let mut buf = vec![0u8; 32 * 1024];
        loop {
            match tcp_r.read(&mut buf).await {
                Ok(0) | Err(_) => break,
                Ok(n) => {
                    bytes_out.fetch_add(n as u64, Ordering::Relaxed);
                    if ws_w
                        .send(Message::Binary(buf[..n].to_vec().into()))
                        .await
                        .is_err()
                    {
                        break;
                    }
                }
            }
        }
        let _ = ws_w.close().await;
    };

    let to_tcp = async {
        while let Some(Ok(msg)) = ws_r.next().await {
            match msg {
                Message::Binary(data) => {
                    bytes_in.fetch_add(data.len() as u64, Ordering::Relaxed);
                    if tcp_w.write_all(&data).await.is_err() {
                        break;
                    }
                }
                Message::Close(_) => break,
                _ => {}
            }
        }
        let _ = tcp_w.shutdown().await;
    };

    tokio::select! {
        _ = to_ws => {}
        _ = to_tcp => {}
    }
}

pub fn start_port_forward_internal(
    key: String,
    kind: String,
    server: String,
    token: String,
    device_id: i64,
    local_port: u16,
    remote_host: String,
    remote_port: u16,
) -> Result<TunnelInfo, String> {
    stop_tunnel_internal(&key);
    let bind_addr = SocketAddr::from(([127, 0, 0, 1], local_port));
    let std_listener = std::net::TcpListener::bind(bind_addr)
        .map_err(|e| format!("bind 127.0.0.1:{local_port} failed: {e}"))?;
    std_listener
        .set_nonblocking(true)
        .map_err(|e| e.to_string())?;
    let actual_port = std_listener.local_addr().map_err(|e| e.to_string())?.port();

    let active_conns = Arc::new(AtomicU64::new(0));
    let bytes_in = Arc::new(AtomicU64::new(0));
    let bytes_out = Arc::new(AtomicU64::new(0));
    let (stop_tx, mut stop_rx) = oneshot::channel::<()>();

    let info = TunnelInfo {
        key: key.clone(),
        kind,
        device_id,
        local_port: actual_port,
        target: format!("{remote_host}:{remote_port}"),
        active_conns: 0,
        bytes_in: 0,
        bytes_out: 0,
    };

    let ac = active_conns.clone();
    let bi = bytes_in.clone();
    let bo = bytes_out.clone();
    runtime().spawn(async move {
        let Ok(listener) = TcpListener::from_std(std_listener) else {
            return;
        };
        loop {
            tokio::select! {
                _ = &mut stop_rx => break,
                accepted = listener.accept() => {
                    let Ok((stream, _)) = accepted else { break };
                    let srv = server.clone();
                    let tok = token.clone();
                    let rh = remote_host.clone();
                    let ac2 = ac.clone();
                    let bi2 = bi.clone();
                    let bo2 = bo.clone();
                    tokio::spawn(async move {
                        ac2.fetch_add(1, Ordering::Relaxed);
                        if let Ok(ws) = open_agent_tcp_ws(&srv, &tok, device_id, &rh, remote_port).await {
                            relay_tcp_ws(stream, ws, bi2, bo2).await;
                        }
                        ac2.fetch_sub(1, Ordering::Relaxed);
                    });
                }
            }
        }
    });

    tunnels().lock().unwrap().insert(
        key,
        ActiveTunnel {
            info: info.clone(),
            active_conns,
            bytes_in,
            bytes_out,
            stop_tx: Some(stop_tx),
        },
    );
    Ok(info)
}

fn parse_ipv4_cidr(cidr: &str) -> Result<(u32, u32), String> {
    let (ip_str, prefix_str) = cidr
        .trim()
        .split_once('/')
        .ok_or_else(|| "CIDR must be in a.b.c.d/prefix format".to_string())?;
    let ip: Ipv4Addr = ip_str
        .parse()
        .map_err(|_| format!("invalid IPv4 address: {ip_str}"))?;
    let prefix: u32 = prefix_str
        .parse()
        .map_err(|_| format!("invalid prefix length: {prefix_str}"))?;
    if prefix > 32 {
        return Err("IPv4 prefix must be 0..32".to_string());
    }
    let mask = if prefix == 0 {
        0u32
    } else {
        !0u32 << (32 - prefix)
    };
    Ok((u32::from(ip) & mask, mask))
}

async fn handle_socks5_client(
    mut stream: TcpStream,
    server: String,
    token: String,
    device_id: i64,
    net_base: u32,
    net_mask: u32,
    bytes_in: Arc<AtomicU64>,
    bytes_out: Arc<AtomicU64>,
) {
    let mut head = [0u8; 2];
    if stream.read_exact(&mut head).await.is_err() || head[0] != 5 {
        return;
    }
    let mut methods = vec![0u8; head[1] as usize];
    if stream.read_exact(&mut methods).await.is_err() {
        return;
    }
    if stream.write_all(&[5, 0]).await.is_err() {
        return;
    }

    let mut req = [0u8; 4];
    if stream.read_exact(&mut req).await.is_err() || req[0] != 5 || req[1] != 1 {
        let _ = stream
            .write_all(&[5, 7, 0, 1, 0, 0, 0, 0, 0, 0])
            .await;
        return;
    }

    let target_host = match req[3] {
        1 => {
            let mut ip_bytes = [0u8; 4];
            if stream.read_exact(&mut ip_bytes).await.is_err() {
                return;
            }
            let ip = Ipv4Addr::from(ip_bytes);
            if (u32::from(ip) & net_mask) != net_base {
                let _ = stream
                    .write_all(&[5, 2, 0, 1, 0, 0, 0, 0, 0, 0])
                    .await;
                return;
            }
            ip.to_string()
        }
        3 => {
            let mut len = [0u8; 1];
            if stream.read_exact(&mut len).await.is_err() {
                return;
            }
            let mut dom = vec![0u8; len[0] as usize];
            if stream.read_exact(&mut dom).await.is_err() {
                return;
            }
            String::from_utf8_lossy(&dom).to_string()
        }
        _ => {
            let _ = stream
                .write_all(&[5, 8, 0, 1, 0, 0, 0, 0, 0, 0])
                .await;
            return;
        }
    };

    let mut port_buf = [0u8; 2];
    if stream.read_exact(&mut port_buf).await.is_err() {
        return;
    }
    let port = u16::from_be_bytes(port_buf);

    match open_agent_tcp_ws(&server, &token, device_id, &target_host, port).await {
        Ok(ws) => {
            if stream
                .write_all(&[5, 0, 0, 1, 127, 0, 0, 1, 0, 0])
                .await
                .is_err()
            {
                return;
            }
            relay_tcp_ws(stream, ws, bytes_in, bytes_out).await;
        }
        Err(_) => {
            let _ = stream
                .write_all(&[5, 4, 0, 1, 0, 0, 0, 0, 0, 0])
                .await;
        }
    }
}

pub fn stop_tunnel_internal(key: &str) -> bool {
    if let Some(mut t) = tunnels().lock().unwrap().remove(key) {
        if let Some(tx) = t.stop_tx.take() {
            let _ = tx.send(());
        }
        return true;
    }
    false
}

#[tauri::command]
pub fn start_port_forward(
    server: String,
    token: String,
    device_id: i64,
    rule_id: i64,
    local_port: u16,
    remote_host: String,
    remote_port: u16,
) -> Result<TunnelInfo, String> {
    let key = format!("pf:{device_id}:{rule_id}");
    start_port_forward_internal(
        key,
        "port_forward".to_string(),
        server,
        token,
        device_id,
        local_port,
        remote_host,
        remote_port,
    )
}

#[tauri::command]
pub fn start_cidr_proxy(
    server: String,
    token: String,
    device_id: i64,
    rule_id: i64,
    cidr: String,
    local_port: u16,
) -> Result<TunnelInfo, String> {
    let (net_base, net_mask) = parse_ipv4_cidr(&cidr)?;
    let key = format!("vpn:{device_id}:{rule_id}");
    stop_tunnel_internal(&key);

    let bind_addr = SocketAddr::from(([127, 0, 0, 1], local_port));
    let std_listener = std::net::TcpListener::bind(bind_addr)
        .map_err(|e| format!("bind SOCKS5 127.0.0.1:{local_port} failed: {e}"))?;
    std_listener
        .set_nonblocking(true)
        .map_err(|e| e.to_string())?;
    let actual_port = std_listener.local_addr().map_err(|e| e.to_string())?.port();

    let active_conns = Arc::new(AtomicU64::new(0));
    let bytes_in = Arc::new(AtomicU64::new(0));
    let bytes_out = Arc::new(AtomicU64::new(0));
    let (stop_tx, mut stop_rx) = oneshot::channel::<()>();

    let info = TunnelInfo {
        key: key.clone(),
        kind: "cidr_socks5".to_string(),
        device_id,
        local_port: actual_port,
        target: cidr.clone(),
        active_conns: 0,
        bytes_in: 0,
        bytes_out: 0,
    };

    let ac = active_conns.clone();
    let bi = bytes_in.clone();
    let bo = bytes_out.clone();
    runtime().spawn(async move {
        let Ok(listener) = TcpListener::from_std(std_listener) else {
            return;
        };
        loop {
            tokio::select! {
                _ = &mut stop_rx => break,
                accepted = listener.accept() => {
                    let Ok((stream, _)) = accepted else { break };
                    let srv = server.clone();
                    let tok = token.clone();
                    let ac2 = ac.clone();
                    let bi2 = bi.clone();
                    let bo2 = bo.clone();
                    tokio::spawn(async move {
                        ac2.fetch_add(1, Ordering::Relaxed);
                        handle_socks5_client(stream, srv, tok, device_id, net_base, net_mask, bi2, bo2).await;
                        ac2.fetch_sub(1, Ordering::Relaxed);
                    });
                }
            }
        }
    });

    tunnels().lock().unwrap().insert(
        key,
        ActiveTunnel {
            info: info.clone(),
            active_conns,
            bytes_in,
            bytes_out,
            stop_tx: Some(stop_tx),
        },
    );
    Ok(info)
}

#[tauri::command]
pub fn stop_tunnel(key: String) -> bool {
    stop_tunnel_internal(&key)
}

#[tauri::command]
pub fn list_tunnels() -> Vec<TunnelInfo> {
    tunnels()
        .lock()
        .unwrap()
        .values()
        .map(|t| {
            let mut info = t.info.clone();
            info.active_conns = t.active_conns.load(Ordering::Relaxed);
            info.bytes_in = t.bytes_in.load(Ordering::Relaxed);
            info.bytes_out = t.bytes_out.load(Ordering::Relaxed);
            info
        })
        .collect()
}
