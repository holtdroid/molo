use std::net::Ipv4Addr;
use std::sync::atomic::AtomicUsize;

use super::*;

static SEQ: AtomicUsize = AtomicUsize::new(0);

const LOOPBACK: SocketAddr = SocketAddr::new(std::net::IpAddr::V4(Ipv4Addr::LOCALHOST), 0);

struct Node {
    link: Arc<Link>,
    socket: PathBuf,
    dir: PathBuf,
}

impl Node {
    async fn start() -> Self {
        let n = SEQ.fetch_add(1, Ordering::Relaxed);
        let dir = std::env::temp_dir().join(format!("ml-{}-{n}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let socket = dir.join("link.sock");
        let link = Link::bind(SecretKey::generate(), &[LOOPBACK], &[])
            .await
            .unwrap();
        let listener = UnixListener::bind(&socket).unwrap();
        tokio::spawn(link.clone().serve(listener));
        Self { link, socket, dir }
    }

    fn entry(&self) -> String {
        format!("{},{}", self.link.id(), self.link.ep.bound_sockets()[0])
    }

    async fn command(&self, line: &str) -> String {
        let mut s = UnixStream::connect(&self.socket).await.unwrap();
        s.write_all(format!("{line}\n").as_bytes()).await.unwrap();
        let mut out = String::new();
        s.read_to_string(&mut out).await.unwrap();
        out
    }

    async fn trust(&self, entries: &[String]) {
        let reply = self.command(&format!("TRUST {}", entries.join(" "))).await;
        assert_eq!(reply, "OK\n");
    }

    async fn echo(&self, alpn: &str) -> UnixStream {
        let path = self.dir.join("echo.sock");
        let listener = UnixListener::bind(&path).unwrap();
        tokio::spawn(async move {
            while let Ok((s, _)) = listener.accept().await {
                tokio::spawn(async move {
                    let (r, mut w) = s.into_split();
                    let mut r = BufReader::new(r);
                    let header = read_line(&mut r, 1024).await.unwrap();
                    w.write_all(format!("{header}\n").as_bytes()).await.unwrap();
                    let _ = tokio::io::copy(&mut r, &mut w).await;
                    let _ = w.shutdown().await;
                });
            }
        });
        let mut ctl = UnixStream::connect(&self.socket).await.unwrap();
        ctl.write_all(format!("LISTEN {alpn} {}\n", path.display()).as_bytes())
            .await
            .unwrap();
        let mut ok = [0u8; 3];
        ctl.read_exact(&mut ok).await.unwrap();
        assert_eq!(&ok, b"OK\n");
        ctl
    }

    async fn dial(&self, line: &str) -> (String, UnixStream) {
        let mut s = UnixStream::connect(&self.socket).await.unwrap();
        s.write_all(format!("{line}\n").as_bytes()).await.unwrap();
        let mut r = BufReader::new(&mut s);
        let reply = read_line(&mut r, 1024).await.unwrap_or_default();
        assert!(r.buffer().is_empty());
        (reply, s)
    }
}

impl Drop for Node {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.dir);
    }
}

async fn pair() -> (Node, Node) {
    let a = Node::start().await;
    let b = Node::start().await;
    a.trust(&[b.entry()]).await;
    b.trust(&[a.entry()]).await;
    (a, b)
}

async fn drained(s: &mut UnixStream) -> bool {
    let mut buf = [0u8; 256];
    tokio::time::timeout(Duration::from_secs(10), async {
        loop {
            match s.read(&mut buf).await {
                Ok(0) | Err(_) => return,
                Ok(_) => {}
            }
        }
    })
    .await
    .is_ok()
}

#[tokio::test]
async fn dial_reaches_the_listener_with_peer_and_target() {
    let (a, b) = pair().await;
    let _ctl = b.echo("molo/http/1").await;
    let (reply, mut s) = a
        .dial(&format!("DIAL {} molo/http/1 10.0.0.2:8080", b.link.id()))
        .await;
    assert_eq!(reply, "OK");
    s.write_all(b"hello").await.unwrap();
    s.shutdown().await.unwrap();
    let mut out = String::new();
    s.read_to_string(&mut out).await.unwrap();
    assert_eq!(out, format!("{} 10.0.0.2:8080\nhello", a.link.id()));

    let status: serde_json::Value = serde_json::from_str(&a.command("STATUS").await).unwrap();
    assert_eq!(status["id"], a.link.id().to_string());
    assert_eq!(status["peers"][0]["id"], b.link.id().to_string());
    assert_eq!(status["peers"][0]["path"], "direct");
}

