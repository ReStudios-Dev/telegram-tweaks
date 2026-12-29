FROM node:24-alpine AS web
WORKDIR /src
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.27-alpine AS api
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /server ./cmd/server && mkdir /data

# onnxruntime (speech) has no builds for Alpine
FROM python:3.13-slim-bookworm
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg ca-certificates && rm -rf /var/lib/apt/lists/* \
 && pip install --no-cache-dir --disable-pip-version-check piper-tts==1.9.2 \
 && useradd -u 65532 nonroot
COPY --from=api /server /server
COPY --from=api --chown=nonroot:nonroot /data /data
COPY tools /tools
COPY --from=web /src/dist /web
ENV ADDR=:8080 DB_PATH=/data/tgtweaks.db WEB_DIR=/web TTS_DIR=/data/tts TTS_PYTHON=/usr/local/bin/python
EXPOSE 8080
USER nonroot
ENTRYPOINT ["/server"]
