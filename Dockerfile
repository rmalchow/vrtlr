# syntax=docker/dockerfile:1
FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/vrtlr ./cmd/vrtlr

# root on purpose: existing /data volumes of the Java image are root-owned
FROM gcr.io/distroless/static-debian12
WORKDIR /app
COPY --from=build /out/vrtlr /usr/local/bin/vrtlr
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/vrtlr"]
