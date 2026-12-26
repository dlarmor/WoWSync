FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o /out/wowsync-server ./cmd/wowsync-server

FROM alpine:3.21
RUN addgroup -S wowsync && adduser -S -G wowsync wowsync \
    && mkdir -p /var/lib/wowsync \
    && chown -R wowsync:wowsync /var/lib/wowsync
COPY --from=build /out/wowsync-server /usr/local/bin/wowsync-server
USER wowsync
VOLUME ["/var/lib/wowsync"]
EXPOSE 8787
ENTRYPOINT ["/usr/local/bin/wowsync-server"]
CMD ["--backend", "db", "--data", "/var/lib/wowsync/db", "--addr", ":8787"]
