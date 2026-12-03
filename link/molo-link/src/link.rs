use std::collections::HashMap;
use std::net::SocketAddr;
use std::path::PathBuf;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex, RwLock};
use std::time::Duration;

use iroh::endpoint::{
    AfterHandshakeOutcome, BeforeConnectOutcome, Connection, EndpointHooks, RecvStream, SendStream,
    VarInt, WeakConnectionHandle, presets,
};
use iroh::{Endpoint, EndpointAddr, EndpointId, RelayMode, RelayUrl, SecretKey, TransportAddr};
use serde::Serialize;
use tokio::io::{
    AsyncBufRead, AsyncBufReadExt, AsyncRead, AsyncReadExt, AsyncWrite, AsyncWriteExt, BufReader,
};
use tokio::net::{UnixListener, UnixStream};

pub const ALPN_PREFIX: &[u8] = b"molo/";
const CONNECT_TIMEOUT: Duration = Duration::from_secs(15);
const HEADER_LIMIT: u64 = 1024;
const COMMAND_LIMIT: u64 = 1 << 20;
const CODE_UNTRUSTED: u32 = 403;
const CODE_NO_LISTENER: u32 = 404;

type Trust = Arc<RwLock<HashMap<EndpointId, Vec<TransportAddr>>>>;

#[derive(Debug)]
struct Gate(Trust);

impl Gate {
    fn allows(&self, id: &EndpointId) -> bool {
        self.0.read().unwrap().contains_key(id)
    }
}

impl EndpointHooks for Gate {
    async fn before_connect<'a>(
        &'a self,
        remote: &'a EndpointAddr,
        alpn: &'a [u8],
    ) -> BeforeConnectOutcome {
        if alpn.starts_with(ALPN_PREFIX) && self.allows(&remote.id) {
            BeforeConnectOutcome::Accept
        } else {
            BeforeConnectOutcome::Reject
        }
    }

    async fn after_handshake<'a>(&'a self, conn: &'a Connection) -> AfterHandshakeOutcome {
        if conn.alpn().starts_with(ALPN_PREFIX) && self.allows(&conn.remote_id()) {
            AfterHandshakeOutcome::accept()
        } else {
            AfterHandshakeOutcome::Reject {
                error_code: VarInt::from_u32(CODE_UNTRUSTED),
                reason: b"untrusted".to_vec(),
            }
        }
    }
}

pub fn crypto_provider() -> Arc<rustls::crypto::CryptoProvider> {
    Arc::new(rustls::crypto::CryptoProvider {
        kx_groups: vec![rustls::crypto::aws_lc_rs::kx_group::X25519MLKEM768],
        ..rustls::crypto::aws_lc_rs::default_provider()
    })
}

pub fn parse_relay(s: &str) -> Result<RelayUrl, String> {
    let url: RelayUrl = s.parse().map_err(|e| format!("relay {s}: {e}"))?;
    let loopback = match url.host() {
        Some(url::Host::Ipv4(ip)) => ip.is_loopback(),
        Some(url::Host::Ipv6(ip)) => ip.is_loopback(),
        Some(url::Host::Domain(d)) => d == "localhost",
        None => false,
    };
    match url.scheme() {
        "https" => Ok(url),
        "http" if loopback => Ok(url),
        _ => Err(format!("relay {s}: https only (http on loopback)")),
    }
}

fn parse_addr(s: &str) -> Result<TransportAddr, String> {
    if s.contains("://") {
        return parse_relay(s).map(TransportAddr::Relay);
    }
    s.parse::<SocketAddr>()
        .map(TransportAddr::Ip)
        .map_err(|e| format!("address {s}: {e}"))
}

fn parse_alpn(s: &str) -> Result<Vec<u8>, String> {
    let ok = s.len() <= 64
        && s.as_bytes().starts_with(ALPN_PREFIX)
        && s.bytes().all(|b| b.is_ascii_graphic());
    if ok {
        Ok(s.as_bytes().to_vec())
    } else {
        Err(format!("bad alpn {s:?}"))
    }
}

fn valid_token(s: &str) -> bool {
    !s.is_empty() && s.len() <= 255 && s.bytes().all(|b| b.is_ascii_graphic())
}

