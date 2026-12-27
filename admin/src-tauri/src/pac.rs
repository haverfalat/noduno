use std::net::Ipv4Addr;
use std::sync::{Mutex, OnceLock};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::TcpListener;

#[derive(Clone)]
pub struct PacRule {
    pub net: String,
    pub mask: String,
    pub port: u16,
}

struct PacState {
    pac_port: Option<u16>,
    rules: Vec<PacRule>,
    applied: bool,
    #[cfg(target_os = "windows")]
    prev_url: Option<String>,
}

static PAC: OnceLock<Mutex<PacState>> = OnceLock::new();

fn pac_state() -> &'static Mutex<PacState> {
    PAC.get_or_init(|| {
        Mutex::new(PacState {
            pac_port: None,
            rules: Vec::new(),
            applied: false,
            #[cfg(target_os = "windows")]
            prev_url: None,
        })
    })
}

pub fn cidr_net_mask(net_base: u32, net_mask: u32) -> (String, String) {
    (
        Ipv4Addr::from(net_base).to_string(),
        Ipv4Addr::from(net_mask).to_string(),
    )
}

fn render_pac_js(rules: &[PacRule]) -> String {
    let mut js = String::from("function FindProxyForURL(url, host) {\n");
    for r in rules {
        js.push_str(&format!(
            "  if (isInNet(host, \"{}\", \"{}\")) return \"PROXY 127.0.0.1:{}; SOCKS5 127.0.0.1:{}; DIRECT\";\n",
            r.net, r.mask, r.port, r.port
        ));
    }
    js.push_str("  return \"DIRECT\";\n}\n");
    js
}

fn ensure_pac_server() -> Option<u16> {
    let mut st = pac_state().lock().unwrap();
    if let Some(p) = st.pac_port {
        return Some(p);
    }
    let std_listener = std::net::TcpListener::bind("127.0.0.1:0").ok()?;
    std_listener.set_nonblocking(true).ok()?;
    let port = std_listener.local_addr().ok()?.port();
    st.pac_port = Some(port);
    drop(st);

    crate::tunnel::runtime().spawn(async move {
        let Ok(listener) = TcpListener::from_std(std_listener) else {
            return;
        };
        while let Ok((mut stream, _)) = listener.accept().await {
            tokio::spawn(async move {
                let mut req = [0u8; 1024];
                let _ = stream.read(&mut req).await;
                let body = render_pac_js(&pac_state().lock().unwrap().rules);
                let resp = format!(
                    "HTTP/1.1 200 OK\r\nContent-Type: application/x-ns-proxy-autoconfig\r\nCache-Control: no-store\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{}",
                    body.len(),
                    body
                );
                let _ = stream.write_all(resp.as_bytes()).await;
            });
        }
    });
    Some(port)
}

#[cfg(target_os = "windows")]
mod win_inet {
    use winreg::enums::HKEY_CURRENT_USER;
    use winreg::RegKey;

    const SUBKEY: &str = r"Software\Microsoft\Windows\CurrentVersion\Internet Settings";

    pub fn read_autoconfig() -> Option<String> {
        let key = RegKey::predef(HKEY_CURRENT_USER).open_subkey(SUBKEY).ok()?;
        key.get_value::<String, _>("AutoConfigURL")
            .ok()
            .filter(|s| !s.is_empty())
    }

    pub fn set_autoconfig(url: Option<&str>) {
        let Ok((key, _)) = RegKey::predef(HKEY_CURRENT_USER).create_subkey(SUBKEY) else {
            return;
        };
        match url {
            Some(u) => {
                let _ = key.set_value("AutoConfigURL", &u);
            }
            None => {
                let _ = key.delete_value("AutoConfigURL");
            }
        }
    }
}

pub fn sync_rules(rules: Vec<PacRule>) {
    if rules.is_empty() {
        clear_system_pac();
        return;
    }
    let Some(pac_port) = ensure_pac_server() else {
        return;
    };
    let pac_url = format!("http://127.0.0.1:{pac_port}/proxy.pac");
    let mut st = pac_state().lock().unwrap();
    st.rules = rules;
    let first_apply = !st.applied;
    st.applied = true;
    #[cfg(target_os = "windows")]
    {
        if first_apply {
            let existing = win_inet::read_autoconfig();
            if existing
                .as_deref()
                .map(|s| !s.contains("127.0.0.1:") || !s.ends_with("/proxy.pac"))
                .unwrap_or(true)
            {
                st.prev_url = existing;
            }
        }
        drop(st);
        win_inet::set_autoconfig(Some(&pac_url));
    }
    #[cfg(not(target_os = "windows"))]
    {
        let _ = (first_apply, pac_url);
    }
}

pub fn clear_system_pac() {
    let mut st = pac_state().lock().unwrap();
    st.rules.clear();
    if !st.applied {
        return;
    }
    st.applied = false;
    #[cfg(target_os = "windows")]
    {
        let prev = st.prev_url.take();
        drop(st);
        win_inet::set_autoconfig(prev.as_deref());
    }
}
