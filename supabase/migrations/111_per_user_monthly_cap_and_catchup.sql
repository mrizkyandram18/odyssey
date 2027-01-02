-- ============================================================
-- Migration 111: Per-User Monthly Earning Cap Continuity, Catch-Up Tasks,
--                Sanctioned-RPC Ceiling/Timezone Concurrency, & Durable Batch Idempotency
--                (Design v3.4 — Alternative A)
--
-- Preserves all Migration 107 invariants (canonical lock order, 4 submission/ledger
-- constraints, strict PENDING no-op, cross-month accounting, P0028) AND all
-- Migration 109/110 wallet_balance_cap / odyssey_get_wallet_headroom invariants.
-- Zero new tables created; reuses odyssey_member_monthly_targets & odyssey_system_config.
-- Does NOT re-enable odyssey_calc_target_reward.
-- ============================================================

-- ============================================================
-- PART 1: Verified Sanitization & Schema Evolution of odyssey_member_monthly_targets
-- ============================================================
DO $$
DECLARE
    r RECORD;
    v_shifted DATE;
    v_existing RECORD;
    v_bad_count INT;
BEGIN
    FOR r IN
        SELECT *
        FROM odyssey_member_monthly_targets
        WHERE EXTRACT(DAY FROM period_start) != 1
        ORDER BY user_uid, created_at ASC
    LOOP
        v_shifted := (r.period_start + INTERVAL '1 day')::DATE;

        -- Proven .UTC() shift check: next day is 1st of month AND created_at >= shifted month 1st
        IF EXTRACT(DAY FROM v_shifted) = 1
           AND r.created_at >= v_shifted::TIMESTAMPTZ
        THEN
            SELECT * INTO v_existing
            FROM odyssey_member_monthly_targets
            WHERE user_uid = r.user_uid AND period_start = v_shifted
            FOR UPDATE;

            IF FOUND THEN
                -- Resolve PK collision deterministically: keep latest created_at
                IF r.created_at > v_existing.created_at THEN
                    UPDATE odyssey_member_monthly_targets
                    SET target = r.target,
                        assigned_by = COALESCE(r.assigned_by, v_existing.assigned_by),
                        created_at = r.created_at,
                        period_end = GREATEST(v_existing.period_end, r.period_end)
                    WHERE user_uid = r.user_uid AND period_start = v_shifted;
                END IF;
                DELETE FROM odyssey_member_monthly_targets
                WHERE user_uid = r.user_uid AND period_start = r.period_start;
            ELSE
                UPDATE odyssey_member_monthly_targets
                SET period_start = v_shifted
                WHERE user_uid = r.user_uid AND period_start = r.period_start;
            END IF;
        END IF;
    END LOOP;

    -- Fail-closed if any unverified non-1st-of-month period_start remains
    SELECT COUNT(*)::INT INTO v_bad_count
    FROM odyssey_member_monthly_targets
    WHERE EXTRACT(DAY FROM period_start) != 1;

    IF v_bad_count > 0 THEN
        RAISE EXCEPTION 'Terdapat % baris anomali period_start != tanggal 1 di odyssey_member_monthly_targets yang gagal diverifikasi otomatis', v_bad_count
            USING ERRCODE = 'P0005';
    END IF;
END $$;

-- Schema evolution (keep target BETWEEN 1 AND 10000 when non-null; allow NULL target)
ALTER TABLE odyssey_member_monthly_targets
    ALTER COLUMN target DROP NOT NULL,
    ADD COLUMN IF NOT EXISTS monthly_earning_cap INT CHECK (monthly_earning_cap IS NULL OR monthly_earning_cap >= 0),
    ADD COLUMN IF NOT EXISTS income_status odyssey_income_status,
    ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT timezone('utc'::text, now());

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'chk_monthly_targets_period_order'
    ) THEN
        ALTER TABLE odyssey_member_monthly_targets
            ADD CONSTRAINT chk_monthly_targets_period_order
            CHECK (period_end > period_start) NOT VALID;
        ALTER TABLE odyssey_member_monthly_targets
            VALIDATE CONSTRAINT chk_monthly_targets_period_order;
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'chk_monthly_targets_first_of_month'
    ) THEN
        ALTER TABLE odyssey_member_monthly_targets
            ADD CONSTRAINT chk_monthly_targets_first_of_month
            CHECK (EXTRACT(DAY FROM period_start) = 1) NOT VALID;
        ALTER TABLE odyssey_member_monthly_targets
            VALIDATE CONSTRAINT chk_monthly_targets_first_of_month;
    END IF;
END $$;

REVOKE ALL ON odyssey_member_monthly_targets FROM PUBLIC, anon, authenticated;
GRANT ALL ON odyssey_member_monthly_targets TO service_role;

-- ============================================================
-- PART 2: Dynamic System Timezone & Global Ceiling Helpers
-- ============================================================
CREATE OR REPLACE FUNCTION odyssey_get_system_timezone()
RETURNS TEXT
LANGUAGE plpgsql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_tz TEXT;
BEGIN
    SELECT NULLIF(trim(value), '') INTO v_tz
    FROM odyssey_system_config
    WHERE key = 'timezone';

    IF v_tz IS NULL OR NOT EXISTS (SELECT 1 FROM pg_timezone_names WHERE name = v_tz) THEN
        RETURN 'Asia/Jakarta';
    END IF;
    RETURN v_tz;
END;
$$;
REVOKE ALL ON FUNCTION odyssey_get_system_timezone() FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_get_system_timezone() TO service_role;

CREATE OR REPLACE FUNCTION odyssey_get_global_earning_cap_ceiling()
RETURNS INT
LANGUAGE plpgsql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_raw TEXT;
BEGIN
    SELECT NULLIF(trim(value), '') INTO v_raw
    FROM odyssey_system_config
    WHERE key = 'max_monthly_earning_cap_ceiling';

    IF v_raw IS NULL OR v_raw !~ '^[0-9]+$' THEN
        RETURN 10000;
    END IF;
    -- Preserves 0 as explicit ceiling = 0 (never falls back to 10000 for 0)
    RETURN LEAST(v_raw::BIGINT, 2147483647)::INT;
END;
$$;
REVOKE ALL ON FUNCTION odyssey_get_global_earning_cap_ceiling() FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_get_global_earning_cap_ceiling() TO service_role;

-- Update odyssey_earning_cap_period_bounds to use validated dynamic timezone
CREATE OR REPLACE FUNCTION odyssey_earning_cap_period_bounds(p_tz TEXT DEFAULT NULL)
RETURNS TABLE (period_start_ts TIMESTAMPTZ, period_end_ts TIMESTAMPTZ)
LANGUAGE plpgsql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_tz TEXT;
    v_now_tz TIMESTAMP;
    v_ps DATE;
    v_pe DATE;
BEGIN
    IF p_tz IS NOT NULL AND trim(p_tz) != '' AND EXISTS (SELECT 1 FROM pg_timezone_names WHERE name = trim(p_tz)) THEN
        v_tz := trim(p_tz);
    ELSE
        v_tz := odyssey_get_system_timezone();
    END IF;

    v_now_tz := timezone(v_tz, now());
    v_ps := date_trunc('month', v_now_tz)::DATE;
    v_pe := (date_trunc('month', v_now_tz) + interval '1 month')::DATE;

    period_start_ts := (v_ps::TEXT || ' 00:00:00')::TIMESTAMP AT TIME ZONE v_tz;
    period_end_ts   := (v_pe::TEXT || ' 00:00:00')::TIMESTAMP AT TIME ZONE v_tz;
    RETURN NEXT;
