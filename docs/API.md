# WoWSync HTTP API

This document describes the development service exposed by `cmd/wowsync-server`. It is an implementation reference, not a production security contract.

## Authentication

Requests may send `X-API-Key: <token>` or `Authorization: Bearer <token>`. The server also accepts `X-User: <user-id>` for space membership checks. Tokens are issued by `POST /v1/tokens` and persisted as hashes. The local `--token` flag remains supported for development.

All JSON requests use `Content-Type: application/json`. JSON request bodies are limited to 16 MiB. Successful responses are JSON unless noted.

## Endpoints

| Method | Path | Purpose |
|---|---|---|
| GET | `/healthz` | Liveness check. Returns `ok`. |
| POST | `/v1/users` | Create or replace a user. Body `{ "id": "u1", "name": "Alice" }`. |
| POST | `/v1/tokens` | Issue a device bearer token. Requires the configured bootstrap credential. |
| POST | `/v1/spaces` | Create a space. Send `X-User`. Body includes `{ "id": "wow-main" }`. Creator becomes owner. |
| GET | `/v1/spaces?id=wow-main` | Read a space visible to `X-User`. |
| POST | `/v1/sync/preview` | Dry-run a sync and return add/modify/delete actions. |
| POST | `/v1/sync/commit` | Commit a version after baseline conflict checking. |
| GET | `/v1/sync/download?space=wow-main` | Download the latest version. |
| GET | `/v1/sync/latest?space=wow-main` | Return the latest version wrapper. |
| GET | `/v1/sync/history?space=wow-main` | List versions visible to the caller. |
| GET | `/v1/sync/version?space=wow-main&id=<version>` | Read one version. |
| POST | `/v1/sync/rollback` | Create a new version from an existing version. |

## Version payload

A version contains `id`, `space`, `device`, `base`, `files`, and `createdAt`. Each file contains `path`, `scope`, `addon`, `content`, and `hash`. `scope` is the account or character classification from the scanner.

A commit request has this shape:

```json
{
  "space": "wow-main",
  "device": "desktop",
  "base": { "WTF/Account/A/SavedVariables/X.lua": "sha256" },
  "files": [{
    "path": "WTF/Account/A/SavedVariables/X.lua",
    "scope": "account",
    "addon": "SavedInstances",
    "content": "...",
    "hash": "sha256"
  }]
}
```

The server returns `{ "ok": true, "version": {...} }` on success. A stale concurrent edit returns `{ "ok": false, "conflicts": ["path"] }` and does not create a version.

Rollback accepts `{ "space": "wow-main", "version": "<id>", "device": "admin" }`. It creates a new version and preserves the original history entry.

## Example

```sh
curl -H 'X-API-Key: dev-secret' \
  -H 'X-User: alice' \
  'http://127.0.0.1:8787/v1/sync/history?space=wow-main'
```

The service currently uses JSON persistence and is intended for development or a trusted local network. Production deployment still requires TLS termination, a real identity provider, database/object storage, and operational controls.
