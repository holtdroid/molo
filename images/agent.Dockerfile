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
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/molo-agentd ./cmd/molo-agentd

FROM docker.io/library/debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl bash tar git procps tini \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd -g 10001 agent \
    && useradd -u 10001 -g 10001 -m -d /home/agent -s /bin/bash agent
COPY --from=go /out/molo-agentd /usr/local/bin/molo-agentd
ENV HOME=/home/agent \
    PATH=/home/agent/.local/bin:$PATH
USER 10001:10001
WORKDIR /home/agent
VOLUME /home/agent
EXPOSE 8090
HEALTHCHECK --interval=30s --timeout=30s --start-period=10s --retries=3 CMD ["/usr/local/bin/molo-agentd", "health"]
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/molo-agentd"]
CMD ["serve"]
