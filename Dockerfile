# syntax=docker/dockerfile:1
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ARG TARGETOS=linux
ARG TARGETARCH=arm64
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/sgcc-go .

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata su-exec && adduser -D -u 10001 sgcc
WORKDIR /app
COPY --from=build /out/sgcc-go /app/sgcc-go
COPY docker-entrypoint.sh /app/docker-entrypoint.sh
ENV SGCC_DATA_DIR=/data SGCC_ADDR=:8080 TZ=Asia/Shanghai
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["/app/docker-entrypoint.sh"]
