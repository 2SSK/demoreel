# demoreel with ffmpeg, Chromium and the Kokoro voice.
#   docker build -t demoreel .
#   docker run --rm -v "$PWD:/work" demoreel build demo.yaml
FROM golang:1.25-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /demoreel ./cmd/demoreel

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg chromium ca-certificates fonts-dejavu-core \
    && rm -rf /var/lib/apt/lists/* \
    && useradd -m -u 1000 reel
COPY --from=build /demoreel /usr/local/bin/demoreel
USER reel
ENV DEMOREEL_CHROME=/usr/bin/chromium
RUN demoreel doctor --install voice
WORKDIR /work
ENTRYPOINT ["demoreel"]
