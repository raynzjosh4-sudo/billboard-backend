# billboard-backend

Hybrid backend combining **Go 1.27** (`api/` — REST API, auth, statuses, activity, FCM push) with **Erlang/OTP** (`realtime/` — real-time Pings, 2-way ephemeral Bells, presence, 24h auto-expiry).

- **Deploy:** Ready for **Render** (`render.yaml`) and **Google Cloud Run** (`api/Dockerfile` — same distroless container!).

- **Database:** Supabase PostgreSQL (text, metadata & URL paths only — zero lock-in, swap `DATABASE_URL` to standalone Postgres anytime).
- **Media:** Cloudflare R2 (photos, videos, voice clips, thumbnails, cropped avatars).

## Quick Start (Go API — Google Auth)

1. Copy `.env.example` → `.env` (or export env vars):
   - Leave `DATABASE_URL` empty with `DEV_MEMORY_DB=true` to test immediately without Supabase.
   - Or paste your Supabase Postgres URI into `DATABASE_URL` after running `migrations/001_initial_schema.sql`.
2. Run:
   ```powershell
   cd api
   go mod tidy
   go test ./...
   go run ./cmd/server
   ```

## Endpoints (Milestone 1 — Google Auth)

| Method | Path | Auth | Description |
| :--- | :--- | :--- | :--- |
| `GET` | `/health` | Public | Server health + DB mode |
| `POST` | `/v1/auth/google` | Public | Verify Google ID token, create/find user, return JWT + refresh token + `needs_country` |
| `POST` | `/v1/auth/refresh` | Public | Rotate refresh token (multi-account safe) |
| `POST` | `/v1/auth/logout` | Public/Bearer | Revoke session by refresh token |
| `GET` | `/v1/me` | Bearer JWT | Return current authenticated user |

### Local Mock Google Test (when `DEV_ALLOW_MOCK_GOOGLE=true` and `GOOGLE_CLIENT_ID` is empty)
```powershell
curl -X POST http://localhost:8080/v1/auth/google `
  -H "Content-Type: application/json" `
  -d '{"id_token":"mock:josh@example.com:Josh R.","device_id":"pixel-test"}'
```
