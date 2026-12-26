-- Billboard Phone OTP Codes (standard PostgreSQL, zero vendor lock-in).
-- Run this once in Supabase SQL Editor. Only SHA-256 code hashes are stored — never plaintext OTPs.
CREATE EXTENSION IF NOT EXISTS "pgcrypto";

CREATE TABLE IF NOT EXISTS phone_otp_codes (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    phone       TEXT NOT NULL, -- E.164 format e.g. +256700123456
    code_hash   TEXT NOT NULL,
    attempts    INT NOT NULL DEFAULT 0,
    expires_at  TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_phone_otp_lookup
    ON phone_otp_codes(phone, created_at DESC);
