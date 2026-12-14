# syntax=docker/dockerfile:1
# Build on the build machine's platform, cross-compile for the target (no emulation for linux/arm64).
FROM --platform=$BUILDPLATFORM golang:1.26 AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/vrtlr ./cmd/vrtlr

# root on purpose: existing /data volumes of the Java image are root-owned
FROM gcr.io/distroless/static-debian12
WORKDIR /app
COPY --from=build /out/vrtlr /usr/local/bin/vrtlr
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/vrtlr"]
