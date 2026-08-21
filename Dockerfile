# stm-portal: listings of author URLs. Does not host palettes.
# Worker shells out to pinned stm lint (v0.4.0). Do not reimplement the allowlist.
FROM golang:1.23-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/stm-portal ./cmd/stm-portal

FROM debian:bookworm-slim
ARG STM_PIN=0.4.0
RUN apt-get update \
	&& apt-get install -y --no-install-recommends bash ca-certificates curl \
	&& rm -rf /var/lib/apt/lists/* \
	&& useradd --system --uid 1000 --home-dir /data --create-home stm
COPY --from=build /out/stm-portal /usr/local/bin/stm-portal
RUN curl -fsSL "https://raw.githubusercontent.com/noomz/sketchybar-theme-manager/v${STM_PIN}/bin/stm" \
	-o /usr/local/bin/stm \
	&& chmod 755 /usr/local/bin/stm /usr/local/bin/stm-portal \
	&& /usr/local/bin/stm version | awk -v pin="$STM_PIN" '{ exit ($2 == pin) ? 0 : 1 }'
ENV STM_BIN=/usr/local/bin/stm \
	STM_PIN_VERSION=0.4.0 \
	STM_PORTAL_LISTEN=0.0.0.0:8077 \
	STM_PORTAL_DB=/data/portal.db
WORKDIR /data
EXPOSE 8077
USER stm
ENTRYPOINT ["/usr/local/bin/stm-portal"]
CMD ["serve"]
