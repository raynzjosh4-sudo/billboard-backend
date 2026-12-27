# Billboard Backend Rules

## Maximum File Size (400 Lines)
- **No source file may exceed 400 lines.**
- Split growing domains into small, focused files inside dedicated nested sub-folders before reaching the limit.
- Before finishing any edit near the limit, check line counts and refactor if over 400 lines.

## Naming Conventions (Files & Functions)
- **File names must describe their exact responsibility** inside their folder — avoid vague names like `handler.go`, `utils.go`, `helpers.go`, `common.go`, or `misc.go`.
  - Good: `google_signin_handler.go`, `google_token_verifier.go`, `update_country_handler.go`, `update_country_store.go`, `refresh_session_handler.go`, `update_country_test.go`.
- **Function names must clearly state the action + target** (verb + noun), e.g.:
  - Good: `VerifyGoogleIDToken`, `SignInWithGoogle`, `UpdateUserCountry`, `ValidateCountryCode`, `RotateRefreshSession`, `RevokeSessionByHash`, `IsUsernameAvailable`.
  - Avoid vague names: `Handle`, `Process`, `Run`, `DoUpdate`, `Exec`, `Check`.
- Keep one clear responsibility per function; if a function does two distinct jobs, split it into clearly named helpers.

## Domain-First Nested Folder Structure
Organize code by **domain**, then **sub-feature** — avoid flat catch-all handler/store folders. Add deeper sub-folders whenever a feature grows.

```text
api/internal/
├── auth/
│   ├── google/         # google_signin_handler.go, google_token_verifier.go, google_signin_test.go
│   ├── email/          # email_otp_request_handler.go, email_otp_verify_handler.go, ...
│   ├── phone/          # phone_otp_request_handler.go, phone_otp_verify_handler.go, ...
│   └── session/        # jwt_token_manager.go, refresh_session_handler.go, logout_handler.go, auth_middleware.go
├── user/
│   ├── country/        # update_country_handler.go, validate_country_code.go, update_country_test.go
│   ├── displayname/    # update_display_name_handler.go, validate_display_name.go, ...
│   ├── username/       # update_username_handler.go, validate_username.go, ...
│   ├── bio/            # update_bio_handler.go, validate_bio.go, ...
│   ├── location/       # update_location_handler.go, ...
│   ├── avatar/         # update_avatar_handler.go, avatar_upload_signer.go, ...
│   └── profile/        # get_my_profile_handler.go, user_model.go, user_repository.go
├── platform/
│   ├── config/         # load_env_config.go
│   ├── httpkit/        # json_response.go, json_decode.go, error_response.go
│   ├── middleware/     # request_id.go, security_headers.go, cors_policy.go, rate_limiter.go, request_timeout.go
│   ├── db/             # postgres_pool.go, db_errors.go
│   └── logger/         # structured_logger.go (never log secrets, tokens, or raw PII)
└── server/             # build_http_router.go, graceful_shutdown.go
```

- Keep **per-field endpoints** for user profile edits (`PATCH /v1/me/country`, `/display-name`, `/username`, `/bio`, `/location`, `/avatar`) — never one giant update-all endpoint.

## Production API Checklist (Required on Every Endpoint)
1. **Authentication & Authorization:** Verify Bearer JWT via middleware on protected routes; derive `userID` strictly from token claims, never from request body.
2. **Strict Input Validation & Body Limits:** Cap JSON request body size (e.g. `http.MaxBytesReader`), reject unknown/malformed JSON, validate formats/lengths (UTF-8 runes), normalize emails/usernames/ISO codes.
3. **Consistent Error Envelope & Status Codes:** Return `{ "error": { "code": "...", "message": "..." } }` with accurate HTTP statuses (`400`, `401`, `403`, `404`, `409`, `413`, `429`, `500`). Never leak stack traces, SQL text, or internal errors to clients.
4. **Timeouts & Context Propagation:** Pass `r.Context()` into every DB/external call; configure HTTP `ReadHeaderTimeout`, `ReadTimeout`, `WriteTimeout`, `IdleTimeout`, and request context timeout.
5. **Security & Abuse Protection:** Set security headers (`X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`, `Cache-Control: no-store` on auth responses), explicit CORS policy, and rate limiting (strictest on auth/OTP/username-check endpoints).
6. **Concurrency, Conflicts & Idempotency:** Handle unique constraint races (`409`), atomic refresh-token rotation (`UPDATE ... WHERE`), and safe retries.
7. **Observability Without Secrets:** Attach request ID to every request/log; log method, path, status, latency, and request ID. Never print `.env` values, JWTs, refresh tokens, passwords, or OTP codes.
8. **Health, Shutdown & Tests:** Provide `/health` (liveness) and `/ready` (DB ping), support graceful `SIGINT`/`SIGTERM` shutdown, and include unit tests covering happy path, `400`, `401`, and `409` cases.

## Git Workflow (Always Commit Backend Changes)
- **Always commit backend changes to git** (and push to `origin main` when appropriate so Render auto-deploys) after verifying `go vet`, `go test`, and `go build` pass.
- Never stage or commit `.env` files, credentials, or secrets.