END;
$$;
REVOKE ALL ON FUNCTION odyssey_earning_cap_period_bounds(TEXT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_earning_cap_period_bounds(TEXT) TO service_role;

-- ============================================================
-- PART 3: Period-Specific Settled, Reserved, and Carry-Forward Cap Resolvers
-- ============================================================
CREATE OR REPLACE FUNCTION odyssey_reserved_this_period_for_month(
    p_user_uid TEXT,
    p_period_year INT,
    p_period_month INT
) RETURNS INT
LANGUAGE plpgsql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_tz TEXT;
    v_ps TIMESTAMPTZ;
    v_pe TIMESTAMPTZ;
    v_sum INT;
BEGIN
    v_tz := odyssey_get_system_timezone();
    v_ps := (make_date(p_period_year, p_period_month, 1)::TEXT || ' 00:00:00')::TIMESTAMP AT TIME ZONE v_tz;
    v_pe := ((make_date(p_period_year, p_period_month, 1) + interval '1 month')::DATE::TEXT || ' 00:00:00')::TIMESTAMP AT TIME ZONE v_tz;

    SELECT COALESCE(SUM(reserved_coins), 0)::INT INTO v_sum
    FROM odyssey_task_submissions
    WHERE user_uid = p_user_uid
      AND status = 'PENDING'
      AND (
          (reserved_period_year IS NOT NULL AND reserved_period_year = p_period_year AND reserved_period_month = p_period_month)
          OR
          (reserved_period_year IS NULL AND created_at >= v_ps AND created_at < v_pe)
      );
    RETURN COALESCE(v_sum, 0);
END;
$$;
REVOKE ALL ON FUNCTION odyssey_reserved_this_period_for_month(TEXT, INT, INT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_reserved_this_period_for_month(TEXT, INT, INT) TO service_role;

CREATE OR REPLACE FUNCTION odyssey_reserved_this_period(p_user_uid TEXT)
RETURNS INT
LANGUAGE plpgsql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_tz TEXT;
    v_now TIMESTAMP;
BEGIN
    v_tz := odyssey_get_system_timezone();
    v_now := timezone(v_tz, now());
    RETURN odyssey_reserved_this_period_for_month(
        p_user_uid,
        EXTRACT(YEAR FROM v_now)::INT,
        EXTRACT(MONTH FROM v_now)::INT
    );
END;
$$;
REVOKE ALL ON FUNCTION odyssey_reserved_this_period(TEXT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_reserved_this_period(TEXT) TO service_role;

CREATE OR REPLACE FUNCTION odyssey_earned_this_period_for_month(
    p_user_uid TEXT,
    p_period_year INT,
    p_period_month INT
) RETURNS INT
LANGUAGE plpgsql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_tz TEXT;
    v_ps TIMESTAMPTZ;
    v_pe TIMESTAMPTZ;
    v_sum INT;
BEGIN
    v_tz := odyssey_get_system_timezone();
    v_ps := (make_date(p_period_year, p_period_month, 1)::TEXT || ' 00:00:00')::TIMESTAMP AT TIME ZONE v_tz;
    v_pe := ((make_date(p_period_year, p_period_month, 1) + interval '1 month')::DATE::TEXT || ' 00:00:00')::TIMESTAMP AT TIME ZONE v_tz;

    SELECT COALESCE(SUM(amount), 0)::INT INTO v_sum
    FROM odyssey_coin_transactions
    WHERE user_uid = p_user_uid
      AND type = 'TASK_REWARD'
      AND (
          (period_year IS NOT NULL AND period_year = p_period_year AND period_month = p_period_month)
          OR
          (period_year IS NULL AND created_at >= v_ps AND created_at < v_pe)
      );
    RETURN COALESCE(v_sum, 0);
END;
$$;
REVOKE ALL ON FUNCTION odyssey_earned_this_period_for_month(TEXT, INT, INT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_earned_this_period_for_month(TEXT, INT, INT) TO service_role;

CREATE OR REPLACE FUNCTION odyssey_earned_this_period(p_user_uid TEXT)
RETURNS INT
LANGUAGE plpgsql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_tz TEXT;
    v_now TIMESTAMP;
BEGIN
    v_tz := odyssey_get_system_timezone();
    v_now := timezone(v_tz, now());
    RETURN odyssey_earned_this_period_for_month(
        p_user_uid,
        EXTRACT(YEAR FROM v_now)::INT,
        EXTRACT(MONTH FROM v_now)::INT
    );
END;
$$;
REVOKE ALL ON FUNCTION odyssey_earned_this_period(TEXT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_earned_this_period(TEXT) TO service_role;

CREATE OR REPLACE FUNCTION odyssey_earned_this_period(p_user_uid TEXT, p_tz TEXT)
RETURNS INT
LANGUAGE plpgsql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_ps TIMESTAMPTZ;
    v_pe TIMESTAMPTZ;
    v_year INT;
    v_month INT;
    v_sum INT;
    v_tz TEXT;
BEGIN
    IF p_tz IS NOT NULL AND trim(p_tz) != '' AND EXISTS (SELECT 1 FROM pg_timezone_names WHERE name = trim(p_tz)) THEN
        v_tz := trim(p_tz);
    ELSE
        v_tz := odyssey_get_system_timezone();
    END IF;
    SELECT period_start_ts, period_end_ts INTO v_ps, v_pe FROM odyssey_earning_cap_period_bounds(v_tz);
    v_year := EXTRACT(YEAR FROM timezone(v_tz, v_ps))::INT;
    v_month := EXTRACT(MONTH FROM timezone(v_tz, v_ps))::INT;

    SELECT COALESCE(SUM(amount), 0)::INT INTO v_sum
    FROM odyssey_coin_transactions
    WHERE user_uid = p_user_uid
      AND type = 'TASK_REWARD'
      AND (
          (period_year IS NOT NULL AND period_year = v_year AND period_month = v_month)
          OR
          (period_year IS NULL AND created_at >= v_ps AND created_at < v_pe)
      );
    RETURN COALESCE(v_sum, 0);
END;
$$;
REVOKE ALL ON FUNCTION odyssey_earned_this_period(TEXT, TEXT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_earned_this_period(TEXT, TEXT) TO service_role;

-- Carry-forward aware effective cap resolver (respects DISABLED; never resurrects older CONFIGURED)
CREATE OR REPLACE FUNCTION odyssey_get_effective_earning_cap_for_period(
    p_user_uid TEXT,
    p_period_year INT,
    p_period_month INT,
    p_override_ceiling INT DEFAULT NULL,
    p_override_deduction INT DEFAULT NULL
) RETURNS INT
LANGUAGE plpgsql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_role TEXT;
    v_prof_status odyssey_income_status;
    v_prof_cap INT;
    v_hist_status odyssey_income_status;
    v_hist_cap INT;
    v_eff_status odyssey_income_status;
    v_base_cap INT;
    v_ceiling INT;
    v_deduction INT := 0;
    v_period_start DATE;
BEGIN
    IF p_period_year IS NULL OR p_period_year < 2024 OR p_period_year > 2100
       OR p_period_month IS NULL OR p_period_month < 1 OR p_period_month > 12 THEN
        RETURN 0;
    END IF;

    SELECT role, income_status, monthly_earning_cap
    INTO v_role, v_prof_status, v_prof_cap
    FROM odyssey_user_profiles
    WHERE uid = p_user_uid;

    IF NOT FOUND OR v_role IS NULL OR v_role != 'MEMBER' THEN
        RETURN 0;
    END IF;

    v_period_start := make_date(p_period_year, p_period_month, 1);

    -- Latest configured status/cap row at or before period_start (respects DISABLED)
    SELECT income_status, monthly_earning_cap
    INTO v_hist_status, v_hist_cap
    FROM odyssey_member_monthly_targets
    WHERE user_uid = p_user_uid
      AND period_start <= v_period_start
      AND income_status IS NOT NULL
    ORDER BY period_start DESC
    LIMIT 1;

    IF FOUND THEN
        v_eff_status := v_hist_status;
        v_base_cap := v_hist_cap;
    ELSE
        v_eff_status := v_prof_status;
        v_base_cap := v_prof_cap;
    END IF;

    IF v_eff_status IS NULL OR v_eff_status != 'CONFIGURED' THEN
        RETURN 0;
    END IF;
    IF v_base_cap IS NULL OR v_base_cap <= 0 THEN
        RETURN 0;
    END IF;

    IF p_override_ceiling IS NOT NULL THEN
        v_ceiling := GREATEST(0, p_override_ceiling);
    ELSE
        v_ceiling := odyssey_get_global_earning_cap_ceiling();
    END IF;

    v_base_cap := LEAST(v_base_cap, v_ceiling);

    IF p_override_deduction IS NOT NULL THEN
        v_deduction := GREATEST(0, p_override_deduction);
    ELSE
        SELECT COALESCE(deduction_amount, 0) INTO v_deduction
        FROM odyssey_member_monthly_adjustments
        WHERE user_uid = p_user_uid
          AND period_year = p_period_year
          AND period_month = p_period_month;
    END IF;

    RETURN GREATEST(0, v_base_cap - COALESCE(v_deduction, 0));
END;
$$;
REVOKE ALL ON FUNCTION odyssey_get_effective_earning_cap_for_period(TEXT, INT, INT, INT, INT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_get_effective_earning_cap_for_period(TEXT, INT, INT, INT, INT) TO service_role;

CREATE OR REPLACE FUNCTION odyssey_get_effective_earning_cap(p_user_uid TEXT)
RETURNS INT
LANGUAGE plpgsql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_tz TEXT;
    v_now TIMESTAMP;
BEGIN
    v_tz := odyssey_get_system_timezone();
    v_now := timezone(v_tz, now());
    RETURN odyssey_get_effective_earning_cap_for_period(
        p_user_uid,
        EXTRACT(YEAR FROM v_now)::INT,
        EXTRACT(MONTH FROM v_now)::INT
    );
END;
$$;
REVOKE ALL ON FUNCTION odyssey_get_effective_earning_cap(TEXT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_get_effective_earning_cap(TEXT) TO service_role;

CREATE OR REPLACE FUNCTION odyssey_get_available_allowance(p_user_uid TEXT)
RETURNS INT
LANGUAGE plpgsql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_cap INT;
    v_settled INT;
    v_reserved INT;
BEGIN
    v_cap := odyssey_get_effective_earning_cap(p_user_uid);
    IF v_cap IS NULL OR v_cap <= 0 THEN
        RETURN 0;
    END IF;
    v_settled := odyssey_earned_this_period(p_user_uid);
    v_reserved := odyssey_reserved_this_period(p_user_uid);
    RETURN GREATEST(0, v_cap - v_settled - v_reserved);
END;
$$;
REVOKE ALL ON FUNCTION odyssey_get_available_allowance(TEXT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_get_available_allowance(TEXT) TO service_role;

-- Update odyssey_is_earning_halted: cap <= 0 is halted (0 never means unlimited)
CREATE OR REPLACE FUNCTION odyssey_is_earning_halted(p_user_uid TEXT)
RETURNS BOOLEAN
LANGUAGE plpgsql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_cap INT;
    v_settled INT;
BEGIN
    v_cap := odyssey_get_effective_earning_cap(p_user_uid);
    IF v_cap IS NULL OR v_cap <= 0 THEN
        RETURN TRUE;
    END IF;
    v_settled := odyssey_earned_this_period(p_user_uid);
    RETURN v_settled >= v_cap;
END;
$$;
REVOKE ALL ON FUNCTION odyssey_is_earning_halted(TEXT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_is_earning_halted(TEXT) TO service_role;

-- Idempotent current-month backfill for members whose monthly row is not yet initialized
DO $$
DECLARE
    v_tz TEXT;
    v_ps DATE;
    v_pe DATE;
BEGIN
    v_tz := odyssey_get_system_timezone();
    v_ps := date_trunc('month', timezone(v_tz, now()))::DATE;
    v_pe := (v_ps + interval '1 month')::DATE;

    INSERT INTO odyssey_member_monthly_targets (
        user_uid, period_start, period_end, target, monthly_earning_cap, income_status, created_at, updated_at
    )
    SELECT
        uid,
        v_ps,
        v_pe,
        CASE WHEN monthly_coin_target BETWEEN 1 AND 10000 THEN monthly_coin_target ELSE NULL END,
        CASE
            WHEN income_status = 'CONFIGURED' THEN GREATEST(0, COALESCE(monthly_earning_cap, 0))
            ELSE 0
        END,
        income_status,
        timezone('utc'::text, now()),
        timezone('utc'::text, now())
    FROM odyssey_user_profiles
    WHERE role = 'MEMBER'
      AND income_status IS NOT NULL
    ON CONFLICT (user_uid, period_start) DO UPDATE
    SET monthly_earning_cap = COALESCE(odyssey_member_monthly_targets.monthly_earning_cap, EXCLUDED.monthly_earning_cap),
        income_status = COALESCE(odyssey_member_monthly_targets.income_status, EXCLUDED.income_status),
        updated_at = timezone('utc'::text, now())
    WHERE odyssey_member_monthly_targets.income_status IS NULL;
END $$;

-- Authoritative Family Monthly Summary RPC for Go Admin & Budget Reconciliation
CREATE OR REPLACE FUNCTION odyssey_get_family_monthly_earning_summary(
    p_family_id TEXT,
    p_period_year INT,
    p_period_month INT
) RETURNS TABLE (
    user_uid TEXT,
    earned_coins INT,
    reserved_coins INT
)
LANGUAGE plpgsql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_tz TEXT;
    v_ps TIMESTAMPTZ;
    v_pe TIMESTAMPTZ;
BEGIN
    v_tz := odyssey_get_system_timezone();
    v_ps := (make_date(p_period_year, p_period_month, 1)::TEXT || ' 00:00:00')::TIMESTAMP AT TIME ZONE v_tz;
    v_pe := ((make_date(p_period_year, p_period_month, 1) + interval '1 month')::DATE::TEXT || ' 00:00:00')::TIMESTAMP AT TIME ZONE v_tz;

    RETURN QUERY
    SELECT
        p.uid::TEXT AS user_uid,
        COALESCE((
            SELECT SUM(tx.amount)::INT
            FROM odyssey_coin_transactions tx
            WHERE tx.user_uid = p.uid
              AND tx.type = 'TASK_REWARD'
              AND (
                  (tx.period_year IS NOT NULL AND tx.period_year = p_period_year AND tx.period_month = p_period_month)
                  OR
                  (tx.period_year IS NULL AND tx.created_at >= v_ps AND tx.created_at < v_pe)
              )
        ), 0)::INT AS earned_coins,
        COALESCE((
            SELECT SUM(s.reserved_coins)::INT
            FROM odyssey_task_submissions s
            WHERE s.user_uid = p.uid
              AND s.status = 'PENDING'
              AND s.reserved_coins > 0
              AND (
                  (s.reserved_period_year IS NOT NULL AND s.reserved_period_year = p_period_year AND s.reserved_period_month = p_period_month)
                  OR
                  (s.reserved_period_year IS NULL AND s.created_at >= v_ps AND s.created_at < v_pe)
              )
        ), 0)::INT AS reserved_coins
    FROM odyssey_user_profiles p
    WHERE p.family_id = p_family_id;
END;
$$;
REVOKE ALL ON FUNCTION odyssey_get_family_monthly_earning_summary(TEXT, INT, INT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_get_family_monthly_earning_summary(TEXT, INT, INT) TO service_role;

-- ============================================================
-- PART 4: Sanctioned RPCs & Concurrency Guards (v3.4 Lock Discipline)
--   * No BEFORE STATEMENT lock on odyssey_system_config!
--   * Only ceiling & timezone RPCs acquire EXCLUSIVE(2026107, 1) BEFORE row locks.
--   * Forbid SHARED -> EXCLUSIVE upgrade via pg_locks inspection (P0031).
--   * Guard triggers enforce RPC-only writes & P0029 across all cap-lowering paths.
-- ============================================================
CREATE OR REPLACE FUNCTION odyssey_check_pending_commitments_against_ceiling(
    p_new_ceiling INT
) RETURNS VOID
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_tz TEXT;
    v_now TIMESTAMP;
    v_year INT;
    v_month INT;
    v_rec RECORD;
    v_eff_cap INT;
    v_settled INT;
    v_reserved INT;
BEGIN
    v_tz := odyssey_get_system_timezone();
    v_now := timezone(v_tz, now());
    v_year := EXTRACT(YEAR FROM v_now)::INT;
    v_month := EXTRACT(MONTH FROM v_now)::INT;

    -- Lock MEMBER profiles that hold pending reservations in canonical UID order
    FOR v_rec IN
        SELECT p.uid
        FROM odyssey_user_profiles p
        WHERE p.role = 'MEMBER'
          AND EXISTS (
              SELECT 1 FROM odyssey_task_submissions s
              WHERE s.user_uid = p.uid
                AND s.status = 'PENDING'
                AND s.reserved_coins > 0
          )
        ORDER BY p.uid ASC
        FOR UPDATE OF p
    LOOP
        v_eff_cap := odyssey_get_effective_earning_cap_for_period(
            v_rec.uid, v_year, v_month, GREATEST(0, p_new_ceiling), NULL
        );
        v_settled := odyssey_earned_this_period_for_month(v_rec.uid, v_year, v_month);
        v_reserved := odyssey_reserved_this_period_for_month(v_rec.uid, v_year, v_month);

        IF (v_settled + v_reserved) > v_eff_cap THEN
            RAISE EXCEPTION 'Perubahan ceiling ditolak: komitmen member % (% settled + % reserved = %) melebihi effective cap baru (%)',
                v_rec.uid, v_settled, v_reserved, (v_settled + v_reserved), v_eff_cap
                USING ERRCODE = 'P0029';
        END IF;
    END LOOP;
END;
$$;
REVOKE ALL ON FUNCTION odyssey_check_pending_commitments_against_ceiling(INT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_check_pending_commitments_against_ceiling(INT) TO service_role;

-- Sanctioned RPC for Global Ceiling
CREATE OR REPLACE FUNCTION odyssey_admin_set_global_earning_cap_ceiling(
    p_admin_uid TEXT,
    p_new_ceiling INT
) RETURNS JSONB
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_admin RECORD;
    v_old_ceiling INT;
BEGIN
    IF p_admin_uid IS NULL OR trim(p_admin_uid) = '' THEN
        RAISE EXCEPTION 'admin_uid tidak boleh kosong' USING ERRCODE = 'P0005';
    END IF;
    IF p_new_ceiling IS NULL OR p_new_ceiling < 0 THEN
        RAISE EXCEPTION 'max_monthly_earning_cap_ceiling harus >= 0' USING ERRCODE = 'P0005';
    END IF;

    -- Forbid lock upgrade from SHARED to EXCLUSIVE
    IF EXISTS (
        SELECT 1 FROM pg_locks
        WHERE pid = pg_backend_pid()
          AND locktype = 'advisory'
          AND classid = 2026107
          AND objid = 1
          AND objsubid = 2
          AND mode = 'ShareLock'
          AND granted
    ) THEN
        RAISE EXCEPTION 'Dilarang upgrade lock SHARED ke EXCLUSIVE untuk global ceiling' USING ERRCODE = 'P0031';
    END IF;

    -- Re-validate active admin before acquiring lock
    SELECT * INTO v_admin FROM odyssey_user_profiles WHERE uid = p_admin_uid;
    IF NOT FOUND OR NOT COALESCE(v_admin.is_active, false) OR v_admin.role NOT IN ('ADMIN', 'GUIDE') THEN
        RAISE EXCEPTION 'Hanya admin keluarga aktif yang dapat mengubah ceiling global' USING ERRCODE = 'P0003';
    END IF;

    SET LOCAL lock_timeout = '5s';
    PERFORM pg_advisory_xact_lock(2026107, 1);

    v_old_ceiling := odyssey_get_global_earning_cap_ceiling();

    -- Validate all current-month commitments across members (including p_new_ceiling = 0)
    PERFORM odyssey_check_pending_commitments_against_ceiling(p_new_ceiling);

    PERFORM set_config('odyssey.ceiling_rpc_guard', '1', true);
    BEGIN
        INSERT INTO odyssey_system_config (key, value, updated_at)
        VALUES ('max_monthly_earning_cap_ceiling', p_new_ceiling::TEXT, timezone('utc'::text, now()))
        ON CONFLICT (key) DO UPDATE
        SET value = EXCLUDED.value,
            updated_at = EXCLUDED.updated_at;
    EXCEPTION WHEN OTHERS THEN
        PERFORM set_config('odyssey.ceiling_rpc_guard', '0', true);
        RAISE;
    END;
    PERFORM set_config('odyssey.ceiling_rpc_guard', '0', true);

    RETURN jsonb_build_object(
        'success', true,
        'old_ceiling', v_old_ceiling,
        'new_ceiling', p_new_ceiling
    );
END;
$$;
REVOKE ALL ON FUNCTION odyssey_admin_set_global_earning_cap_ceiling(TEXT, INT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_admin_set_global_earning_cap_ceiling(TEXT, INT) TO service_role;

-- Sanctioned RPC for System Timezone
CREATE OR REPLACE FUNCTION odyssey_admin_set_system_timezone(
    p_admin_uid TEXT,
    p_timezone TEXT
) RETURNS JSONB
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_admin RECORD;
    v_tz TEXT;
    v_old_tz TEXT;
BEGIN
    IF p_admin_uid IS NULL OR trim(p_admin_uid) = '' THEN
        RAISE EXCEPTION 'admin_uid tidak boleh kosong' USING ERRCODE = 'P0005';
    END IF;
    v_tz := trim(COALESCE(p_timezone, ''));
    IF v_tz = '' OR NOT EXISTS (SELECT 1 FROM pg_timezone_names WHERE name = v_tz) THEN
        RAISE EXCEPTION 'Timezone tidak valid: %', p_timezone USING ERRCODE = 'P0005';
    END IF;

    IF EXISTS (
        SELECT 1 FROM pg_locks
        WHERE pid = pg_backend_pid()
          AND locktype = 'advisory'
          AND classid = 2026107
          AND objid = 1
          AND objsubid = 2
          AND mode = 'ShareLock'
          AND granted
    ) THEN
        RAISE EXCEPTION 'Dilarang upgrade lock SHARED ke EXCLUSIVE untuk perubahan timezone' USING ERRCODE = 'P0031';
    END IF;

    SELECT * INTO v_admin FROM odyssey_user_profiles WHERE uid = p_admin_uid;
    IF NOT FOUND OR NOT COALESCE(v_admin.is_active, false) OR v_admin.role NOT IN ('ADMIN', 'GUIDE') THEN
        RAISE EXCEPTION 'Hanya admin keluarga aktif yang dapat mengubah timezone' USING ERRCODE = 'P0003';
    END IF;

    SET LOCAL lock_timeout = '5s';
    PERFORM pg_advisory_xact_lock(2026107, 1);

    v_old_tz := odyssey_get_system_timezone();

    PERFORM set_config('odyssey.tz_rpc_guard', '1', true);
    BEGIN
        INSERT INTO odyssey_system_config (key, value, updated_at)
        VALUES ('timezone', v_tz, timezone('utc'::text, now()))
        ON CONFLICT (key) DO UPDATE
        SET value = EXCLUDED.value,
            updated_at = EXCLUDED.updated_at;
    EXCEPTION WHEN OTHERS THEN
        PERFORM set_config('odyssey.tz_rpc_guard', '0', true);
        RAISE;
    END;
    PERFORM set_config('odyssey.tz_rpc_guard', '0', true);

    RETURN jsonb_build_object(
        'success', true,
        'old_timezone', v_old_tz,
        'new_timezone', v_tz
    );
END;
$$;
REVOKE ALL ON FUNCTION odyssey_admin_set_system_timezone(TEXT, TEXT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_admin_set_system_timezone(TEXT, TEXT) TO service_role;

-- Row-level Guard Trigger on odyssey_system_config (sensitive keys + idem:task_dup:* immutability)
CREATE OR REPLACE FUNCTION odyssey_guard_system_config_row()
RETURNS TRIGGER
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_old_key TEXT := CASE WHEN TG_OP IN ('UPDATE', 'DELETE') THEN OLD.key ELSE NULL END;
    v_new_key TEXT := CASE WHEN TG_OP IN ('INSERT', 'UPDATE') THEN NEW.key ELSE NULL END;
    v_parsed JSONB;
BEGIN
    -- 1. Receipt Immutability: idem:task_dup:* is write-once append-only
    IF TG_OP = 'UPDATE' AND (v_old_key LIKE 'idem:task_dup:%' OR v_new_key LIKE 'idem:task_dup:%') THEN
        RAISE EXCEPTION 'Receipt idempotensi (%) bersifat immutable; UPDATE dilarang', COALESCE(v_old_key, v_new_key)
            USING ERRCODE = 'P0012';
    END IF;
    IF TG_OP = 'DELETE' AND v_old_key LIKE 'idem:task_dup:%' THEN
        RAISE EXCEPTION 'Receipt idempotensi (%) bersifat immutable; DELETE dilarang', v_old_key
            USING ERRCODE = 'P0012';
    END IF;
    IF TG_OP = 'INSERT' AND v_new_key LIKE 'idem:task_dup:%' THEN
        BEGIN
            v_parsed := NEW.value::JSONB;
        EXCEPTION WHEN OTHERS THEN
            RAISE EXCEPTION 'Payload receipt idem:task_dup:* harus JSONB valid' USING ERRCODE = 'P0005';
        END;
        IF NOT (v_parsed ? 'fingerprint'
                AND v_parsed ? 'source_task_id'
                AND v_parsed ? 'created_count'
                AND v_parsed ? 'skipped_count'
                AND v_parsed ? 'items') THEN
            RAISE EXCEPTION 'Skema receipt idem:task_dup:* tidak lengkap' USING ERRCODE = 'P0005';
        END IF;
        RETURN NEW;
    END IF;

    -- 2. Sensitive Key Protection: max_monthly_earning_cap_ceiling
    IF v_old_key = 'max_monthly_earning_cap_ceiling' OR v_new_key = 'max_monthly_earning_cap_ceiling' THEN
        IF TG_OP = 'DELETE' THEN
            RAISE EXCEPTION 'Key max_monthly_earning_cap_ceiling tidak boleh dihapus langsung' USING ERRCODE = 'P0031';
        END IF;
        IF TG_OP = 'UPDATE' AND OLD.key IS DISTINCT FROM NEW.key THEN
            RAISE EXCEPTION 'Rename key max_monthly_earning_cap_ceiling dilarang' USING ERRCODE = 'P0031';
        END IF;
        IF current_setting('odyssey.ceiling_rpc_guard', true) IS DISTINCT FROM '1' THEN
            RAISE EXCEPTION 'Perubahan max_monthly_earning_cap_ceiling wajib melalui RPC odyssey_admin_set_global_earning_cap_ceiling'
                USING ERRCODE = 'P0031';
        END IF;
        IF NOT EXISTS (
            SELECT 1 FROM pg_locks
            WHERE pid = pg_backend_pid()
              AND locktype = 'advisory'
              AND classid = 2026107
              AND objid = 1
              AND objsubid = 2
              AND mode = 'ExclusiveLock'
              AND granted
        ) OR EXISTS (
            SELECT 1 FROM pg_locks
            WHERE pid = pg_backend_pid()
              AND locktype = 'advisory'
              AND classid = 2026107
              AND objid = 1
              AND objsubid = 2
              AND mode = 'ShareLock'
              AND granted
        ) THEN
            RAISE EXCEPTION 'Perubahan ceiling membutuhkan ExclusiveLock(2026107,1) murni tanpa ShareLock'
                USING ERRCODE = 'P0031';
        END IF;
        IF trim(COALESCE(NEW.value, '')) !~ '^[0-9]+$' THEN
            RAISE EXCEPTION 'Nilai max_monthly_earning_cap_ceiling harus bilangan bulat >= 0' USING ERRCODE = 'P0005';
        END IF;
        PERFORM odyssey_check_pending_commitments_against_ceiling(LEAST(trim(NEW.value)::BIGINT, 2147483647)::INT);
        RETURN NEW;
    END IF;

    -- 3. Sensitive Key Protection: timezone
    IF v_old_key = 'timezone' OR v_new_key = 'timezone' THEN
        IF TG_OP = 'DELETE' THEN
            RAISE EXCEPTION 'Key timezone tidak boleh dihapus langsung' USING ERRCODE = 'P0031';
        END IF;
        IF TG_OP = 'UPDATE' AND OLD.key IS DISTINCT FROM NEW.key THEN
            RAISE EXCEPTION 'Rename key timezone dilarang' USING ERRCODE = 'P0031';
        END IF;
        IF current_setting('odyssey.tz_rpc_guard', true) IS DISTINCT FROM '1' THEN
            RAISE EXCEPTION 'Perubahan timezone wajib melalui RPC odyssey_admin_set_system_timezone'
                USING ERRCODE = 'P0031';
        END IF;
        IF NOT EXISTS (
            SELECT 1 FROM pg_locks
            WHERE pid = pg_backend_pid()
              AND locktype = 'advisory'
              AND classid = 2026107
              AND objid = 1
              AND objsubid = 2
              AND mode = 'ExclusiveLock'
              AND granted
        ) OR EXISTS (
            SELECT 1 FROM pg_locks
            WHERE pid = pg_backend_pid()
              AND locktype = 'advisory'
              AND classid = 2026107
              AND objid = 1
              AND objsubid = 2
              AND mode = 'ShareLock'
              AND granted
        ) THEN
            RAISE EXCEPTION 'Perubahan timezone membutuhkan ExclusiveLock(2026107,1) murni tanpa ShareLock'
                USING ERRCODE = 'P0031';
        END IF;
        IF NOT EXISTS (SELECT 1 FROM pg_timezone_names WHERE name = trim(COALESCE(NEW.value, ''))) THEN
            RAISE EXCEPTION 'Timezone tidak valid: %', NEW.value USING ERRCODE = 'P0005';
        END IF;
        RETURN NEW;
    END IF;

    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$;

CREATE OR REPLACE FUNCTION odyssey_block_system_config_truncate()
RETURNS TRIGGER
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
BEGIN
    RAISE EXCEPTION 'TRUNCATE pada odyssey_system_config dilarang untuk melindungi receipt & konfigurasi sensitif'
        USING ERRCODE = 'P0012';
END;
$$;

DROP TRIGGER IF EXISTS trg_guard_system_config_row ON odyssey_system_config;
CREATE TRIGGER trg_guard_system_config_row
BEFORE INSERT OR UPDATE OR DELETE ON odyssey_system_config
FOR EACH ROW EXECUTE FUNCTION odyssey_guard_system_config_row();

DROP TRIGGER IF EXISTS trg_block_system_config_truncate ON odyssey_system_config;
CREATE TRIGGER trg_block_system_config_truncate
BEFORE TRUNCATE ON odyssey_system_config
FOR EACH STATEMENT EXECUTE FUNCTION odyssey_block_system_config_truncate();

-- Advisory lock + P0029 triggers for role updates & monthly adjustments
CREATE OR REPLACE FUNCTION odyssey_acquire_shared_cap_lock_stmt()
RETURNS TRIGGER
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
BEGIN
    PERFORM pg_advisory_xact_lock_shared(2026107, 1);
    RETURN NULL;
END;
$$;

CREATE OR REPLACE FUNCTION odyssey_guard_profile_role_change()
RETURNS TRIGGER
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_reserved INT;
BEGIN
    IF OLD.role = 'MEMBER' AND NEW.role IS DISTINCT FROM 'MEMBER' THEN
        v_reserved := odyssey_reserved_this_period(OLD.uid);
        IF v_reserved > 0 THEN
            RAISE EXCEPTION 'Tidak dapat mengubah role member % karena masih memiliki reservasi pending sebesar % koin bulan ini',
                OLD.uid, v_reserved
                USING ERRCODE = 'P0029';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_profiles_role_shared_lock ON odyssey_user_profiles;
CREATE TRIGGER trg_profiles_role_shared_lock
BEFORE UPDATE OF role ON odyssey_user_profiles
FOR EACH STATEMENT EXECUTE FUNCTION odyssey_acquire_shared_cap_lock_stmt();

DROP TRIGGER IF EXISTS trg_profiles_role_p0029_guard ON odyssey_user_profiles;
CREATE TRIGGER trg_profiles_role_p0029_guard
BEFORE UPDATE OF role ON odyssey_user_profiles
FOR EACH ROW EXECUTE FUNCTION odyssey_guard_profile_role_change();

CREATE OR REPLACE FUNCTION odyssey_guard_adjustment_p0029()
RETURNS TRIGGER
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_tz TEXT;
    v_now TIMESTAMP;
    v_cur_year INT;
    v_cur_month INT;
    v_new_eff_cap INT;
    v_settled INT;
    v_reserved INT;
BEGIN
    v_tz := odyssey_get_system_timezone();
    v_now := timezone(v_tz, now());
    v_cur_year := EXTRACT(YEAR FROM v_now)::INT;
    v_cur_month := EXTRACT(MONTH FROM v_now)::INT;

    IF NEW.period_year = v_cur_year AND NEW.period_month = v_cur_month THEN
        PERFORM 1 FROM odyssey_user_profiles WHERE uid = NEW.user_uid FOR UPDATE;
        v_new_eff_cap := odyssey_get_effective_earning_cap_for_period(
            NEW.user_uid, v_cur_year, v_cur_month, NULL, COALESCE(NEW.deduction_amount, 0)
        );
        v_settled := odyssey_earned_this_period_for_month(NEW.user_uid, v_cur_year, v_cur_month);
        v_reserved := odyssey_reserved_this_period_for_month(NEW.user_uid, v_cur_year, v_cur_month);

        IF (v_settled + v_reserved) > v_new_eff_cap THEN
            RAISE EXCEPTION 'Adjustment ditolak: total komitmen (% settled + % reserved = %) melebihi effective cap baru (%)',
                v_settled, v_reserved, (v_settled + v_reserved), v_new_eff_cap
                USING ERRCODE = 'P0029';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_adjustments_shared_lock ON odyssey_member_monthly_adjustments;
CREATE TRIGGER trg_adjustments_shared_lock
BEFORE INSERT OR UPDATE ON odyssey_member_monthly_adjustments
FOR EACH STATEMENT EXECUTE FUNCTION odyssey_acquire_shared_cap_lock_stmt();

DROP TRIGGER IF EXISTS trg_adjustments_p0029_guard ON odyssey_member_monthly_adjustments;
CREATE TRIGGER trg_adjustments_p0029_guard
BEFORE INSERT OR UPDATE ON odyssey_member_monthly_adjustments
FOR EACH ROW EXECUTE FUNCTION odyssey_guard_adjustment_p0029();

-- Direct-write P0029 guard on odyssey_member_monthly_targets for current calendar month
CREATE OR REPLACE FUNCTION odyssey_guard_monthly_target_p0029()
RETURNS TRIGGER
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_tz TEXT;
    v_now TIMESTAMP;
    v_cur_year INT;
    v_cur_month INT;
    v_cur_start DATE;
    v_role TEXT;
    v_ceiling INT;
    v_deduction INT := 0;
    v_new_eff_cap INT := 0;
    v_settled INT;
    v_reserved INT;
BEGIN
    IF NEW.income_status IS NULL THEN
        RETURN NEW;
    END IF;

    v_tz := odyssey_get_system_timezone();
    v_now := timezone(v_tz, now());
    v_cur_year := EXTRACT(YEAR FROM v_now)::INT;
    v_cur_month := EXTRACT(MONTH FROM v_now)::INT;
    v_cur_start := make_date(v_cur_year, v_cur_month, 1);

    IF NEW.period_start = v_cur_start THEN
        SELECT role INTO v_role FROM odyssey_user_profiles WHERE uid = NEW.user_uid FOR UPDATE;
        IF FOUND AND v_role = 'MEMBER' THEN
            IF NEW.income_status = 'CONFIGURED' AND COALESCE(NEW.monthly_earning_cap, 0) > 0 THEN
                v_ceiling := odyssey_get_global_earning_cap_ceiling();
                SELECT COALESCE(deduction_amount, 0) INTO v_deduction
                FROM odyssey_member_monthly_adjustments
                WHERE user_uid = NEW.user_uid
                  AND period_year = v_cur_year
                  AND period_month = v_cur_month;
                v_new_eff_cap := GREATEST(0, LEAST(NEW.monthly_earning_cap, v_ceiling) - COALESCE(v_deduction, 0));
            ELSE
                v_new_eff_cap := 0;
            END IF;

            v_settled := odyssey_earned_this_period_for_month(NEW.user_uid, v_cur_year, v_cur_month);
            v_reserved := odyssey_reserved_this_period_for_month(NEW.user_uid, v_cur_year, v_cur_month);

            IF (v_settled + v_reserved) > v_new_eff_cap THEN
                RAISE EXCEPTION 'Perubahan target bulanan ditolak: total komitmen (% settled + % reserved = %) melebihi effective cap baru (%)',
                    v_settled, v_reserved, (v_settled + v_reserved), v_new_eff_cap
                    USING ERRCODE = 'P0029';
            END IF;
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_monthly_targets_shared_lock ON odyssey_member_monthly_targets;
CREATE TRIGGER trg_monthly_targets_shared_lock
BEFORE INSERT OR UPDATE ON odyssey_member_monthly_targets
FOR EACH STATEMENT EXECUTE FUNCTION odyssey_acquire_shared_cap_lock_stmt();

DROP TRIGGER IF EXISTS trg_monthly_targets_p0029_guard ON odyssey_member_monthly_targets;
CREATE TRIGGER trg_monthly_targets_p0029_guard
BEFORE INSERT OR UPDATE ON odyssey_member_monthly_targets
FOR EACH ROW EXECUTE FUNCTION odyssey_guard_monthly_target_p0029();

-- ============================================================
-- PART 5: Per-User Monthly Income Config RPC + Legacy 5-Arg Wrapper
-- ============================================================
CREATE OR REPLACE FUNCTION odyssey_admin_set_member_monthly_income_config(
    p_target_uid TEXT,
    p_admin_uid TEXT,
    p_period_year INT,
    p_period_month INT,
    p_income_status TEXT DEFAULT NULL,
    p_monthly_cap INT DEFAULT NULL,
    p_reason TEXT DEFAULT NULL
) RETURNS JSONB
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_tz TEXT;
    v_now TIMESTAMP;
    v_cur_year INT;
    v_cur_month INT;
    v_cur_start DATE;
    v_next_start DATE;
    v_target_start DATE;
    v_target_end DATE;
    v_admin RECORD;
    v_member RECORD;
    v_existing_row RECORD;
    v_has_explicit BOOLEAN := false;
    v_carry_row RECORD;
    v_has_carry BOOLEAN := false;
    v_old_status odyssey_income_status;
    v_old_cap INT;
    v_new_status odyssey_income_status;
    v_requested_cap INT;
    v_new_cap INT;
    v_ceiling INT;
    v_deduction INT := 0;
    v_new_eff_cap INT;
    v_settled INT;
    v_reserved INT;
    v_status_str TEXT;
    v_changed BOOLEAN := false;
    v_audit_id UUID;
    v_final_reason TEXT;
    v_period_label TEXT;
BEGIN
    -- Acquire SHARED cap lock FIRST before any row lock
    PERFORM pg_advisory_xact_lock_shared(2026107, 1);

    IF p_target_uid IS NULL OR trim(p_target_uid) = '' THEN
        RAISE EXCEPTION 'target_uid tidak boleh kosong' USING ERRCODE = 'P0005';
    END IF;
    IF p_admin_uid IS NULL OR trim(p_admin_uid) = '' THEN
        RAISE EXCEPTION 'admin_uid tidak boleh kosong' USING ERRCODE = 'P0005';
    END IF;
    IF p_period_year IS NULL OR p_period_year < 2024 OR p_period_year > 2100
       OR p_period_month IS NULL OR p_period_month < 1 OR p_period_month > 12 THEN
        RAISE EXCEPTION 'Periode tahun/bulan tidak valid' USING ERRCODE = 'P0005';
    END IF;

    v_tz := odyssey_get_system_timezone();
    v_now := timezone(v_tz, now());
    v_cur_year := EXTRACT(YEAR FROM v_now)::INT;
    v_cur_month := EXTRACT(MONTH FROM v_now)::INT;
    v_cur_start := make_date(v_cur_year, v_cur_month, 1);
    v_next_start := (v_cur_start + interval '1 month')::DATE;
    v_target_start := make_date(p_period_year, p_period_month, 1);
    v_target_end := (v_target_start + interval '1 month')::DATE;

    IF v_target_start != v_cur_start AND v_target_start != v_next_start THEN
        RAISE EXCEPTION 'Konfigurasi bulanan hanya dapat diatur untuk bulan berjalan (%) atau bulan berikutnya (%)',
            to_char(v_cur_start, 'YYYY-MM'), to_char(v_next_start, 'YYYY-MM')
            USING ERRCODE = 'P0005';
    END IF;

    -- Re-validate active admin role & tenant
    SELECT * INTO v_admin FROM odyssey_user_profiles WHERE uid = p_admin_uid;
    IF NOT FOUND OR NOT COALESCE(v_admin.is_active, false) OR v_admin.role NOT IN ('ADMIN', 'GUIDE') THEN
        RAISE EXCEPTION 'Hanya admin keluarga aktif yang dapat mengubah konfigurasi budget' USING ERRCODE = 'P0003';
    END IF;

    -- Lock target member profile FOR UPDATE
    SELECT * INTO v_member FROM odyssey_user_profiles WHERE uid = p_target_uid FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Anggota tidak ditemukan' USING ERRCODE = 'P0007';
    END IF;
    IF v_member.role != 'MEMBER' THEN
        RAISE EXCEPTION 'Target bukan merupakan MEMBER' USING ERRCODE = 'P0005';
    END IF;
    IF v_admin.family_id IS NULL OR v_member.family_id IS NULL OR v_admin.family_id != v_member.family_id THEN
        RAISE EXCEPTION 'Akses ditolak: Target bukan milik anggota keluarga Anda' USING ERRCODE = 'P0003';
    END IF;

    -- Inspect existing explicit row for target period, plus carry-forward source
    SELECT * INTO v_existing_row
    FROM odyssey_member_monthly_targets
    WHERE user_uid = p_target_uid AND period_start = v_target_start
    FOR UPDATE;
    v_has_explicit := FOUND AND v_existing_row.income_status IS NOT NULL;

    SELECT * INTO v_carry_row
    FROM odyssey_member_monthly_targets
    WHERE user_uid = p_target_uid
      AND period_start <= v_target_start
      AND income_status IS NOT NULL
    ORDER BY period_start DESC
    LIMIT 1;
    v_has_carry := FOUND;

    IF v_has_explicit THEN
        v_old_status := v_existing_row.income_status;
        v_old_cap := v_existing_row.monthly_earning_cap;
    ELSIF v_has_carry THEN
        v_old_status := v_carry_row.income_status;
        v_old_cap := v_carry_row.monthly_earning_cap;
    ELSE
        v_old_status := COALESCE(v_member.income_status, 'NOT_CONFIGURED'::odyssey_income_status);
        v_old_cap := v_member.monthly_earning_cap;
    END IF;

    IF p_income_status IS NOT NULL AND trim(p_income_status) != '' THEN
        v_status_str := upper(trim(p_income_status));
        IF v_status_str NOT IN ('NOT_CONFIGURED', 'CONFIGURED', 'DISABLED') THEN
            RAISE EXCEPTION 'income_status tidak valid (NOT_CONFIGURED|CONFIGURED|DISABLED)' USING ERRCODE = 'P0005';
        END IF;
        v_new_status := v_status_str::odyssey_income_status;
    ELSE
        v_new_status := v_old_status;
    END IF;

    IF v_new_status = 'CONFIGURED' THEN
        v_requested_cap := COALESCE(p_monthly_cap, v_old_cap);
        IF v_requested_cap IS NULL OR v_requested_cap <= 0 THEN
            RAISE EXCEPTION 'monthly_earning_cap harus lebih besar dari 0 untuk status CONFIGURED' USING ERRCODE = 'P0005';
        END IF;

        v_ceiling := odyssey_get_global_earning_cap_ceiling();
        IF v_requested_cap > v_ceiling THEN
            RAISE EXCEPTION 'monthly_earning_cap (% koin) melebihi ceiling global (% koin)',
                v_requested_cap, v_ceiling
                USING ERRCODE = 'P0005';
        END IF;
        v_new_cap := v_requested_cap;
    ELSE
        v_new_cap := 0;
    END IF;

    -- Confirming a CARRIED_FORWARD value is NOT a no-op: writes explicit row + audit
    v_changed := (NOT v_has_explicit)
                 OR (v_new_status != v_old_status)
                 OR (v_old_cap IS DISTINCT FROM v_new_cap);

    IF NOT v_changed THEN
        RETURN jsonb_build_object(
            'success', true,
            'changed', false,
            'target_uid', p_target_uid,
            'period_year', p_period_year,
            'period_month', p_period_month,
            'income_status', v_old_status,
            'monthly_earning_cap', v_old_cap,
            'cap_confirmed_for_period', true,
            'audit_id', NULL
        );
    END IF;

    -- Guard current-month commitments (P0029) before committing reduction
    IF v_target_start = v_cur_start THEN
        IF v_new_status != 'CONFIGURED' THEN
            v_new_eff_cap := 0;
        ELSE
            SELECT COALESCE(deduction_amount, 0) INTO v_deduction
            FROM odyssey_member_monthly_adjustments
            WHERE user_uid = p_target_uid
              AND period_year = p_period_year
              AND period_month = p_period_month;

            v_new_eff_cap := GREATEST(0, LEAST(v_new_cap, v_ceiling) - COALESCE(v_deduction, 0));
        END IF;

        v_settled := odyssey_earned_this_period_for_month(p_target_uid, v_cur_year, v_cur_month);
        v_reserved := odyssey_reserved_this_period_for_month(p_target_uid, v_cur_year, v_cur_month);

        IF (v_settled + v_reserved) > v_new_eff_cap THEN
            RAISE EXCEPTION 'Tidak dapat menurunkan budget: komitmen bulan berjalan (% settled + % reserved = %) melebihi effective cap baru (%)',
                v_settled, v_reserved, (v_settled + v_reserved), v_new_eff_cap
                USING ERRCODE = 'P0029';
        END IF;
    END IF;

    -- Upsert explicit monthly config row (preserving existing target column if set)
    INSERT INTO odyssey_member_monthly_targets (
        user_uid, period_start, period_end, target, monthly_earning_cap, income_status, assigned_by, created_at, updated_at
    ) VALUES (
        p_target_uid,
        v_target_start,
        v_target_end,
        CASE WHEN v_member.monthly_coin_target BETWEEN 1 AND 10000 THEN v_member.monthly_coin_target ELSE NULL END,
        v_new_cap,
        v_new_status,
        p_admin_uid,
        timezone('utc'::text, now()),
        timezone('utc'::text, now())
    )
    ON CONFLICT (user_uid, period_start) DO UPDATE
    SET period_end = EXCLUDED.period_end,
        monthly_earning_cap = EXCLUDED.monthly_earning_cap,
        income_status = EXCLUDED.income_status,
        assigned_by = EXCLUDED.assigned_by,
        updated_at = timezone('utc'::text, now());

    -- Sync profile projection when editing current calendar month
    IF v_target_start = v_cur_start THEN
        UPDATE odyssey_user_profiles
        SET income_status = v_new_status,
            monthly_earning_cap = v_new_cap,
            updated_at = timezone('utc'::text, now())
        WHERE uid = p_target_uid;
    END IF;

    v_period_label := to_char(v_target_start, 'YYYY-MM');
    v_final_reason := '[' || v_period_label || '] ' ||
        COALESCE(NULLIF(trim(p_reason), ''), 'Perubahan konfigurasi budget bulanan oleh admin');

    INSERT INTO odyssey_cap_audit_logs (
        user_uid, changed_by, old_income_status, new_income_status, old_cap, new_cap, reason, created_at
    ) VALUES (
        p_target_uid, p_admin_uid, v_old_status, v_new_status, v_old_cap, v_new_cap, v_final_reason, timezone('utc'::text, now())
    ) RETURNING id INTO v_audit_id;

    RETURN jsonb_build_object(
        'success', true,
        'changed', true,
        'target_uid', p_target_uid,
        'period_year', p_period_year,
        'period_month', p_period_month,
        'old_income_status', v_old_status,
        'new_income_status', v_new_status,
        'old_cap', v_old_cap,
        'new_cap', v_new_cap,
        'cap_confirmed_for_period', true,
        'audit_id', v_audit_id
    );
END;
$$;
REVOKE ALL ON FUNCTION odyssey_admin_set_member_monthly_income_config(TEXT, TEXT, INT, INT, TEXT, INT, TEXT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_admin_set_member_monthly_income_config(TEXT, TEXT, INT, INT, TEXT, INT, TEXT) TO service_role;

-- Thin backward-compatible 5-arg wrapper delegating to 7-arg monthly RPC for current month
CREATE OR REPLACE FUNCTION odyssey_admin_update_member_income_config(
    p_target_uid TEXT,
    p_admin_uid TEXT,
    p_income_status TEXT DEFAULT NULL,
    p_monthly_cap INT DEFAULT NULL,
    p_reason TEXT DEFAULT NULL
) RETURNS JSONB
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_tz TEXT;
    v_now TIMESTAMP;
BEGIN
    v_tz := odyssey_get_system_timezone();
    v_now := timezone(v_tz, now());
    RETURN odyssey_admin_set_member_monthly_income_config(
        p_target_uid,
        p_admin_uid,
        EXTRACT(YEAR FROM v_now)::INT,
        EXTRACT(MONTH FROM v_now)::INT,
        p_income_status,
        p_monthly_cap,
        p_reason
    );
END;
$$;
REVOKE ALL ON FUNCTION odyssey_admin_update_member_income_config(TEXT, TEXT, TEXT, INT, TEXT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_admin_update_member_income_config(TEXT, TEXT, TEXT, INT, TEXT) TO service_role;

-- ============================================================
-- PART 6: Hardened Atomic Reward RPCs (Migration 107 + 109/110 + v3.4)
--   * SHARED(2026107, 1) FIRST -> profiles FOR UPDATE -> submissions FOR UPDATE
--   * Dynamic system timezone via odyssey_get_system_timezone()
--   * Same-month active_date, join-date, and target_scope='USER' backend guards
--   * Verify defense-in-depth cap - settled - other_reserved check (P0016, fail-closed)
--   * Preserves all wallet_balance_cap & wallet_headroom logic from 109/110
-- ============================================================
CREATE OR REPLACE FUNCTION odyssey_submit_manual_task(
    p_task_id BIGINT,
    p_user_uid TEXT,
    p_payload JSONB
) RETURNS JSONB
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_tz TEXT;
    v_now_local TIMESTAMP;
    v_today_local DATE;
    v_month_start DATE;
    v_join_date DATE;
    v_task RECORD;
    v_profile RECORD;
    v_submission RECORD;
    v_submission_id BIGINT;
    v_min_chars INT;
    v_max_chars INT;
    v_text_len INT;
    v_text_content TEXT;
    v_cap INT;
    v_available INT;
    v_wallet_cap INT;
    v_wallet_headroom INT;
    v_reward_req INT;
    v_reserve_amount INT := 0;
    v_cur_year INT;
    v_cur_month INT;
    v_res_year INT := NULL;
    v_res_month INT := NULL;
    v_next_version INT := 1;
BEGIN
    -- 0. Acquire SHARED cap lock FIRST before any row lock
    PERFORM pg_advisory_xact_lock_shared(2026107, 1);

    v_tz := odyssey_get_system_timezone();
    v_now_local := timezone(v_tz, now());
    v_today_local := v_now_local::DATE;
    v_month_start := date_trunc('month', v_now_local)::DATE;

    -- 1. Canonical Root Lock: Lock user profile first
    SELECT * INTO v_profile FROM odyssey_user_profiles WHERE uid = p_user_uid FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'User profile tidak ditemukan' USING ERRCODE = 'P0007';
    END IF;
    IF NOT v_profile.is_active THEN
        RAISE EXCEPTION 'Akun Anda diblokir, tidak dapat mengumpulkan tugas' USING ERRCODE = 'P0021';
    END IF;

    -- 2. Verify Task existence, family isolation, scope, and same-month window
    SELECT * INTO v_task FROM odyssey_tasks WHERE id = p_task_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Task tidak ditemukan' USING ERRCODE = 'P0002';
    END IF;
    IF NOT v_task.is_active THEN
        RAISE EXCEPTION 'Task sedang tidak aktif' USING ERRCODE = 'P0001';
    END IF;
    IF v_task.family_id IS NOT NULL AND v_profile.family_id IS NOT NULL AND v_task.family_id != v_profile.family_id THEN
        RAISE EXCEPTION 'Akses ditolak: Task bukan milik keluarga Anda' USING ERRCODE = 'P0003';
    END IF;
    IF upper(COALESCE(v_task.target_scope, '')) = 'USER' AND v_task.target_user_uid IS DISTINCT FROM p_user_uid THEN
        RAISE EXCEPTION 'Akses ditolak: Task ditujukan untuk user lain' USING ERRCODE = 'P0003';
    END IF;
    IF v_task.active_date IS NOT NULL THEN
        IF v_task.active_date < v_month_start OR v_task.active_date > v_today_local THEN
            RAISE EXCEPTION 'Task di luar periode bulan berjalan (% s/d %)', v_month_start, v_today_local USING ERRCODE = 'P0015';
        END IF;
        IF v_profile.created_at IS NOT NULL THEN
            v_join_date := timezone(v_tz, v_profile.created_at)::DATE;
            IF v_task.active_date < v_join_date THEN
                RAISE EXCEPTION 'Task sebelum tanggal bergabung member tidak dapat dikerjakan' USING ERRCODE = 'P0015';
            END IF;
        END IF;
    END IF;

    -- 3. Lock submission row second
    SELECT * INTO v_submission
    FROM odyssey_task_submissions
    WHERE task_id = p_task_id AND user_uid = p_user_uid
    FOR UPDATE;

    -- Invariant: Resubmission of already approved task is strictly forbidden
    IF v_submission.id IS NOT NULL AND v_submission.status = 'APPROVED' THEN
        RAISE EXCEPTION 'Tugas ini sudah disetujui sebelumnya' USING ERRCODE = 'P0004';
    END IF;

    -- Invariant (P0): PENDING Retry Strict No-Op Guard
    IF v_submission.id IS NOT NULL AND v_submission.status = 'PENDING' THEN
        RETURN jsonb_build_object(
            'success', true,
            'submission_id', v_submission.id,
            'status', 'PENDING',
            'reserved_coins', v_submission.reserved_coins,
            'cap_reached', (v_submission.reserved_coins = 0),
            'wallet_cap_reached', (v_profile.wallet_balance_cap IS NOT NULL AND odyssey_get_wallet_headroom(p_user_uid) = 0)
        );
    END IF;

    -- 4. Essay validation (TEXT_RESPONSE or VIDEO with essay prompt)
    IF v_task.task_type = 'TEXT_RESPONSE'
       OR (v_task.task_type = 'VIDEO' AND trim(COALESCE(v_task.config->>'prompt', '')) <> '')
    THEN
        v_text_content := trim(COALESCE(p_payload->>'text', ''));
        v_text_len := length(v_text_content);
        v_min_chars := COALESCE((v_task.config->>'minimum_characters')::INT, 1);
        v_max_chars := COALESCE((v_task.config->>'maximum_characters')::INT, 5000);
        IF v_text_len < v_min_chars THEN
            RAISE EXCEPTION 'Panjang teks minimal % karakter (saat ini: %)', v_min_chars, v_text_len USING ERRCODE = 'P0008';
        END IF;
        IF v_text_len > v_max_chars THEN
            RAISE EXCEPTION 'Panjang teks maksimal % karakter', v_max_chars USING ERRCODE = 'P0008';
        END IF;
    END IF;

    -- 5. Calculate Review Cycle Version
    IF v_submission.id IS NOT NULL AND v_submission.status = 'REJECTED' THEN
        v_next_version := COALESCE(v_submission.submission_version, 1) + 1;
    ELSE
        v_next_version := 1;
    END IF;

    -- 6. Current accounting period, Monthly Allowance, and Wallet Headroom
    v_cur_year := EXTRACT(YEAR FROM v_now_local)::INT;
    v_cur_month := EXTRACT(MONTH FROM v_now_local)::INT;
    v_cap := odyssey_get_effective_earning_cap(p_user_uid);
    v_available := odyssey_get_available_allowance(p_user_uid);
    v_wallet_cap := odyssey_get_wallet_balance_cap(p_user_uid);
    v_wallet_headroom := odyssey_get_wallet_headroom(p_user_uid);
    v_reward_req := COALESCE(v_task.reward_coins, 0);

    -- All-or-nothing reservation policy preserved for manual tasks
    IF v_available >= v_reward_req
       AND (v_wallet_headroom IS NULL OR v_wallet_headroom >= v_reward_req)
    THEN
        v_reserve_amount := v_reward_req;
        v_res_year := v_cur_year;
        v_res_month := v_cur_month;
    ELSE
        v_reserve_amount := 0;
        v_res_year := NULL;
        v_res_month := NULL;
    END IF;

    -- 7. Upsert Submission with locked reservation, period identity, and review version
    INSERT INTO odyssey_task_submissions (
        task_id, user_uid, submission_type, status, payload, created_at, admin_notes,
        reserved_coins, reserved_period_year, reserved_period_month, submission_version
    ) VALUES (
        p_task_id, p_user_uid, 'MANUAL_VERIFY', 'PENDING', p_payload, timezone('utc'::text, now()), NULL,
        v_reserve_amount, v_res_year, v_res_month, v_next_version
    )
    ON CONFLICT (task_id, user_uid) DO UPDATE SET
        payload = p_payload,
        status = 'PENDING',
        created_at = timezone('utc'::text, now()),
        admin_notes = NULL,
        reserved_coins = v_reserve_amount,
        reserved_period_year = v_res_year,
        reserved_period_month = v_res_month,
        submission_version = v_next_version
    RETURNING id INTO v_submission_id;

    RETURN jsonb_build_object(
        'success', true,
        'submission_id', v_submission_id,
        'status', 'PENDING',
        'reserved_coins', v_reserve_amount,
        'cap_reached', (v_cap <= 0 OR v_available = 0),
        'wallet_cap_reached', (v_wallet_cap IS NOT NULL AND v_wallet_headroom = 0),
        'wallet_headroom', odyssey_get_wallet_headroom(p_user_uid)
    );
END;
$$;
REVOKE ALL ON FUNCTION odyssey_submit_manual_task(BIGINT, TEXT, JSONB) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_submit_manual_task(BIGINT, TEXT, JSONB) TO service_role;

CREATE OR REPLACE FUNCTION odyssey_submit_auto_task(
    p_task_id BIGINT,
    p_user_uid TEXT,
    p_answers JSONB
) RETURNS JSONB
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_tz TEXT;
    v_now_local TIMESTAMP;
    v_today_local DATE;
    v_month_start DATE;
    v_join_date DATE;
    v_task RECORD;
    v_profile RECORD;
    v_reward_xp INT;
    v_submission_id BIGINT;
    v_new_coins INT;
    v_new_xp INT;
    v_questions JSONB;
    v_q JSONB;
    v_q_id TEXT;
    v_correct TEXT;
    v_user_ans TEXT;
    v_new_streak INT;
    v_game_target INT;
    v_game_score INT;
    v_cap INT;
    v_available INT;
    v_wallet_cap INT;
    v_wallet_headroom INT;
    v_effective_limit INT;
    v_actual INT;
    v_q_idx INT;
    v_wrong INT[];
    v_cur_year INT;
    v_cur_month INT;
BEGIN
    -- 0. Acquire SHARED cap lock FIRST before any row lock
    PERFORM pg_advisory_xact_lock_shared(2026107, 1);

    v_tz := odyssey_get_system_timezone();
    v_now_local := timezone(v_tz, now());
    v_today_local := v_now_local::DATE;
    v_month_start := date_trunc('month', v_now_local)::DATE;

    -- 1. Canonical Root Lock: Lock user profile first
    SELECT * INTO v_profile FROM odyssey_user_profiles WHERE uid = p_user_uid FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'User profile tidak ditemukan' USING ERRCODE = 'P0007';
    END IF;
    IF NOT v_profile.is_active THEN
        RAISE EXCEPTION 'Akun Anda diblokir, tidak dapat mengumpulkan tugas' USING ERRCODE = 'P0021';
    END IF;

    -- 2. Verify Task existence, family isolation, scope, and same-month window
    SELECT * INTO v_task FROM odyssey_tasks WHERE id = p_task_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Task tidak ditemukan' USING ERRCODE = 'P0002';
    END IF;
    IF NOT v_task.is_active THEN
        RAISE EXCEPTION 'Task sedang tidak aktif' USING ERRCODE = 'P0001';
    END IF;
    IF v_task.family_id IS NOT NULL AND v_profile.family_id IS NOT NULL AND v_task.family_id != v_profile.family_id THEN
        RAISE EXCEPTION 'Akses ditolak: Task bukan milik keluarga Anda' USING ERRCODE = 'P0003';
    END IF;
    IF upper(COALESCE(v_task.target_scope, '')) = 'USER' AND v_task.target_user_uid IS DISTINCT FROM p_user_uid THEN
        RAISE EXCEPTION 'Akses ditolak: Task ditujukan untuk user lain' USING ERRCODE = 'P0003';
    END IF;
    IF v_task.active_date IS NOT NULL THEN
        IF v_task.active_date < v_month_start OR v_task.active_date > v_today_local THEN
            RAISE EXCEPTION 'Task di luar periode bulan berjalan (% s/d %)', v_month_start, v_today_local USING ERRCODE = 'P0015';
        END IF;
        IF v_profile.created_at IS NOT NULL THEN
            v_join_date := timezone(v_tz, v_profile.created_at)::DATE;
            IF v_task.active_date < v_join_date THEN
                RAISE EXCEPTION 'Task sebelum tanggal bergabung member tidak dapat dikerjakan' USING ERRCODE = 'P0015';
            END IF;
        END IF;
    END IF;
    IF EXISTS (
        SELECT 1 FROM odyssey_task_submissions
        WHERE task_id = p_task_id AND user_uid = p_user_uid AND status = 'APPROVED'
    ) THEN
        RAISE EXCEPTION 'Tugas ini sudah diselesaikan dan reward sudah diterima' USING ERRCODE = 'P0004';
    END IF;

    -- 3. Validate quiz questions if present
    v_questions := COALESCE(v_task.config->'questions', v_task.questions, '[]'::jsonb);
    IF jsonb_array_length(v_questions) > 0 THEN
        v_q_idx := 0;
        v_wrong := '{}'::INT[];
        FOR v_q IN SELECT * FROM jsonb_array_elements(v_questions) LOOP
            v_q_idx := v_q_idx + 1;
            v_q_id := v_q->>'id';
            v_correct := trim(COALESCE(v_q->>'correct_answer', ''));
            IF v_correct = '' THEN
                RAISE EXCEPTION 'Soal kuis tidak memiliki kunci jawaban' USING ERRCODE = 'P0009';
            END IF;
            v_user_ans := trim(COALESCE(p_answers->>v_q_id, ''));
            IF v_user_ans = '' OR (
                lower(v_user_ans) != lower(v_correct)
                AND lower(v_user_ans) NOT LIKE lower(v_correct) || '.%'
                AND lower(v_user_ans) NOT LIKE lower(v_correct) || ')%'
                AND lower(v_correct) NOT LIKE lower(v_user_ans) || '.%'
                AND lower(v_correct) NOT LIKE lower(v_user_ans) || ')%'
            ) THEN
                v_wrong := v_wrong || v_q_idx;
            END IF;
        END LOOP;
        IF array_length(v_wrong, 1) > 0 THEN
            RAISE EXCEPTION 'Jawaban kuis belum tepat pada soal nomor %, silakan periksa kembali', array_to_string(v_wrong, ', ') USING ERRCODE = 'P0008';
        END IF;
    END IF;

    -- 4. Validate Mini Game score if present
    IF v_task.task_type = 'MINI_GAME' THEN
        v_game_target := COALESCE((v_task.config->>'target_score')::INT, 0);
        v_game_score := COALESCE((p_answers->>'score')::INT, 0);
        IF v_game_score < 0 OR v_game_score > 1000000 THEN
            RAISE EXCEPTION 'Skor permainan tidak valid' USING ERRCODE = 'P0008';
        END IF;
        IF v_game_target > 0 AND v_game_score < v_game_target THEN
            RAISE EXCEPTION 'Skor permainan belum mencapai target minimum (% vs target %)', v_game_score, v_game_target USING ERRCODE = 'P0008';
        END IF;
    END IF;

    -- 5. Current accounting period, Monthly Allowance, and Wallet Headroom Clamping
    v_cur_year := EXTRACT(YEAR FROM v_now_local)::INT;
    v_cur_month := EXTRACT(MONTH FROM v_now_local)::INT;
    v_cap := odyssey_get_effective_earning_cap(p_user_uid);
    v_available := odyssey_get_available_allowance(p_user_uid);
    v_wallet_cap := odyssey_get_wallet_balance_cap(p_user_uid);
    v_wallet_headroom := odyssey_get_wallet_headroom(p_user_uid);
    v_reward_xp := COALESCE(v_task.reward_xp, 100);

    IF v_wallet_headroom IS NULL THEN
        v_effective_limit := v_available;
    ELSE
        v_effective_limit := LEAST(v_available, v_wallet_headroom);
    END IF;

    v_actual := LEAST(COALESCE(v_task.reward_coins, 0), GREATEST(0, v_effective_limit));

    -- 6. Upsert submission
    INSERT INTO odyssey_task_submissions (
        task_id, user_uid, submission_type, status, payload, coins_earned, xp_earned,
        reviewed_at, reserved_coins, reserved_period_year, reserved_period_month, submission_version
    ) VALUES (
        p_task_id, p_user_uid, 'AUTO_QUIZ', 'APPROVED', p_answers, v_actual, v_reward_xp,
        timezone('utc'::text, now()), 0, NULL, NULL, 1
    )
    ON CONFLICT (task_id, user_uid) DO UPDATE SET
        submission_type = 'AUTO_QUIZ',
        status = 'APPROVED',
        payload = p_answers,
        coins_earned = v_actual,
        xp_earned = v_reward_xp,
        reviewed_at = timezone('utc'::text, now()),
        reserved_coins = 0,
        reserved_period_year = NULL,
        reserved_period_month = NULL
    RETURNING id INTO v_submission_id;

    -- 7. Idempotent Ledger Entry (Only when v_actual > 0)
    IF v_actual > 0 THEN
        IF NOT EXISTS (
            SELECT 1 FROM odyssey_coin_transactions
            WHERE type = 'TASK_REWARD' AND reference_id = v_submission_id::TEXT
        ) THEN
            INSERT INTO odyssey_coin_transactions (
                user_uid, amount, type, reference_id, description, period_year, period_month
            ) VALUES (
                p_user_uid, v_actual, 'TASK_REWARD', v_submission_id::TEXT,
                'Reward: ' || v_task.title, v_cur_year, v_cur_month
            );
        ELSE
            v_actual := 0;
        END IF;
    END IF;

    -- 8. Update Profile Balance & XP
    UPDATE odyssey_user_profiles
    SET coins = coins + v_actual,
        xp = COALESCE(xp, 0) + v_reward_xp,
        level = floor(sqrt((COALESCE(xp, 0) + v_reward_xp) / 100)) + 1
    WHERE uid = p_user_uid
    RETURNING coins, xp INTO v_new_coins, v_new_xp;

    v_new_streak := odyssey_update_user_streak(p_user_uid);

    RETURN jsonb_build_object(
        'success', true,
        'submission_id', v_submission_id,
        'coins_earned', v_actual,
        'xp_earned', v_reward_xp,
        'new_balance', v_new_coins,
        'new_xp', v_new_xp,
        'streak', v_new_streak,
        'base_reward', v_task.reward_coins,
        'period_year', v_cur_year,
        'period_month', v_cur_month,
        'cap_reached', (v_cap <= 0 OR odyssey_get_available_allowance(p_user_uid) = 0),
        'wallet_cap_reached', (v_wallet_cap IS NOT NULL AND odyssey_get_wallet_headroom(p_user_uid) = 0),
        'wallet_headroom', odyssey_get_wallet_headroom(p_user_uid)
    );
END;
$$;
REVOKE ALL ON FUNCTION odyssey_submit_auto_task(BIGINT, TEXT, JSONB) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_submit_auto_task(BIGINT, TEXT, JSONB) TO service_role;

CREATE OR REPLACE FUNCTION odyssey_verify_submission(
    p_submission_id BIGINT,
    p_admin_uid TEXT,
    p_status TEXT,
    p_admin_notes TEXT DEFAULT NULL,
    p_penalty_coins INT DEFAULT 0
) RETURNS JSONB
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_tz TEXT;
    v_now_local TIMESTAMP;
    v_ps_cur TIMESTAMPTZ;
    v_pe_cur TIMESTAMPTZ;
    v_sub RECORD;
    v_sub_uid TEXT;
    v_task RECORD;
    v_admin RECORD;
    v_member RECORD;
    v_reward_xp INT;
    v_new_coins INT;
    v_new_xp INT;
    v_new_streak INT;
    v_penalty INT;
    v_actual_penalty INT;
    v_settle_coins INT;
    v_res_year INT;
    v_res_month INT;
    v_penalty_ref TEXT;
    v_cur_year INT;
    v_cur_month INT;
    v_cur_cap INT;
    v_settled INT;
    v_other_reserved INT;
BEGIN
    -- 0. Acquire SHARED cap lock FIRST before any row lock
    PERFORM pg_advisory_xact_lock_shared(2026107, 1);

    v_tz := odyssey_get_system_timezone();
    v_now_local := timezone(v_tz, now());
    v_cur_year := EXTRACT(YEAR FROM v_now_local)::INT;
    v_cur_month := EXTRACT(MONTH FROM v_now_local)::INT;

    -- 1. Re-validate active Admin Profile & Role
    SELECT * INTO v_admin FROM odyssey_user_profiles WHERE uid = p_admin_uid;
    IF NOT FOUND OR NOT COALESCE(v_admin.is_active, false) OR v_admin.role NOT IN ('ADMIN', 'GUIDE') THEN
        RAISE EXCEPTION 'Hanya admin keluarga aktif yang dapat memverifikasi submission' USING ERRCODE = 'P0003';
    END IF;

    -- 2. Lookup submission to identify target member UID
    SELECT user_uid INTO v_sub_uid FROM odyssey_task_submissions WHERE id = p_submission_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Submission tidak ditemukan' USING ERRCODE = 'P0002';
    END IF;

    -- 3. Canonical Root Lock: Lock Member Profile FIRST
    SELECT * INTO v_member FROM odyssey_user_profiles WHERE uid = v_sub_uid FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'User profile tidak ditemukan' USING ERRCODE = 'P0007';
    END IF;

    -- 4. Lock Submission row SECOND
    SELECT * INTO v_sub FROM odyssey_task_submissions WHERE id = p_submission_id FOR UPDATE;
    IF v_sub.status != 'PENDING' THEN
        RAISE EXCEPTION 'Submission sudah diproses sebelumnya (status saat ini: %)', v_sub.status USING ERRCODE = 'P0004';
    END IF;

    -- 5. Enforce Family Tenant Isolation
    IF v_admin.family_id IS NOT NULL AND v_member.family_id IS NOT NULL AND v_admin.family_id != v_member.family_id THEN
        RAISE EXCEPTION 'Akses ditolak: Submission bukan milik anggota keluarga Anda' USING ERRCODE = 'P0003';
    END IF;

    SELECT * INTO v_task FROM odyssey_tasks WHERE id = v_sub.task_id;
    v_penalty := GREATEST(COALESCE(p_penalty_coins, 0), 0);

    IF p_status = 'APPROVED' THEN
        IF v_penalty > 0 THEN
            RAISE EXCEPTION 'Penalti poin tidak dapat diterapkan pada submission yang disetujui' USING ERRCODE = 'P0005';
        END IF;

        IF EXISTS (
            SELECT 1 FROM odyssey_coin_transactions
            WHERE type = 'TASK_REWARD' AND reference_id = p_submission_id::TEXT
        ) THEN
            RAISE EXCEPTION 'Reward untuk submission ini sudah tercatat di ledger' USING ERRCODE = 'P0004';
        END IF;

        v_settle_coins := COALESCE(v_sub.reserved_coins, 0);
        v_reward_xp := COALESCE(v_task.reward_xp, 100);
        v_res_year := v_sub.reserved_period_year;
        v_res_month := v_sub.reserved_period_month;

        -- Strict Assertion (P0028): No silent substitution of timestamps
        IF v_settle_coins > 0 THEN
            IF v_res_year IS NULL OR v_res_month IS NULL
               OR v_res_year < 2024 OR v_res_year > 2100
               OR v_res_month < 1 OR v_res_month > 12
            THEN
                RAISE EXCEPTION 'Integritas periode reservasi tidak valid untuk settlement reward' USING ERRCODE = 'P0028';
            END IF;

            -- Defense-in-depth re-check for current-period approvals (accounts for other_reserved)
            IF v_res_year = v_cur_year AND v_res_month = v_cur_month THEN
                v_cur_cap := odyssey_get_effective_earning_cap_for_period(v_sub.user_uid, v_cur_year, v_cur_month);
                v_settled := odyssey_earned_this_period_for_month(v_sub.user_uid, v_cur_year, v_cur_month);
                v_ps_cur := (make_date(v_cur_year, v_cur_month, 1)::TEXT || ' 00:00:00')::TIMESTAMP AT TIME ZONE v_tz;
                v_pe_cur := ((make_date(v_cur_year, v_cur_month, 1) + interval '1 month')::DATE::TEXT || ' 00:00:00')::TIMESTAMP AT TIME ZONE v_tz;

                SELECT COALESCE(SUM(reserved_coins), 0)::INT INTO v_other_reserved
                FROM odyssey_task_submissions
                WHERE user_uid = v_sub.user_uid
                  AND status = 'PENDING'
                  AND id != p_submission_id
                  AND (
                      (reserved_period_year IS NOT NULL AND reserved_period_year = v_cur_year AND reserved_period_month = v_cur_month)
                      OR
                      (reserved_period_year IS NULL AND created_at >= v_ps_cur AND created_at < v_pe_cur)
                  );

                IF v_settle_coins > GREATEST(0, v_cur_cap - v_settled - COALESCE(v_other_reserved, 0)) THEN
                    RAISE EXCEPTION 'Persetujuan ditolak: settlement (% koin) melebihi sisa kuota bulan berjalan (% cap - % settled - % reserved lain)',
                        v_settle_coins, v_cur_cap, v_settled, COALESCE(v_other_reserved, 0)
                        USING ERRCODE = 'P0016';
                END IF;
            END IF;
        END IF;

        -- Atomically update submission status and clear active reservation
        UPDATE odyssey_task_submissions
        SET status = 'APPROVED',
            admin_notes = p_admin_notes,
            reviewed_by = p_admin_uid,
            reviewed_at = timezone('utc'::text, now()),
            coins_earned = v_settle_coins,
            xp_earned = v_reward_xp,
            reserved_coins = 0,
            reserved_period_year = NULL,
            reserved_period_month = NULL
        WHERE id = p_submission_id;

        IF v_settle_coins > 0 THEN
            INSERT INTO odyssey_coin_transactions (
                user_uid, amount, type, reference_id, description, period_year, period_month
            ) VALUES (
                v_sub.user_uid, v_settle_coins, 'TASK_REWARD', p_submission_id::TEXT,
                'Reward: ' || v_task.title, v_res_year, v_res_month
            );
        END IF;

        UPDATE odyssey_user_profiles
        SET coins = coins + v_settle_coins,
            xp = COALESCE(xp, 0) + v_reward_xp,
            level = floor(sqrt((COALESCE(xp, 0) + v_reward_xp) / 100)) + 1
        WHERE uid = v_sub.user_uid
        RETURNING coins, xp INTO v_new_coins, v_new_xp;

        v_new_streak := odyssey_update_user_streak(v_sub.user_uid);

        RETURN jsonb_build_object(
            'success', true,
            'status', 'APPROVED',
            'coins_earned', v_settle_coins,
            'xp_earned', v_reward_xp,
            'new_balance', v_new_coins,
            'new_xp', v_new_xp,
            'streak', v_new_streak,
            'base_reward', v_task.reward_coins,
            'period_year', v_res_year,
            'period_month', v_res_month,
            'cap_reached', (odyssey_get_available_allowance(v_sub.user_uid) = 0)
        );

    ELSIF p_status = 'REJECTED' THEN
        v_penalty_ref := p_submission_id::TEXT || ':penalty:v' || COALESCE(v_sub.submission_version, 1)::TEXT;
        v_actual_penalty := 0;

        IF v_penalty > 0 THEN
            v_actual_penalty := LEAST(COALESCE(v_member.coins, 0), v_penalty);
            IF v_actual_penalty > 0 THEN
                IF EXISTS (
                    SELECT 1 FROM odyssey_coin_transactions
                    WHERE type = 'TASK_PENALTY' AND reference_id = v_penalty_ref
                ) THEN
                    RAISE EXCEPTION 'Penalti untuk siklus review ini sudah tercatat di ledger' USING ERRCODE = 'P0004';
                END IF;

                INSERT INTO odyssey_coin_transactions (
                    user_uid, amount, type, reference_id, description, period_year, period_month
                ) VALUES (
                    v_sub.user_uid, -v_actual_penalty, 'TASK_PENALTY', v_penalty_ref,
                    'Penalti tugas: ' || v_task.title, v_cur_year, v_cur_month
                );

                UPDATE odyssey_user_profiles
                SET coins = coins - v_actual_penalty
                WHERE uid = v_sub.user_uid
                RETURNING coins INTO v_new_coins;
            ELSE
                v_new_coins := COALESCE(v_member.coins, 0);
            END IF;
        ELSE
            v_new_coins := COALESCE(v_member.coins, 0);
        END IF;

        UPDATE odyssey_task_submissions
        SET status = 'REJECTED',
            admin_notes = p_admin_notes,
            reviewed_by = p_admin_uid,
            reviewed_at = timezone('utc'::text, now()),
            coins_earned = -v_actual_penalty,
            xp_earned = 0,
            reserved_coins = 0,
            reserved_period_year = NULL,
            reserved_period_month = NULL
        WHERE id = p_submission_id;

        RETURN jsonb_build_object(
            'success', true,
            'status', 'REJECTED',
            'coins_deducted', v_actual_penalty,
            'new_balance', v_new_coins
        );
    ELSE
        RAISE EXCEPTION 'Status tidak valid' USING ERRCODE = 'P0005';
    END IF;
END;
$$;
REVOKE ALL ON FUNCTION odyssey_verify_submission(BIGINT, TEXT, TEXT, TEXT, INT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_verify_submission(BIGINT, TEXT, TEXT, TEXT, INT) TO service_role;

-- ============================================================
-- PART 7: Durable Batch Task Duplication & Persistent Receipts
--   * Unique index WITHOUT is_active = TRUE filter
--   * Separates duplicate_batch_key from duplicated_from_task_id
--   * Immutable receipt stored in odyssey_system_config even when 100% skipped
-- ============================================================
CREATE UNIQUE INDEX IF NOT EXISTS uq_tasks_family_date_dup_key
ON odyssey_tasks (family_id, active_date, (config->>'duplicate_batch_key'))
WHERE config->>'duplicate_batch_key' IS NOT NULL;

CREATE OR REPLACE FUNCTION odyssey_admin_duplicate_task_to_dates(
    p_task_id BIGINT,
    p_admin_uid TEXT,
    p_target_dates DATE[],
    p_keep_title BOOLEAN DEFAULT TRUE,
    p_skip_non_empty_dates BOOLEAN DEFAULT TRUE,
    p_idempotency_key TEXT DEFAULT NULL
) RETURNS JSONB
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_admin RECORD;
    v_source RECORD;
    v_family_id TEXT;
    v_idem_key_clean TEXT;
    v_sorted_dates DATE[];
    v_canonical TEXT;
    v_fingerprint TEXT;
    v_receipt_key TEXT;
    v_existing_val TEXT;
    v_existing_json JSONB;
    v_d DATE;
    v_has_active BOOLEAN;
    v_next_step INT;
    v_new_title TEXT;
    v_new_config JSONB;
    v_new_task_id BIGINT;
    v_created_count INT := 0;
    v_skipped_count INT := 0;
    v_items JSONB := '[]'::jsonb;
    v_receipt JSONB;
BEGIN
    IF p_admin_uid IS NULL OR trim(p_admin_uid) = '' THEN
        RAISE EXCEPTION 'admin_uid tidak boleh kosong' USING ERRCODE = 'P0005';
    END IF;
    v_idem_key_clean := trim(COALESCE(p_idempotency_key, ''));
    IF v_idem_key_clean = '' OR v_idem_key_clean !~ '^[A-Za-z0-9._:-]{1,128}$' THEN
        RAISE EXCEPTION 'idempotency_key wajib diisi (1-128 karakter [A-Za-z0-9._:-])' USING ERRCODE = 'P0005';
    END IF;
    IF p_target_dates IS NULL OR COALESCE(array_length(p_target_dates, 1), 0) = 0 THEN
        RAISE EXCEPTION 'target_dates tidak boleh kosong' USING ERRCODE = 'P0005';
    END IF;

    -- Re-validate active admin role
    SELECT * INTO v_admin FROM odyssey_user_profiles WHERE uid = p_admin_uid;
    IF NOT FOUND OR NOT COALESCE(v_admin.is_active, false) OR v_admin.role NOT IN ('ADMIN', 'GUIDE') THEN
        RAISE EXCEPTION 'Hanya admin keluarga aktif yang dapat menduplikasi tugas' USING ERRCODE = 'P0003';
    END IF;

    -- Verify source task & family isolation
    SELECT * INTO v_source FROM odyssey_tasks WHERE id = p_task_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Task sumber tidak ditemukan' USING ERRCODE = 'P0002';
    END IF;
    IF v_admin.family_id IS NULL OR (v_source.family_id IS NOT NULL AND v_source.family_id != v_admin.family_id) THEN
        RAISE EXCEPTION 'Akses ditolak: Task bukan milik keluarga Anda' USING ERRCODE = 'P0003';
    END IF;
    v_family_id := COALESCE(NULLIF(trim(v_source.family_id), ''), v_admin.family_id);

    -- Deduplicate & sort dates canonically
    SELECT ARRAY_AGG(d ORDER BY d) INTO v_sorted_dates
    FROM (
        SELECT DISTINCT d
        FROM unnest(p_target_dates) AS t(d)
        WHERE d IS NOT NULL
    ) sub;

    IF v_sorted_dates IS NULL OR array_length(v_sorted_dates, 1) = 0 OR array_length(v_sorted_dates, 1) > 31 THEN
        RAISE EXCEPTION 'Jumlah tanggal target harus antara 1 dan 31 tanggal unik' USING ERRCODE = 'P0005';
    END IF;

    -- Acquire domain-disjoint advisory lock per family (never touches 2026107)
    PERFORM pg_advisory_xact_lock(2026108, hashtext(v_family_id));

    v_canonical := jsonb_build_object(
        'family_id', v_family_id,
        'source_task_id', p_task_id,
        'target_dates', to_jsonb(v_sorted_dates),
        'keep_title', COALESCE(p_keep_title, true),
        'skip_non_empty_dates', COALESCE(p_skip_non_empty_dates, true)
    )::TEXT;
    v_fingerprint := encode(sha256(convert_to(v_canonical, 'UTF8')), 'hex');
    v_receipt_key := 'idem:task_dup:' || v_family_id || ':' || v_idem_key_clean;

    SELECT value INTO v_existing_val
    FROM odyssey_system_config
    WHERE key = v_receipt_key
    FOR UPDATE;

    IF FOUND THEN
        v_existing_json := v_existing_val::JSONB;
        IF COALESCE(v_existing_json->>'fingerprint', '') != v_fingerprint THEN
            RAISE EXCEPTION 'Konflik idempotency_key (%): payload berbeda dari batch sebelumnya', v_idem_key_clean
                USING ERRCODE = 'P0030';
        END IF;
        RETURN v_existing_json || jsonb_build_object('replayed', true);
    END IF;

    IF COALESCE(p_keep_title, true) THEN
        v_new_title := v_source.title;
    ELSE
        v_new_title := v_source.title || ' (Susulan)';
    END IF;

    v_new_config := COALESCE(v_source.config, '{}'::jsonb);
    v_new_config := jsonb_set(v_new_config, '{duplicate_batch_key}', to_jsonb(v_idem_key_clean), true);
    v_new_config := jsonb_set(v_new_config, '{duplicated_from_task_id}', to_jsonb(p_task_id), true);

    FOREACH v_d IN ARRAY v_sorted_dates LOOP
        v_has_active := false;
        IF COALESCE(p_skip_non_empty_dates, true) THEN
            SELECT EXISTS (
                SELECT 1 FROM odyssey_tasks
                WHERE family_id = v_family_id
                  AND active_date = v_d
                  AND is_active = true
            ) INTO v_has_active;
        END IF;

        IF v_has_active THEN
            v_skipped_count := v_skipped_count + 1;
            v_items := v_items || jsonb_build_array(jsonb_build_object(
                'date', v_d::TEXT,
                'status', 'SKIPPED',
                'reason', 'DATE_ALREADY_HAS_ACTIVE_TASKS'
            ));
            CONTINUE;
        END IF;

        SELECT COALESCE(MAX(step_order), 0)::INT + 1 INTO v_next_step
        FROM odyssey_tasks
        WHERE family_id = v_family_id
          AND active_date = v_d;

        INSERT INTO odyssey_tasks (
            title, description, task_type, evaluation_type, step_order, active_date,
            reward_coins, reward_xp, youtube_url, questions, config,
            target_scope, target_user_uid, is_active, created_by, family_id
        ) VALUES (
            v_new_title,
            v_source.description,
            v_source.task_type,
            v_source.evaluation_type,
            GREATEST(1, v_next_step),
            v_d,
            v_source.reward_coins,
            v_source.reward_xp,
            v_source.youtube_url,
            v_source.questions,
            v_new_config,
            v_source.target_scope,
            v_source.target_user_uid,
            true,
            p_admin_uid,
            v_family_id
        ) RETURNING id INTO v_new_task_id;

        v_created_count := v_created_count + 1;
        v_items := v_items || jsonb_build_array(jsonb_build_object(
            'date', v_d::TEXT,
            'status', 'CREATED',
            'task_id', v_new_task_id,
            'step_order', GREATEST(1, v_next_step)
        ));
    END LOOP;

    v_receipt := jsonb_build_object(
        'success', true,
        'fingerprint', v_fingerprint,
        'idempotency_key', v_idem_key_clean,
        'source_task_id', p_task_id,
        'created_count', v_created_count,
        'skipped_count', v_skipped_count,
        'items', v_items
    );

    INSERT INTO odyssey_system_config (key, value, updated_at)
    VALUES (v_receipt_key, v_receipt::TEXT, timezone('utc'::text, now()));

    RETURN v_receipt || jsonb_build_object('replayed', false);
END;
$$;
REVOKE ALL ON FUNCTION odyssey_admin_duplicate_task_to_dates(BIGINT, TEXT, DATE[], BOOLEAN, BOOLEAN, TEXT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_admin_duplicate_task_to_dates(BIGINT, TEXT, DATE[], BOOLEAN, BOOLEAN, TEXT) TO service_role;

-- Record schema version
INSERT INTO odyssey_schema_version(key, value)
VALUES ('schema_version', '111_per_user_monthly_cap_and_catchup')
ON CONFLICT(key) DO UPDATE SET value = EXCLUDED.value, updated_at = timezone('utc'::text, now());
