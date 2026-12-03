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

FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.27.2-bookworm@sha256:5cf287a799e6b94384bad13d16b14904c531f51ba65792237e122ce42b392f61 AS dirs
RUN install -d -o 65532 -g 65532 /out/var/lib/molo

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=dirs /out/ /
COPY --from=go /out/molo /usr/local/bin/molo
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/molo"]
CMD ["server"]
