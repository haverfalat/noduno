use crate::tunnel_ws::{encode_data_frame, open_agent_tcp_ws, relay_tcp_ws, PORT_FORWARD_CHUNK_SIZE};
use futures_util::SinkExt;
use std::net::Ipv4Addr;
use std::sync::atomic::AtomicU64;
use std::sync::{Arc, Mutex};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::TcpStream;

pub fn parse_ipv4_cidr(cidr: &str) -> Result<(u32, u32), String> {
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
    let mask = if prefix == 0 { 0u32 } else { !0u32 << (32 - prefix) };
    Ok((u32::from(ip) & mask, mask))
}

fn ip_in_cidr(host: &str, net_base: u32, net_mask: u32) -> bool {
    host.parse::<Ipv4Addr>()
        .map(|ip| (u32::from(ip) & net_mask) == net_base)
        .unwrap_or(true)
}

fn set_err(slot: &Arc<Mutex<String>>, msg: String) {
    if let Ok(mut g) = slot.lock() {
        *g = msg;
    }
}

pub async fn handle_proxy_client(
    stream: TcpStream,
    server: String,
    token: String,
    device_id: i64,
    net_base: u32,
    net_mask: u32,
    bytes_in: Arc<AtomicU64>,
    bytes_out: Arc<AtomicU64>,
    last_error: Arc<Mutex<String>>,
) {
    let mut first = [0u8; 1];
    if stream.peek(&mut first).await.is_err() {
        return;
    }
    if first[0] == 5 {
        handle_socks5(
            stream, server, token, device_id, net_base, net_mask, bytes_in, bytes_out, last_error,
        )
        .await;
    } else {
        handle_http(
            stream, server, token, device_id, net_base, net_mask, bytes_in, bytes_out, last_error,
        )
        .await;
    }
}

async fn handle_http(
    mut stream: TcpStream,
    server: String,
    token: String,
    device_id: i64,
    net_base: u32,
    net_mask: u32,
    bytes_in: Arc<AtomicU64>,
    bytes_out: Arc<AtomicU64>,
    last_error: Arc<Mutex<String>>,
) {
    let mut head = Vec::with_capacity(2048);
    let mut tmp = [0u8; 1024];
    loop {
        let Ok(n) = stream.read(&mut tmp).await else { return };
        if n == 0 {
            return;
        }
        head.extend_from_slice(&tmp[..n]);
        if head.windows(4).any(|w| w == b"\r\n\r\n") || head.len() > 16 * 1024 {
            break;
        }
    }
    let req_str = String::from_utf8_lossy(&head);
    let mut parts = req_str.lines().next().unwrap_or("").split_whitespace();
    let (method, target, version) = (
        parts.next().unwrap_or(""),
        parts.next().unwrap_or(""),
        parts.next().unwrap_or("HTTP/1.1"),
    );

    if method.eq_ignore_ascii_case("CONNECT") {
        let (host, port) = match target.rsplit_once(':') {
            Some((h, p)) => (h.trim_matches(['[', ']']), p.parse::<u16>().unwrap_or(443)),
            None => (target, 443),
        };
        if !ip_in_cidr(host, net_base, net_mask) {
            let _ = stream.write_all(b"HTTP/1.1 403 Forbidden\r\n\r\n").await;
            return;
        }
        match open_agent_tcp_ws(&server, &token, device_id, host, port).await {
            Ok(ws) => {
                set_err(&last_error, String::new());
                if stream
                    .write_all(b"HTTP/1.1 200 Connection Established\r\n\r\n")
                    .await
                    .is_ok()
                {
                    relay_tcp_ws(stream, ws, bytes_in, bytes_out).await;
                }
            }
            Err(err) => {
                set_err(&last_error, err);
                let _ = stream.write_all(b"HTTP/1.1 502 Bad Gateway\r\n\r\n").await;
            }
        }
        return;
    }

    let stripped = target
        .strip_prefix("http://")
        .or_else(|| target.strip_prefix("https://"))
        .unwrap_or(target);
    let (authority, path) = match stripped.find('/') {
        Some(idx) => (&stripped[..idx], &stripped[idx..]),
        None => (stripped, "/"),
    };
    let (host, port) = match authority.rsplit_once(':') {
        Some((h, p)) => (h.trim_matches(['[', ']']), p.parse::<u16>().unwrap_or(80)),
        None => (authority, 80),
    };
    if host.is_empty() || !ip_in_cidr(host, net_base, net_mask) {
        let _ = stream.write_all(b"HTTP/1.1 403 Forbidden\r\n\r\n").await;
        return;
    }
    match open_agent_tcp_ws(&server, &token, device_id, host, port).await {
        Ok(mut ws) => {
            set_err(&last_error, String::new());
            let rest_idx = head
                .windows(2)
                .position(|w| w == b"\r\n")
                .map(|i| i + 2)
                .unwrap_or(head.len());
            let mut forwarded = format!("{method} {path} {version}\r\n").into_bytes();
            forwarded.extend_from_slice(&head[rest_idx..]);
            for chunk in forwarded.chunks(PORT_FORWARD_CHUNK_SIZE) {
                if ws.send(encode_data_frame(chunk)).await.is_err() {
                    return;
                }
            }
            relay_tcp_ws(stream, ws, bytes_in, bytes_out).await;
        }
        Err(err) => {
            set_err(&last_error, err);
            let _ = stream.write_all(b"HTTP/1.1 502 Bad Gateway\r\n\r\n").await;
        }
    }
}

async fn handle_socks5(
    mut stream: TcpStream,
    server: String,
    token: String,
    device_id: i64,
    net_base: u32,
    net_mask: u32,
    bytes_in: Arc<AtomicU64>,
    bytes_out: Arc<AtomicU64>,
    last_error: Arc<Mutex<String>>,
) {
    let mut head = [0u8; 2];
    if stream.read_exact(&mut head).await.is_err() || head[0] != 5 {
        return;
    }
    let mut methods = vec![0u8; head[1] as usize];
    if stream.read_exact(&mut methods).await.is_err() || stream.write_all(&[5, 0]).await.is_err() {
        return;
    }

    let mut req = [0u8; 4];
    if stream.read_exact(&mut req).await.is_err() || req[0] != 5 || req[1] != 1 {
        let _ = stream.write_all(&[5, 7, 0, 1, 0, 0, 0, 0, 0, 0]).await;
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
                let _ = stream.write_all(&[5, 2, 0, 1, 0, 0, 0, 0, 0, 0]).await;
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
            let _ = stream.write_all(&[5, 8, 0, 1, 0, 0, 0, 0, 0, 0]).await;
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
            set_err(&last_error, String::new());
            if stream
                .write_all(&[5, 0, 0, 1, 127, 0, 0, 1, 0, 0])
                .await
                .is_ok()
            {
                relay_tcp_ws(stream, ws, bytes_in, bytes_out).await;
            }
        }
        Err(err) => {
            set_err(&last_error, err);
            let _ = stream.write_all(&[5, 4, 0, 1, 0, 0, 0, 0, 0, 0]).await;
        }
    }
}