pub struct Link {
    ep: Endpoint,
    trust: Trust,
    listeners: Mutex<HashMap<Vec<u8>, (u64, PathBuf)>>,
    next: AtomicU64,
    out: Mutex<HashMap<(EndpointId, Vec<u8>), Connection>>,
    conns: Mutex<Vec<(EndpointId, WeakConnectionHandle)>>,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Status {
    id: String,
    addrs: Vec<String>,
    relay: Option<String>,
    peers: Vec<PeerStatus>,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub struct PeerStatus {
    id: String,
    alpn: String,
    path: &'static str,
    remote: Option<String>,
    rtt_ms: Option<f64>,
}

impl Link {
    pub async fn bind(
        key: SecretKey,
        bind: &[SocketAddr],
        relays: &[String],
    ) -> Result<Arc<Self>, String> {
        let trust = Trust::default();
        let mut b = Endpoint::builder(presets::Empty)
            .secret_key(key)
            .crypto_provider(crypto_provider())
            .hooks(Gate(trust.clone()));
        if !bind.is_empty() {
            b = b.clear_ip_transports();
            for addr in bind {
                b = b.bind_addr(*addr).map_err(|e| e.to_string())?;
            }
        }
        if !relays.is_empty() {
            let urls = relays
                .iter()
                .map(|r| parse_relay(r))
                .collect::<Result<Vec<_>, _>>()?;
            b = b.relay_mode(RelayMode::Custom(urls.into_iter().collect()));
        }
        let ep = b.bind().await.map_err(|e| e.to_string())?;
        Ok(Arc::new(Self {
            ep,
            trust,
            listeners: Mutex::default(),
            next: AtomicU64::new(1),
            out: Mutex::default(),
            conns: Mutex::default(),
        }))
    }

    pub fn id(&self) -> EndpointId {
        self.ep.id()
    }

    pub async fn close(&self) {
        self.ep.close().await;
    }

    pub async fn serve(self: Arc<Self>, listener: UnixListener) {
        let quic = tokio::spawn(self.clone().accept_quic());
        while let Ok((stream, _)) = listener.accept().await {
            tokio::spawn(self.clone().control(stream));
        }
        quic.abort();
    }

    fn track(&self, conn: &Connection) -> bool {
        {
            let mut conns = self.conns.lock().unwrap();
            conns.retain(|(_, w)| w.upgrade().is_some());
            conns.push((conn.remote_id(), conn.weak_handle()));
        }
        if self.trust.read().unwrap().contains_key(&conn.remote_id()) {
            return true;
        }
        conn.close(VarInt::from_u32(CODE_UNTRUSTED), b"revoked");
        false
    }

    pub fn trust(&self, roster: HashMap<EndpointId, Vec<TransportAddr>>) {
        let removed: Vec<EndpointId> = {
            let mut trust = self.trust.write().unwrap();
            let removed = trust
                .keys()
                .filter(|id| !roster.contains_key(*id))
                .copied()
                .collect();
            *trust = roster;
            removed
        };
        if removed.is_empty() {
            return;
        }
        self.out
            .lock()
            .unwrap()
            .retain(|(id, _), _| !removed.contains(id));
        let conns = self.conns.lock().unwrap();
        for (id, weak) in conns.iter() {
            if removed.contains(id)
                && let Some(conn) = weak.upgrade()
            {
                conn.close(VarInt::from_u32(CODE_UNTRUSTED), b"revoked");
            }
        }
    }

    pub fn status(&self) -> Status {
        let addr = self.ep.addr();
        let mut peers = Vec::new();
        for (id, weak) in self.conns.lock().unwrap().iter() {
            let Some(conn) = weak.upgrade() else { continue };
            if conn.close_reason().is_some() {
                continue;
            }
            let paths = conn.paths();
            let selected = paths.iter().find(|p| p.is_selected());
            peers.push(PeerStatus {
                id: id.to_string(),
                alpn: String::from_utf8_lossy(conn.alpn()).into_owned(),
                path: match &selected {
                    Some(p) if p.is_relay() => "relay",
                    Some(_) => "direct",
                    None => "none",
                },
                remote: selected.as_ref().map(|p| format!("{:?}", p.remote_addr())),
                rtt_ms: selected.map(|p| p.rtt().as_secs_f64() * 1000.0),
            });
        }
        Status {
            id: self.id().to_string(),
            addrs: self
                .ep
                .bound_sockets()
                .iter()
                .map(|a| a.to_string())
                .collect(),
            relay: addr.relay_urls().next().map(|u| u.to_string()),
            peers,
        }
    }

    async fn connection(&self, peer: EndpointId, alpn: &[u8]) -> Result<Connection, String> {
        let key = (peer, alpn.to_vec());
        if let Some(conn) = self.out.lock().unwrap().get(&key)
            && conn.close_reason().is_none()
        {
            return Ok(conn.clone());
        }
        let addrs = self
            .trust
            .read()
            .unwrap()
            .get(&peer)
            .cloned()
            .ok_or("untrusted peer")?;
        let conn = tokio::time::timeout(
            CONNECT_TIMEOUT,
            self.ep.connect(EndpointAddr::from_parts(peer, addrs), alpn),
        )
        .await
        .map_err(|_| "connect timeout".to_string())?
        .map_err(|e| e.to_string())?;
        if !self.track(&conn) {
            return Err("untrusted peer".into());
        }
        self.out.lock().unwrap().insert(key, conn.clone());
        Ok(conn)
    }

    async fn open(
        &self,
        peer: EndpointId,
        alpn: &[u8],
        target: &str,
    ) -> Result<(SendStream, RecvStream), String> {
        let conn = self.connection(peer, alpn).await?;
        let (mut send, recv) = match conn.open_bi().await {
            Ok(s) => s,
            Err(e) => {
                self.out.lock().unwrap().remove(&(peer, alpn.to_vec()));
                return Err(e.to_string());
            }
        };
        send.write_all(format!("{target}\n").as_bytes())
            .await
            .map_err(|e| e.to_string())?;
        Ok((send, recv))
    }

    async fn accept_quic(self: Arc<Self>) {
        while let Some(incoming) = self.ep.accept().await {
            let link = self.clone();
            tokio::spawn(async move {
                let Ok(accepting) = incoming.accept() else {
                    return;
                };
                let Ok(conn) = accepting.await else { return };
                if !link.track(&conn) {
                    return;
                }
                while let Ok((send, recv)) = conn.accept_bi().await {
                    tokio::spawn(link.clone().inbound(
                        conn.remote_id(),
                        conn.alpn().to_vec(),
                        send,
                        recv,
                    ));
                }
            });
        }
    }

    async fn inbound(
        self: Arc<Self>,
        peer: EndpointId,
        alpn: Vec<u8>,
        mut send: SendStream,
        recv: RecvStream,
    ) {
        let mut recv = BufReader::new(recv);
        let Ok(target) = read_line(&mut recv, HEADER_LIMIT).await else {
            return;
        };
        if !valid_token(&target) {
            let _ = send.reset(VarInt::from_u32(CODE_NO_LISTENER));
            return;
        }
        let path = self
            .listeners
            .lock()
            .unwrap()
            .get(&alpn)
            .map(|l| l.1.clone());
        let unix = match path {
            Some(p) => UnixStream::connect(p).await.ok(),
            None => None,
        };
        let Some(unix) = unix else {
            let _ = send.reset(VarInt::from_u32(CODE_NO_LISTENER));
            return;
        };
        let (r, mut w) = unix.into_split();
        if w.write_all(format!("{peer} {target}\n").as_bytes())
            .await
            .is_err()
        {
            return;
        }
        splice(BufReader::new(r), w, recv, send).await;
    }

    fn set_alpns(&self) {
        let alpns = self.listeners.lock().unwrap().keys().cloned().collect();
        self.ep.set_alpns(alpns);
    }

    async fn control(self: Arc<Self>, stream: UnixStream) {
        let (r, mut w) = stream.into_split();
        let mut r = BufReader::new(r);
        let line = match read_line(&mut r, COMMAND_LIMIT).await {
            Ok(l) => l,
            Err(e) => {
                let _ = w.write_all(format!("ERR {e}\n").as_bytes()).await;
                return;
            }
        };
        let mut words = line.split(' ').filter(|w| !w.is_empty());
        let result = match words.next() {
            Some("DIAL") => {
                let args: Vec<&str> = words.collect();
                match self.dial(&args).await {
                    Ok((send, recv)) => {
                        if w.write_all(b"OK\n").await.is_ok() {
                            splice(r, w, recv, send).await;
                        }
                        return;
                    }
                    Err(e) => Err(e),
                }
            }
            Some("LISTEN") => {
                let args: Vec<&str> = words.collect();
                let (alpn, path) = match args.as_slice() {
                    [alpn, path] => match parse_alpn(alpn) {
                        Ok(a) => (a, PathBuf::from(path)),
                        Err(e) => {
                            let _ = w.write_all(format!("ERR {e}\n").as_bytes()).await;
                            return;
                        }
                    },
                    _ => {
                        let _ = w.write_all(b"ERR usage: LISTEN <alpn> <socket>\n").await;
                        return;
                    }
                };
                let id = self.next.fetch_add(1, Ordering::Relaxed);
                self.listeners
                    .lock()
                    .unwrap()
                    .insert(alpn.clone(), (id, path));
                self.set_alpns();
                if w.write_all(b"OK\n").await.is_ok() {
                    let _ = tokio::io::copy(&mut r, &mut tokio::io::sink()).await;
                }
                {
                    let mut listeners = self.listeners.lock().unwrap();
                    if listeners.get(&alpn).is_some_and(|l| l.0 == id) {
                        listeners.remove(&alpn);
                    }
                }
                self.set_alpns();
                return;
            }
            Some("TRUST") => parse_roster(words).map(|roster| {
                self.trust(roster);
                "OK".to_string()
            }),
            Some("STATUS") => serde_json::to_string(&self.status()).map_err(|e| e.to_string()),
            _ => Err("unknown command".into()),
        };
        let reply = match result {
            Ok(s) => format!("{s}\n"),
            Err(e) => format!("ERR {e}\n"),
        };
        let _ = w.write_all(reply.as_bytes()).await;
        let _ = w.shutdown().await;
    }

    async fn dial(&self, args: &[&str]) -> Result<(SendStream, RecvStream), String> {
        let (peer, alpn, target) = match args {
            [peer, alpn] => (peer, alpn, "-"),
            [peer, alpn, target] if valid_token(target) => (peer, alpn, *target),
            _ => return Err("usage: DIAL <peer> <alpn> [target]".into()),
        };
        let peer: EndpointId = peer.parse().map_err(|e| format!("peer: {e}"))?;
        let alpn = parse_alpn(alpn)?;
        self.open(peer, &alpn, target).await
    }
}

fn parse_roster<'a>(
    entries: impl Iterator<Item = &'a str>,
) -> Result<HashMap<EndpointId, Vec<TransportAddr>>, String> {
    let mut roster = HashMap::new();
    for entry in entries {
        let mut parts = entry.split(',');
        let id = parts.next().unwrap_or_default();
        let id: EndpointId = id.parse().map_err(|e| format!("peer {id}: {e}"))?;
        let addrs = parts.map(parse_addr).collect::<Result<Vec<_>, _>>()?;
        roster.insert(id, addrs);
    }
    Ok(roster)
}

async fn read_line<R: AsyncBufRead + Unpin>(r: &mut R, limit: u64) -> Result<String, String> {
    let mut buf = Vec::new();
    r.take(limit)
        .read_until(b'\n', &mut buf)
        .await
        .map_err(|e| e.to_string())?;
    if buf.pop() != Some(b'\n') {
        return Err("expected a line".into());
    }
    String::from_utf8(buf).map_err(|_| "line is not utf-8".into())
}

async fn splice<R1, W1, R2, W2>(r1: R1, w1: W1, r2: R2, w2: W2)
where
    R1: AsyncRead + Unpin,
    W1: AsyncWrite + Unpin,
    R2: AsyncRead + Unpin,
    W2: AsyncWrite + Unpin,
{
    let mut a = tokio::io::join(r1, w1);
    let mut b = tokio::io::join(r2, w2);
    let _ = tokio::io::copy_bidirectional(&mut a, &mut b).await;
}

#[cfg(test)]
mod tests;