#[tokio::test]
async fn dial_without_target_sends_a_dash() {
    let (a, b) = pair().await;
    let _ctl = b.echo("molo/http/1").await;
    let (reply, mut s) = a.dial(&format!("DIAL {} molo/http/1", b.link.id())).await;
    assert_eq!(reply, "OK");
    s.shutdown().await.unwrap();
    let mut out = String::new();
    s.read_to_string(&mut out).await.unwrap();
    assert_eq!(out, format!("{} -\n", a.link.id()));
}

#[tokio::test]
async fn untrusted_peers_are_refused_both_ways() {
    let a = Node::start().await;
    let b = Node::start().await;
    let _ctl = b.echo("molo/http/1").await;
    let (reply, _) = a.dial(&format!("DIAL {} molo/http/1", b.link.id())).await;
    assert_eq!(reply, "ERR untrusted peer");

    a.trust(&[b.entry()]).await;
    let (reply, mut s) = a.dial(&format!("DIAL {} molo/http/1", b.link.id())).await;
    if reply == "OK" {
        let _ = s.write_all(b"x").await;
        let mut out = Vec::new();
        let _ = s.read_to_end(&mut out).await;
        assert!(out.is_empty(), "b accepted a peer it does not trust");
    }
}

#[tokio::test]
async fn non_molo_alpns_are_rejected() {
    let (a, b) = pair().await;
    let (reply, _) = a.dial(&format!("DIAL {} h3", b.link.id())).await;
    assert!(reply.starts_with("ERR bad alpn"), "{reply}");
    assert!(
        a.command("LISTEN h3 /tmp/x")
            .await
            .starts_with("ERR bad alpn")
    );
}

#[tokio::test]
async fn revoking_a_peer_closes_its_streams() {
    let (a, b) = pair().await;
    let _ctl = b.echo("molo/http/1").await;
    let (reply, mut s) = a.dial(&format!("DIAL {} molo/http/1", b.link.id())).await;
    assert_eq!(reply, "OK");
    s.write_all(b"x").await.unwrap();
    let mut buf = [0u8; 256];
    assert!(s.read(&mut buf).await.unwrap() > 0);

    b.trust(&[]).await;
    assert!(drained(&mut s).await, "stream stayed open after revocation");

    let (reply, mut s) = a.dial(&format!("DIAL {} molo/http/1", b.link.id())).await;
    if reply == "OK" {
        let _ = s.write_all(b"x").await;
        let mut out = Vec::new();
        let _ = s.read_to_end(&mut out).await;
        assert!(out.is_empty(), "revoked peer got through");
    }
}

#[tokio::test]
async fn classical_key_exchange_is_refused() {
    let b = Node::start().await;
    let _ctl = b.echo("molo/http/1").await;
    let mut classical = rustls::crypto::aws_lc_rs::default_provider();
    classical.kx_groups = vec![rustls::crypto::aws_lc_rs::kx_group::X25519];
    let raw = Endpoint::builder(presets::Empty)
        .crypto_provider(Arc::new(classical))
        .clear_ip_transports()
        .bind_addr(LOOPBACK)
        .unwrap()
        .bind()
        .await
        .unwrap();
    b.trust(&[format!("{},{}", raw.id(), raw.bound_sockets()[0])])
        .await;
    let addr = EndpointAddr::from_parts(
        b.link.id(),
        [TransportAddr::Ip(b.link.ep.bound_sockets()[0])],
    );
    let res = tokio::time::timeout(Duration::from_secs(10), raw.connect(addr, b"molo/http/1"))
        .await
        .expect("handshake hung");
    assert!(res.is_err(), "classical handshake succeeded");
    raw.close().await;
}

#[test]
fn relays_need_https_outside_loopback() {
    assert!(parse_relay("https://relay.example.dev").is_ok());
    assert!(parse_relay("http://127.0.0.1:3340").is_ok());
    assert!(parse_relay("http://localhost:3340").is_ok());
    assert!(parse_relay("http://relay.example.dev").is_err());
}

#[test]
fn roster_entries_parse() {
    let id = SecretKey::generate().public();
    let entry = format!("{id},127.0.0.1:1,https://relay.example.dev");
    let roster = parse_roster([entry.as_str()].into_iter()).unwrap();
    assert_eq!(roster[&id].len(), 2);
    assert!(parse_roster(["nope"].into_iter()).is_err());
    let bad = format!("{id},bad");
    assert!(parse_roster([bad.as_str()].into_iter()).is_err());
}
