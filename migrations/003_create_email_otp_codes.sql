-- Billboard Email OTP Codes (standard PostgreSQL, zero vendor lock-in).
-- Run this once in Supabase SQL Editor. Only SHA-256 code hashes are stored — never plaintext OTPs.
CREATE EXTENSION IF NOT EXISTS "pgcrypto";

CREATE TABLE IF NOT EXISTS email_otp_codes (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email       TEXT NOT NULL,
    purpose     TEXT NOT NULL DEFAULT 'login', -- login | recovery
    code_hash   TEXT NOT NULL,
    attempts    INT NOT NULL DEFAULT 0,
    expires_at  TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_email_otp_lookup
    ON email_otp_codes(email, purpose, created_at DESC);
