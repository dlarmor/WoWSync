# WoWSync

WoWSync is a local client and HTTP sync service for World of Warcraft configuration files. The current release is a development prototype. It supports SavedVariables scanning, version upload/download, conflict checks, snapshots, rollback, basic sync-space isolation, macro file helpers, and a local management page.

## Build

Requirements are Go 1.23 or newer.

```sh
go test ./...
go build -o bin/wowsync ./cmd/wowsync
go build -o bin/wowsync-server ./cmd/wowsync-server
```

The same commands are available through `make test` and `make build`. Cross-compiled binaries can be built with `make build-all`. The outputs are placed under `bin/linux-amd64`, `bin/darwin-amd64`, and `bin/windows-amd64`. The Windows client and server have an `.exe` suffix.

Supported build targets are macOS Intel (`darwin/amd64`), Linux Intel (`linux/amd64`), and Windows Intel (`windows/amd64`). Building for Apple Silicon or ARM requires an explicit Go command such as `GOOS=darwin GOARCH=arm64 go build ./cmd/wowsync`.

## Run the local service

```sh
./bin/wowsync-server --addr :8787 --data ./wowsync-data.json --token dev-secret
```

`--data` is a JSON persistence file. `--token` enables the development API key. The service accepts `X-API-Key` and bearer tokens. Do not expose this development server directly to the public internet. Put a production deployment behind TLS and an authenticated gateway.

The management page is available at `http://127.0.0.1:8787/ui`.

## Configure and sync a client

Each computer keeps its client configuration in `~/.wowsync.json`. Set a different device name on each computer.

```sh
./bin/wowsync config \
  --root '/path/to/World of Warcraft/_retail_' \
  --server 'http://127.0.0.1:8787' \
  --space my-wow \
  --device desktop
./bin/wowsync login --token dev-secret
./bin/wowsync status
./bin/wowsync scan
./bin/wowsync push
./bin/wowsync pull
```

`pull` creates a local snapshot before writing files. Restore a snapshot with:

```sh
./bin/wowsync rollback --snapshot '/path/to/.wowsync-snapshots/<timestamp>'
```

The client currently performs an immediate upload/download. It does not yet provide background watching, offline queues, or a desktop tray application.

## Scope and limitations

The current service uses JSON persistence and a simple token model. It does not yet provide production account registration, TLS termination, object storage, a full desktop GUI, automatic updates, or complete field-level merging for every plugin. OneWoW and SavedInstances have explicit path-resolution rules, while unsupported plugins remain file-oriented. Test with a copy of a WoW directory before using real data.

### TLS deployment

For a direct TLS listener, provide both certificate and private key. The HTTP mode remains the default for local development.

```sh
./bin/wowsync-server --addr :8443 --data ./wowsync-data.json \
  --token "$WOWSYNC_TOKEN" --tls-cert /etc/wowsync/server.crt \
  --tls-key /etc/wowsync/server.key
```

The certificate and key must be supplied together. Keep the private key outside the repository and use a reverse proxy or managed certificate service for production deployments.
