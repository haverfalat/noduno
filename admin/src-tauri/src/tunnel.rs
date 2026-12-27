use crate::pac::{cidr_net_mask, clear_system_pac, sync_rules, PacRule};
use crate::tunnel_proxy::{handle_proxy_client, parse_ipv4_cidr};
use crate::tunnel_ws::{open_agent_tcp_ws, relay_tcp_ws};
use serde::Serialize;
use std::collections::HashMap;
use std::net::SocketAddr;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex, OnceLock};
use tokio::net::TcpListener;
use tokio::sync::oneshot;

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
    pub last_error: String,
}

struct ActiveTunnel {
    info: TunnelInfo,
    active_conns: Arc<AtomicU64>,
    bytes_in: Arc<AtomicU64>,
    bytes_out: Arc<AtomicU64>,
    last_error: Arc<Mutex<String>>,
    pac_rule: Option<PacRule>,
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

fn sync_pac_from_tunnels() {
    let rules: Vec<PacRule> = tunnels()
        .lock()
        .unwrap()
        .values()
        .filter_map(|t| t.pac_rule.clone())
        .collect();
    sync_rules(rules);
}

fn bind_local(port: u16, label: &str) -> Result<(std::net::TcpListener, u16), String> {
    let listener = std::net::TcpListener::bind(SocketAddr::from(([127, 0, 0, 1], port)))
        .map_err(|e| format!("bind {label} 127.0.0.1:{port} failed: {e}"))?;
    listener.set_nonblocking(true).map_err(|e| e.to_string())?;
    let actual = listener.local_addr().map_err(|e| e.to_string())?.port();
    Ok((listener, actual))
}

pub fn stop_tunnel_internal(key: &str) -> bool {
    let removed = {
        let mut map = tunnels().lock().unwrap();
        map.remove(key).map(|mut t| {
            if let Some(tx) = t.stop_tx.take() {
                let _ = tx.send(());
            }
        }).is_some()
    };
    if removed {
        sync_pac_from_tunnels();
    }
    removed
}

pub fn stop_all_tunnels() {
    {
        let mut map = tunnels().lock().unwrap();
        for (_, mut t) in map.drain() {
            if let Some(tx) = t.stop_tx.take() {
                let _ = tx.send(());
            }
        }
    }
    clear_system_pac();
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
    stop_tunnel_internal(&key);
    let (std_listener, actual_port) = bind_local(local_port, "port forward")?;

    let active_conns = Arc::new(AtomicU64::new(0));
    let bytes_in = Arc::new(AtomicU64::new(0));
    let bytes_out = Arc::new(AtomicU64::new(0));
    let last_error = Arc::new(Mutex::new(String::new()));
    let (stop_tx, mut stop_rx) = oneshot::channel::<()>();

    let info = TunnelInfo {
        key: key.clone(),
        kind: "port_forward".to_string(),
        device_id,
        local_port: actual_port,
        target: format!("{remote_host}:{remote_port}"),
        active_conns: 0,
        bytes_in: 0,
        bytes_out: 0,
        last_error: String::new(),
    };

    let (ac, bi, bo, le) = (
        active_conns.clone(),
        bytes_in.clone(),
        bytes_out.clone(),
        last_error.clone(),
    );
    runtime().spawn(async move {
        let Ok(listener) = TcpListener::from_std(std_listener) else { return };
        loop {
            tokio::select! {
                _ = &mut stop_rx => break,
                accepted = listener.accept() => {
                    let Ok((stream, _)) = accepted else { break };
                    let (srv, tok, rh) = (server.clone(), token.clone(), remote_host.clone());
                    let (ac2, bi2, bo2, le2) = (ac.clone(), bi.clone(), bo.clone(), le.clone());
                    tokio::spawn(async move {
                        ac2.fetch_add(1, Ordering::Relaxed);
                        match open_agent_tcp_ws(&srv, &tok, device_id, &rh, remote_port).await {
                            Ok(ws) => {
                                if let Ok(mut g) = le2.lock() { g.clear(); }
                                relay_tcp_ws(stream, ws, bi2, bo2).await;
                            }
                            Err(err) => {
                                if let Ok(mut g) = le2.lock() { *g = err; }
                            }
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
            last_error,
            pac_rule: None,
            stop_tx: Some(stop_tx),
        },
    );
    Ok(info)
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
    let (std_listener, actual_port) = bind_local(local_port, "CIDR proxy")?;

    let active_conns = Arc::new(AtomicU64::new(0));
    let bytes_in = Arc::new(AtomicU64::new(0));
    let bytes_out = Arc::new(AtomicU64::new(0));
    let last_error = Arc::new(Mutex::new(String::new()));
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
        last_error: String::new(),
    };

    let (ac, bi, bo, le) = (
        active_conns.clone(),
        bytes_in.clone(),
        bytes_out.clone(),
        last_error.clone(),
    );
    runtime().spawn(async move {
        let Ok(listener) = TcpListener::from_std(std_listener) else { return };
        loop {
            tokio::select! {
                _ = &mut stop_rx => break,
                accepted = listener.accept() => {
                    let Ok((stream, _)) = accepted else { break };
                    let (srv, tok) = (server.clone(), token.clone());
                    let (ac2, bi2, bo2, le2) = (ac.clone(), bi.clone(), bo.clone(), le.clone());
                    tokio::spawn(async move {
                        ac2.fetch_add(1, Ordering::Relaxed);
                        handle_proxy_client(stream, srv, tok, device_id, net_base, net_mask, bi2, bo2, le2).await;
                        ac2.fetch_sub(1, Ordering::Relaxed);
                    });
                }
            }
        }
    });

    let (net, mask) = cidr_net_mask(net_base, net_mask);
    tunnels().lock().unwrap().insert(
        key,
        ActiveTunnel {
            info: info.clone(),
            active_conns,
            bytes_in,
            bytes_out,
            last_error,
            pac_rule: Some(PacRule { net, mask, port: actual_port }),
            stop_tx: Some(stop_tx),
        },
    );
    sync_pac_from_tunnels();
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
            info.last_error = t.last_error.lock().map(|g| g.clone()).unwrap_or_default();
            info
        })
        .collect()
}
