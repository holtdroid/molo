use std::io::Write;
use std::net::SocketAddr;
use std::os::unix::fs::{OpenOptionsExt, PermissionsExt};
use std::path::{Path, PathBuf};
use std::process::ExitCode;

use iroh::SecretKey;
use tokio::net::UnixListener;

mod link;

const USAGE: &str = "usage: molo-link --key FILE [--socket PATH] [--bind ADDR]... [--relay URL]...";

struct Args {
    socket: PathBuf,
    key: PathBuf,
    bind: Vec<SocketAddr>,
    relays: Vec<String>,
}

fn parse(mut it: impl Iterator<Item = String>) -> Result<Args, String> {
    let mut socket = PathBuf::from("/run/molo/link.sock");
    let mut key = None;
    let mut bind = Vec::new();
    let mut relays = Vec::new();
    while let Some(arg) = it.next() {
        let mut value = || it.next().ok_or_else(|| format!("{arg} needs a value"));
        match arg.as_str() {
            "--socket" => socket = value()?.into(),
            "--key" => key = Some(PathBuf::from(value()?)),
            "--bind" => bind.push(value()?.parse().map_err(|e| format!("--bind: {e}"))?),
            "--relay" => relays.push(value()?),
            "-h" | "--help" => return Err(USAGE.into()),
            _ => return Err(format!("unknown argument {arg}\n{USAGE}")),
        }
    }
    let key = key.ok_or_else(|| USAGE.to_string())?;
    Ok(Args {
        socket,
        key,
        bind,
        relays,
    })
}

fn load_key(path: &Path) -> Result<SecretKey, String> {
    let fail = |e: std::io::Error| format!("{}: {e}", path.display());
    match std::fs::read_to_string(path) {
        Ok(text) => text
            .trim()
            .parse()
            .map_err(|e| format!("{}: {e}", path.display())),
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
            let key = SecretKey::generate();
            let hex: String = key.to_bytes().iter().map(|b| format!("{b:02x}")).collect();
            if let Some(dir) = path.parent() {
                std::fs::create_dir_all(dir).map_err(fail)?;
            }
            let mut file = std::fs::OpenOptions::new()
                .write(true)
                .create_new(true)
                .mode(0o600)
                .open(path)
                .map_err(fail)?;
            writeln!(file, "{hex}").map_err(fail)?;
            Ok(key)
        }
        Err(e) => Err(fail(e)),
    }
}

fn listen(path: &Path) -> Result<UnixListener, String> {
    let fail = |e: std::io::Error| format!("{}: {e}", path.display());
    if let Some(dir) = path.parent() {
        std::fs::create_dir_all(dir).map_err(fail)?;
    }
    let _ = std::fs::remove_file(path);
    let listener = UnixListener::bind(path).map_err(fail)?;
    std::fs::set_permissions(path, std::fs::Permissions::from_mode(0o600)).map_err(fail)?;
    Ok(listener)
}

async fn run(args: Args) -> Result<(), String> {
    let key = load_key(&args.key)?;
    let link = link::Link::bind(key, &args.bind, &args.relays).await?;
    let listener = listen(&args.socket)?;
    tracing::info!(id = %link.id(), socket = %args.socket.display(), "molo-link ready");
    let mut term = tokio::signal::unix::signal(tokio::signal::unix::SignalKind::terminate())
        .map_err(|e| e.to_string())?;
    tokio::select! {
        _ = link.clone().serve(listener) => {}
        _ = tokio::signal::ctrl_c() => {}
        _ = term.recv() => {}
    }
    let _ = std::fs::remove_file(&args.socket);
    link.close().await;
    Ok(())
}

#[tokio::main]
async fn main() -> ExitCode {
    tracing_subscriber::fmt()
        .with_env_filter(
            tracing_subscriber::EnvFilter::try_from_env("MOLO_LINK_LOG")
                .unwrap_or_else(|_| "molo_link=info,iroh=warn".into()),
        )
        .with_writer(std::io::stderr)
        .init();
    let args = match parse(std::env::args().skip(1)) {
        Ok(a) => a,
        Err(e) => {
            eprintln!("{e}");
            return ExitCode::from(2);
        }
    };
    match run(args).await {
        Ok(()) => ExitCode::SUCCESS,
        Err(e) => {
            eprintln!("molo-link: {e}");
            ExitCode::FAILURE
        }
    }
}
