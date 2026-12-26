# nostr-client

A mobile-first Twitter-like Nostr client built with SolidJS and embedded into a single Go binary.

## Features

- **NIP-46 (Nostr Connect / Bunker)** authentication:
  - Client-initiated `nostrconnect://` deep link & QR code (optimized for Android Amber)
  - Bunker-initiated `bunker://` URI / NIP-05 login (nsec.app, Amber, self-hosted bunkers)
  - Automatic session persistence & reconnect on mobile `visibilitychange`
- **NIP-65 (Outbox Model)** relay routing:
  - Discovers `kind:10002` relay lists and caches them in IndexedDB
  - Greedy set-cover relay selection (capped for mobile WebSocket limits)
  - Routes writes to own Write relays + mentioned users' Read relays
- **Image Uploads**:
  - Blossom (BUD-02, `kind:24242`) and NIP-96 (`kind:27235`) support
  - Client-side EXIF stripping, resizing, and NIP-92 `imeta` tag generation
- **Notifications**:
  - Subscribes to mentions, replies, reposts, and reactions on NIP-65 Read relays
  - Unread badge tracking and grouped reaction notifications
- **Mobile-first PWA UI**:
  - Bottom navigation bar, virtualized timeline, pull-to-refresh, optimistic UI

## Build & Run

```bash
# Build frontend and Go binary
make build-nostr-client

# Run
./dist/nostr-client --addr :8080
```

## Local Development (HMR)

```bash
# Terminal 1: SolidJS Vite dev server
npm --prefix internal/nostrclient/web/frontend run dev

# Terminal 2: Go server proxying to Vite
go run ./cmd/nostr-client --addr :8080 --dev-proxy http://localhost:5173
```

## Configuration (Environment Variables)

| Variable | Default | Description |
| :--- | :--- | :--- |
| `NOSTR_CLIENT_LISTEN_ADDR` | `:8080` | HTTP listen address |
| `NOSTR_CLIENT_APP_NAME` | `Nostr Client` | Display name shown in UI & NIP-46 metadata |
| `NOSTR_CLIENT_DEV_PROXY_URL` | `""` | Vite dev server URL for local development |
| `NOSTR_CLIENT_BOOTSTRAP_RELAYS` | `wss://purplepag.es,...` | Comma-separated indexer relays for `kind:10002` / `kind:3` / `kind:0` |
| `NOSTR_CLIENT_DEFAULT_RELAYS` | `wss://relay.damus.io,...` | Fallback relays when NIP-65 list is unavailable |
| `NOSTR_CLIENT_NIP46_RELAYS` | `wss://relay.nsec.app,...` | Relays used for NIP-46 bunker communication |
| `NOSTR_CLIENT_BLOSSOM_SERVERS` | `https://blossom.primal.net,...` | Default Blossom media servers |
| `NOSTR_CLIENT_DEFAULT_NIP96_URL` | `https://nostr.build/api/v2/nip96/upload` | Default NIP-96 upload endpoint |
| `NOSTR_CLIENT_MAX_OUTBOX_RELAYS` | `12` | Maximum simultaneous Outbox relays |
