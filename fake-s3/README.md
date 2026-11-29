# fake-s3

An earlier standalone S3 stand-in, written in Node. The server now has its own S3 built in (`server/s3local`), so this
isn't needed to run it. It's kept for reference and for the tool tests that write into `data/preserved`.

```
npm start      # http://0.0.0.0:9000
npm test
```

## How the game server uses S3

| Who | Request | Purpose |
|---|---|---|
| Console | `GET` on a presigned URL | download a course |
| Console | multipart `POST` to a presigned URL | upload a course (`.bin`) or preview (`.jpg`) |
| Server | `HEAD` | compare an upload's size with the database |
| Server | `HEAD 900000.bin` at start | check the event course list exists |

Object names are `<dataID>.bin` and `<dataID>.jpg`. Upstream builds keys with and without a prefix, so only the last
path segment is used. S3 signatures aren't checked.

- `data/preserved/` holds the read-only archive.
- `data/uploads/` receives uploads. Files there take precedence over the archive, and `DELETE` only removes from it.

## Settings

| Variable | Default |
|---|---|
| `FAKE_S3_HTTP_PORT` | `9000` (`-1` off, `0` any free port) |
| `FAKE_S3_HTTPS_PORT`, `FAKE_S3_TLS_CERT`, `FAKE_S3_TLS_KEY` | off; HTTPS allows TLS 1.0-1.2 for old consoles |
| `FAKE_S3_HOST` | `0.0.0.0` |
| `FAKE_S3_PRESERVED_DIR` / `FAKE_S3_UPLOAD_DIR` | `./data/preserved` / `./data/uploads` |
| `FAKE_S3_MAX_UPLOAD` | 16 MiB |

To use it with the upstream server, set `PN_SMM_CONFIG_S3_ENDPOINT` to an address the console can reach and
`PN_SMM_CONFIG_S3_SECURE=false`. The other `PN_SMM_CONFIG_S3_*` values can be anything.
