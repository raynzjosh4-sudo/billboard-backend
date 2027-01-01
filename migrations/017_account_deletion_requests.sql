-- Account Deletion Audit & Manual Verification Requests (Google Play Data Safety compliant).
CREATE EXTENSION IF NOT EXISTS "pgcrypto";

CREATE TABLE IF NOT EXISTS public.account_deletion_requests (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    reference_code  TEXT UNIQUE NOT NULL,
    matched_user_id UUID,
    identifier_hash TEXT NOT NULL DEFAULT '',
    identifier_mask TEXT NOT NULL DEFAULT '',
    identifier_type TEXT NOT NULL DEFAULT 'email',
    contact_email   TEXT NOT NULL DEFAULT '',
    reason          TEXT NOT NULL DEFAULT '',
    method          TEXT NOT NULL DEFAULT 'web_email_otp',
    status          TEXT NOT NULL DEFAULT 'pending_verification',
    verified_at     TIMESTAMPTZ,
    completed_at    TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_account_deletion_ref
    ON public.account_deletion_requests (reference_code);

ALTER TABLE public.account_deletion_requests ENABLE ROW LEVEL SECURITY;
