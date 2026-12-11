-- ============================================================
-- Migration 110: Include Pending Claims in Wallet Hard Cap Invariant
--                and Enforce Canonical Lock Order on Claim Processing
--
-- Fixes P0 Claim/Refund Invariant Gap from Migration 109:
--   Invariant: wallet_balance + task_reservations + pending_claims <= wallet_balance_cap
--
-- 1. odyssey_pending_claims_total(p_user_uid):
--    - Sums coins_redeemed for all PENDING claims of the user.
-- 2. odyssey_get_wallet_headroom(p_user_uid):
--    - Deducts BOTH odyssey_reserved_all_periods AND odyssey_pending_claims_total.
--    - Creating a claim (coins -C, pending_claims +C) keeps headroom invariant.
--    - Approving a claim (pending_claims -C) legitimately frees headroom.
--    - Rejecting a claim (pending_claims -C, coins +C) always succeeds without P0029.
-- 3. odyssey_enforce_wallet_balance_cap trigger:
--    - Enforces (NEW.coins + task_reservations + pending_claims) <= wallet_balance_cap.
-- 4. odyssey_process_claim:
--    - Canonical lock order: odyssey_user_profiles FOR UPDATE -> odyssey_claims FOR UPDATE.
--    - Updates claim status to REJECTED before crediting CLAIM_REFUND to coins.
-- ============================================================

-- 1. Pending Claims Total Resolver
CREATE OR REPLACE FUNCTION odyssey_pending_claims_total(p_user_uid TEXT)
RETURNS INT
LANGUAGE sql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
    SELECT COALESCE(SUM(coins_redeemed), 0)::INT
    FROM odyssey_claims
    WHERE user_uid = p_user_uid
      AND status = 'PENDING'
      AND coins_redeemed > 0;
$$;
REVOKE ALL ON FUNCTION odyssey_pending_claims_total(TEXT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_pending_claims_total(TEXT) TO service_role;

-- 2. Updated Wallet Headroom Resolver (includes pending claims)
CREATE OR REPLACE FUNCTION odyssey_get_wallet_headroom(p_user_uid TEXT)
RETURNS INT
LANGUAGE plpgsql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_cap INT;
    v_coins INT;
    v_task_reserved INT;
    v_pending_claims INT;
BEGIN
    SELECT CASE WHEN role = 'MEMBER' THEN wallet_balance_cap ELSE NULL END,
           COALESCE(coins, 0)
    INTO v_cap, v_coins
    FROM odyssey_user_profiles
    WHERE uid = p_user_uid;

    IF NOT FOUND OR v_cap IS NULL OR v_cap <= 0 THEN
        RETURN NULL;
    END IF;

    v_task_reserved := odyssey_reserved_all_periods(p_user_uid);
    v_pending_claims := odyssey_pending_claims_total(p_user_uid);
    RETURN GREATEST(0, v_cap - v_coins - v_task_reserved - v_pending_claims);
END;
$$;
REVOKE ALL ON FUNCTION odyssey_get_wallet_headroom(TEXT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_get_wallet_headroom(TEXT) TO service_role;

-- 3. Updated Defense-in-Depth Trigger on odyssey_user_profiles.coins
CREATE OR REPLACE FUNCTION odyssey_enforce_wallet_balance_cap()
RETURNS TRIGGER
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_task_reserved INT;
    v_pending_claims INT;
BEGIN
    IF NEW.coins > COALESCE(OLD.coins, 0)
       AND NEW.wallet_balance_cap IS NOT NULL
       AND NEW.wallet_balance_cap > 0
    THEN
        v_task_reserved := odyssey_reserved_all_periods(NEW.uid);
        v_pending_claims := odyssey_pending_claims_total(NEW.uid);
        IF (NEW.coins + v_task_reserved + v_pending_claims) > NEW.wallet_balance_cap THEN
            RAISE EXCEPTION 'Penambahan saldo ditolak: total saldo (% koin) + reservasi tugas (% koin) + klaim pending (% koin) melebihi batas maksimal wallet (% koin)',
                NEW.coins, v_task_reserved, v_pending_claims, NEW.wallet_balance_cap
                USING ERRCODE = 'P0029';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

-- 4. Canonical Lock Order in odyssey_process_claim (Profile FOR UPDATE -> Claim FOR UPDATE)
CREATE OR REPLACE FUNCTION odyssey_process_claim(
    p_claim_id BIGINT,
    p_status TEXT,
    p_admin_notes TEXT DEFAULT NULL
) RETURNS JSONB
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_claim_uid TEXT;
    v_claim RECORD;
BEGIN
    -- 1. Lookup target user_uid without lock
    SELECT user_uid INTO v_claim_uid FROM odyssey_claims WHERE id = p_claim_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Klaim tidak ditemukan' USING ERRCODE = 'P0002';
    END IF;

    -- 2. Canonical Root Lock: Lock user profile FIRST
    PERFORM 1 FROM odyssey_user_profiles WHERE uid = v_claim_uid FOR UPDATE;

    -- 3. Lock claim row SECOND
    SELECT * INTO v_claim FROM odyssey_claims WHERE id = p_claim_id FOR UPDATE;
    IF v_claim.status != 'PENDING' THEN
        RAISE EXCEPTION 'Klaim sudah diproses sebelumnya' USING ERRCODE = 'P0004';
    END IF;

    IF p_status = 'APPROVED' THEN
        UPDATE odyssey_claims
        SET status = 'APPROVED', admin_notes = p_admin_notes, processed_at = now()
        WHERE id = p_claim_id;

    ELSIF p_status = 'REJECTED' THEN
        -- Mark claim REJECTED first so odyssey_pending_claims_total releases before coins refund
        UPDATE odyssey_claims
        SET status = 'REJECTED', admin_notes = p_admin_notes, processed_at = now()
        WHERE id = p_claim_id;

        -- 1. Refund to ledger (+amount)
        INSERT INTO odyssey_coin_transactions (user_uid, amount, type, reference_id, description)
        VALUES (v_claim.user_uid, v_claim.coins_redeemed, 'CLAIM_REFUND', p_claim_id::TEXT, 'Pengembalian koin: Klaim ditolak');

        -- 2. Refund balance projection (invariant: coins + C + pending_claims - C = constant)
        UPDATE odyssey_user_profiles
        SET coins = coins + v_claim.coins_redeemed
        WHERE uid = v_claim.user_uid;
    ELSE
        RAISE EXCEPTION 'Status tidak valid' USING ERRCODE = 'P0005';
    END IF;

    RETURN jsonb_build_object('success', true, 'status', p_status);
END;
$$;
REVOKE ALL ON FUNCTION odyssey_process_claim(BIGINT, TEXT, TEXT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_process_claim(BIGINT, TEXT, TEXT) TO service_role;

-- 5. Bump schema version
INSERT INTO odyssey_schema_version(key, value)
VALUES ('schema_version', '110_wallet_hard_cap_pending_claims_invariant')
ON CONFLICT(key) DO UPDATE SET value = EXCLUDED.value, updated_at = timezone('utc'::text, now());
