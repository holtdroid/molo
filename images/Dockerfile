FROM --platform=$BUILDPLATFORM docker.io/oven/bun:1.4.3@sha256:ec06c3b6cea04192ae6770c434f668ca41d343ad19fa6472216c7b48be39c598 AS web
WORKDIR /src
COPY package.json bun.lock bunfig.toml ./
COPY web/package.json web/
COPY web/vendor/device-screen/package.json web/vendor/device-screen/
RUN bun install --frozen-lockfile --ignore-scripts
COPY web web
RUN bun run --cwd web build

FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.27.2-bookworm@sha256:5cf287a799e6b94384bad13d16b14904c531f51ba65792237e122ce42b392f61 AS go
ARG TARGETOS TARGETARCH
ARG VERSION=dev
WORKDIR /src
ENV GOWORK=off
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
COPY moloid moloid
COPY hubapi hubapi
COPY web/embed.go web/
COPY --from=web /src/web/dist web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/molo ./cmd/molo

FROM --platform=$BUILDPLATFORM docker.io/library/rust:1.100.1-bookworm@sha256:49b7b30d7c9511319995d1d5f6ad7a1859588064d6d8cb67dac487c548d71d86 AS link
ARG TARGETARCH
RUN apt-get update && apt-get install -y --no-install-recommends python3-pip && rm -rf /var/lib/apt/lists/* \
    && pip3 install --break-system-packages --no-cache-dir cargo-zigbuild==0.24.1 ziglang==0.17.1
WORKDIR /src/link
COPY link/Cargo.toml link/Cargo.lock ./
COPY link/molo-link/Cargo.toml molo-link/
RUN mkdir -p molo-link/src && echo 'fn main() {}' > molo-link/src/main.rs && cargo fetch --locked
COPY link ./
RUN case "$TARGETARCH" in \
      amd64) t=x86_64-unknown-linux-musl ;; \
      arm64) t=aarch64-unknown-linux-musl ;; \
      *) echo "unsupported $TARGETARCH" >&2; exit 1 ;; \
    esac \
    && rustup target add "$t" \
    && cargo zigbuild --release --locked --target "$t" --target-dir /target \
    && install -D "/target/$t/release/molo-link" /out/molo-link

FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.27.2-bookworm@sha256:5cf287a799e6b94384bad13d16b14904c531f51ba65792237e122ce42b392f61 AS dirs
RUN install -d -o 65532 -g 65532 /out/var/lib/molo

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=dirs /out/ /
COPY --from=go /out/molo /usr/local/bin/molo
COPY --from=link /out/molo-link /usr/local/bin/molo-link
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/molo"]
CMD ["server"]
