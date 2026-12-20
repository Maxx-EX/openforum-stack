# syntax=docker/dockerfile:1.7
# --- web build ---------------------------------------------------------------
FROM node:20.15.0-alpine AS web
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build:only

# --- go build ----------------------------------------------------------------
FROM golang:1.23-alpine AS build
WORKDIR /src
RUN apk add --no-cache git ca-certificates
COPY backend-go/go.mod backend-go/go.sum ./
RUN go mod download
COPY backend-go/ ./
ARG VERSION=1.0.0
ARG EDITION=standard
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
      -ldflags "-s -w -X main.version=${VERSION} -X main.edition=${EDITION}" \
      -o /out/openforum ./cmd/server \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath \
      -ldflags "-s -w" -o /out/openforum-cli ./cmd/openforum

# --- runtime -----------------------------------------------------------------
FROM alpine:3.20
RUN apk add --no-cache ca-certificates ffmpeg tzdata curl \
 && addgroup -S openforum && adduser -S -G openforum openforum
WORKDIR /app
COPY --from=build /out/openforum /app/openforum
COPY --from=build /out/openforum-cli /app/openforum-cli
COPY --from=web /src/frontend/dist /app/web
RUN mkdir -p /app/data && chown -R openforum:openforum /app
USER openforum
ENV OF_APP_ENV=production \
    OF_HTTP_ADDR=:8080 \
    OF_HTTP_STATIC_DIR=/app/web \
    OF_APP_DATA_DIR=/app/data
EXPOSE 8080
HEALTHCHECK --interval=20s --timeout=5s --retries=5 \
  CMD curl -fsS http://127.0.0.1:8080/api/v1/healthz || exit 1
ENTRYPOINT ["/app/openforum"]
