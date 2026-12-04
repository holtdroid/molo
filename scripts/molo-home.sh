#!/usr/bin/env bash
# Builds android/molo-home into internal/home/molo-home.apk: aapt2, javac and d8,
# a v1 signature from a throwaway key made with openssl. Needs ANDROID_HOME with
# build-tools and a platform, a JDK 17+, openssl and python3.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
src="$root/android/molo-home"
out="$root/internal/home/molo-home.apk"
sdk="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
tools="$(ls -d "$sdk"/build-tools/* | sort -V | tail -1)"
aapt2="$tools/aapt2"
jar="$(ls -d "$sdk"/platforms/android-*/android.jar | sort -V | tail -1)"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

"$aapt2" compile --dir "$src/res" -o "$tmp/res.zip"
"$aapt2" link --manifest "$src/AndroidManifest.xml" -I "$jar" -o "$tmp/unsigned.apk" "$tmp/res.zip"
mkdir "$tmp/classes"
javac --release 11 -cp "$jar" -d "$tmp/classes" $(find "$src/src" -name '*.java')
"$tools/d8" --release --min-api 29 --lib "$jar" --output "$tmp" $(find "$tmp/classes" -name '*.class')
(cd "$tmp" && zip -q -X unsigned.apk classes.dex)

openssl req -x509 -newkey rsa:2048 -nodes -days 10000 -subj "/CN=Molo Home" \
  -keyout "$tmp/key.pem" -out "$tmp/cert.pem" 2>/dev/null

python3 -I - "$tmp" <<'PY'
import base64, hashlib, subprocess, sys, zipfile
tmp = sys.argv[1]
src = zipfile.ZipFile(f"{tmp}/unsigned.apk")
b64 = lambda b: base64.b64encode(hashlib.sha256(b).digest()).decode()
mf = "Manifest-Version: 1.0\r\nCreated-By: molo\r\n\r\n"
sf_entries = ""
for info in src.infolist():
    sect = f"Name: {info.filename}\r\nSHA-256-Digest: {b64(src.read(info))}\r\n\r\n"
    mf += sect
    sf_entries += f"Name: {info.filename}\r\nSHA-256-Digest: {b64(sect.encode())}\r\n\r\n"
sf = f"Signature-Version: 1.0\r\nCreated-By: molo\r\nSHA-256-Digest-Manifest: {b64(mf.encode())}\r\n\r\n" + sf_entries
open(f"{tmp}/CERT.SF", "w", newline="").write(sf)
subprocess.run(["openssl", "smime", "-sign", "-binary", "-noattr", "-md", "sha256", "-outform", "DER",
                "-signer", f"{tmp}/cert.pem", "-inkey", f"{tmp}/key.pem", "-in", f"{tmp}/CERT.SF",
                "-out", f"{tmp}/CERT.RSA"], check=True)
with zipfile.ZipFile(f"{tmp}/signed.apk", "w") as dst:
    for name, data in (("META-INF/MANIFEST.MF", mf.encode()), ("META-INF/CERT.SF", sf.encode()),
                       ("META-INF/CERT.RSA", open(f"{tmp}/CERT.RSA", "rb").read())):
        dst.writestr(zipfile.ZipInfo(name, (2026, 1, 1, 0, 0, 0)), data, zipfile.ZIP_DEFLATED)
    for info in src.infolist():
        dst.writestr(info, src.read(info))
PY

mkdir -p "$(dirname "$out")"
cp "$tmp/signed.apk" "$out"
echo "$out: $(wc -c <"$out") bytes"
