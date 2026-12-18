-- Migration 112: Per-User Endorsement Consent (Opt-In / Opt-Out)
-- Allows each user to consent ('OPTED_IN') or decline ('OPTED_OUT') endorsement tasks.
-- When 'OPTED_OUT', endorsement tasks are hidden for that specific user without affecting regular tasks.

ALTER TABLE odyssey_user_profiles
    ADD COLUMN IF NOT EXISTS endorsement_consent TEXT NOT NULL DEFAULT 'PENDING'
        CHECK (endorsement_consent IN ('PENDING', 'OPTED_IN', 'OPTED_OUT')),
    ADD COLUMN IF NOT EXISTS endorsement_consent_updated_at TIMESTAMPTZ;
