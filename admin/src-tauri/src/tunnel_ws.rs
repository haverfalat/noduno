use base64::engine::general_purpose::STANDARD as B64;
use base64::Engine;
use futures_util::{SinkExt, StreamExt};
use serde::Deserialize;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::Arc;
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::TcpStream;
use tokio_tungstenite::tungstenite::client::IntoClientRequest;
use tokio_tungstenite::tungstenite::http::header::AUTHORIZATION;
use tokio_tungstenite::tungstenite::Message;

pub const PORT_FORWARD_CHUNK_SIZE: usize = 32 * 1024;

pub type AgentWs =
    tokio_tungstenite::WebSocketStream<tokio_tungstenite::MaybeTlsStream<TcpStream>>;

#[derive(Deserialize)]
#[serde(untagged)]
enum SessionResp {
    Str(String),
    Obj {
        #[serde(alias = "ID", alias = "id")]
        id: String,
    },
}

impl SessionResp {
    fn into_id(self) -> String {
        match self {
            SessionResp::Str(s) => s,
            SessionResp::Obj { id } => id,
        }
    }
}

#[derive(Deserialize)]
struct PortForwardFrame {
    kind: String,
    #[serde(default)]
    data: String,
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
    format!("{ws}/sessions/{session_id}")
}

pub fn encode_data_frame(bytes: &[u8]) -> Message {
    let text = serde_json::json!({
        "kind": "data",
        "data": B64.encode(bytes)
    })
    .to_string();
    Message::Text(text.into())
}

pub async fn open_agent_tcp_ws(
    server: &str,
    token: &str,
    device_id: i64,
    remote_host: &str,
    remote_port: u16,
) -> Result<AgentWs, String> {
    let client = reqwest::Client::new();
    let url = format!(
        "{}/devices/{}/sessions",
        server.trim().trim_end_matches('/'),
        device_id
    );
    let resp = client
        .post(&url)
        .header(AUTHORIZATION, format!("Bearer {token}"))
        .json(&"port_forward")
        .send()
        .await
        .map_err(|e| format!("session request failed: {e}"))?;
    if !resp.status().is_success() {
        let status = resp.status();
        let body = resp.text().await.unwrap_or_default();
        return Err(format!("session creation failed: HTTP {status} {body}"));
    }
    let session_id = resp
        .json::<SessionResp>()
        .await
        .map_err(|e| e.to_string())?
        .into_id();
    if session_id.is_empty() {
        return Err("empty session id".to_string());
    }

    let mut req = ws_url(server, &session_id)
        .into_client_request()
        .map_err(|e| e.to_string())?;
    req.headers_mut().insert(
        AUTHORIZATION,
        format!("Bearer {token}")
            .parse()
            .map_err(|e: _| format!("{e}"))?,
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
        let text = match msg.map_err(|e| e.to_string())? {
            Message::Text(txt) => txt.to_string(),
            Message::Binary(bin) => String::from_utf8_lossy(&bin).to_string(),
            Message::Close(_) => return Err("session closed before ready".to_string()),
            _ => continue,
        };
        let rep: PortForwardFrame =
            serde_json::from_str(&text).map_err(|e| format!("invalid reply: {e}"))?;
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
    Err("session ended before ready".to_string())
}

pub async fn relay_tcp_ws(
    tcp: TcpStream,
    ws: AgentWs,
    bytes_in: Arc<AtomicU64>,
    bytes_out: Arc<AtomicU64>,
) {
    let _ = tcp.set_nodelay(true);
    let (mut tcp_r, mut tcp_w) = tcp.into_split();
    let (mut ws_w, mut ws_r) = ws.split();

    let to_ws = async {
        let mut buf = vec![0u8; PORT_FORWARD_CHUNK_SIZE];
        loop {
            match tcp_r.read(&mut buf).await {
                Ok(0) => {
                    let _ = ws_w.send(Message::Text(r#"{"kind":"eof"}"#.into())).await;
                    break;
                }
                Err(_) => break,
                Ok(n) => {
                    bytes_out.fetch_add(n as u64, Ordering::Relaxed);
                    if ws_w.send(encode_data_frame(&buf[..n])).await.is_err() {
                        break;
                    }
                }
            }
        }
        let _ = ws_w.close().await;
    };

    let to_tcp = async {
        while let Some(Ok(msg)) = ws_r.next().await {
            let text = match msg {
                Message::Text(t) => t.to_string(),
                Message::Binary(b) => String::from_utf8_lossy(&b).to_string(),
                Message::Close(_) => break,
                _ => continue,
            };
            let Ok(frame) = serde_json::from_str::<PortForwardFrame>(&text) else {
                continue;
            };
            match frame.kind.as_str() {
                "data" => {
                    if let Ok(raw) = B64.decode(frame.data.as_bytes()) {
                        bytes_in.fetch_add(raw.len() as u64, Ordering::Relaxed);
                        if tcp_w.write_all(&raw).await.is_err() {
                            break;
                        }
                    }
                }
                "eof" | "error" => break,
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
