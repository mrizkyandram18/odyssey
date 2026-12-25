-- =============================================================================
-- Staging / Isolated PostgreSQL Verification Suite for Migration 111 (Design v3.4)
-- Runs cleanly inside a rolled-back transaction (BEGIN ... ROLLBACK) so staging
-- data stays clean after verification.
-- Usage: psql "$STAGING_DATABASE_URL" -v ON_ERROR_STOP=1 -f scripts/test_migration_111_staging.sql
-- =============================================================================

BEGIN;

DO $$
DECLARE
    v_admin_uid TEXT := 'test_v34_admin';
    v_u_a TEXT := 'test_v34_user_a';
    v_u_b TEXT := 'test_v34_user_b';
    v_u_c TEXT := 'test_v34_user_c';
    v_fam TEXT := 'test_v34_fam';
    v_tz TEXT;
    v_now TIMESTAMP;
    v_cur_y INT;
    v_cur_m INT;
    v_next_y INT;
    v_next_m INT;
    v_past_y INT;
    v_past_m INT;
    v_today DATE;
    v_month_start DATE;
    v_bad_count INT;
    v_eff INT;
    v_res JSONB;
    v_res2 JSONB;
    v_task_auto BIGINT;
    v_task_manual BIGINT;
    v_task_src BIGINT;
    v_sub_id BIGINT;
    v_err_code TEXT;
BEGIN
    v_tz := odyssey_get_system_timezone();
    v_now := timezone(v_tz, now());
    v_cur_y := EXTRACT(YEAR FROM v_now)::INT;
    v_cur_m := EXTRACT(MONTH FROM v_now)::INT;
    v_next_y := EXTRACT(YEAR FROM (v_now + interval '1 month'))::INT;
    v_next_m := EXTRACT(MONTH FROM (v_now + interval '1 month'))::INT;
    v_past_y := EXTRACT(YEAR FROM (v_now - interval '1 month'))::INT;
    v_past_m := EXTRACT(MONTH FROM (v_now - interval '1 month'))::INT;
    v_today := v_now::DATE;
    v_month_start := date_trunc('month', v_now)::DATE;

    -- 1. Verify no unverified non-1st period_start remains after Migration 111
    SELECT COUNT(*)::INT INTO v_bad_count
    FROM odyssey_member_monthly_targets
    WHERE EXTRACT(DAY FROM period_start) != 1;
    ASSERT v_bad_count = 0, format('Expected 0 bad period_start rows, got %s', v_bad_count);

    -- Seed isolated test family, active admin, and 3 members
    INSERT INTO odyssey_families (id, name) VALUES (v_fam, 'V34 Test Family') ON CONFLICT (id) DO NOTHING;

    INSERT INTO odyssey_user_profiles (uid, family_id, explorer_name, username, role, is_active, income_status, monthly_earning_cap, coins)
    VALUES
        (v_admin_uid, v_fam, 'Admin V34', 'admin_v34_' || txid_current(), 'ADMIN', true, 'DISABLED', 0, 0),
        (v_u_a, v_fam, 'User A', 'ua_v34_' || txid_current(), 'MEMBER', true, 'NOT_CONFIGURED', 0, 0),
        (v_u_b, v_fam, 'User B', 'ub_v34_' || txid_current(), 'MEMBER', true, 'NOT_CONFIGURED', 0, 0),
        (v_u_c, v_fam, 'User C', 'uc_v34_' || txid_current(), 'MEMBER', true, 'NOT_CONFIGURED', 0, 0);

    -- 2. Independent per-user caps: A=3200, B=3500, C=4000 (not capped at 3200!)
    PERFORM odyssey_admin_set_member_monthly_income_config(v_u_a, v_admin_uid, v_cur_y, v_cur_m, 'CONFIGURED', 3200, 'Cap A 3200');
    PERFORM odyssey_admin_set_member_monthly_income_config(v_u_b, v_admin_uid, v_cur_y, v_cur_m, 'CONFIGURED', 3500, 'Cap B 3500');
    PERFORM odyssey_admin_set_member_monthly_income_config(v_u_c, v_admin_uid, v_cur_y, v_cur_m, 'CONFIGURED', 4000, 'Cap C 4000');

    ASSERT odyssey_get_effective_earning_cap_for_period(v_u_a, v_cur_y, v_cur_m) = 3200, 'User A cap should be 3200';
    ASSERT odyssey_get_effective_earning_cap_for_period(v_u_b, v_cur_y, v_cur_m) = 3500, 'User B cap should be 3500';
    ASSERT odyssey_get_effective_earning_cap_for_period(v_u_c, v_cur_y, v_cur_m) = 4000, 'User C cap should be 4000';

    -- Period validation: past month or +2 months must raise P0005
    v_err_code := NULL;
    BEGIN
        PERFORM odyssey_admin_set_member_monthly_income_config(v_u_a, v_admin_uid, v_past_y, v_past_m, 'CONFIGURED', 3200, 'Past blocked');
    EXCEPTION WHEN SQLSTATE 'P0005' THEN
        v_err_code := 'P0005';
    END;
    ASSERT v_err_code = 'P0005', 'Expected P0005 for past period edit';

    -- Next month config allowed without touching current month
    PERFORM odyssey_admin_set_member_monthly_income_config(v_u_a, v_admin_uid, v_next_y, v_next_m, 'DISABLED', 0, 'Next month disabled');
    ASSERT odyssey_get_effective_earning_cap_for_period(v_u_a, v_cur_y, v_cur_m) = 3200, 'Current month should remain 3200';
    ASSERT odyssey_get_effective_earning_cap_for_period(v_u_a, v_next_y, v_next_m) = 0, 'Next month DISABLED should yield 0';

    -- 3. Seed tasks & test reward reservation + catch-up + manual all-or-nothing
    INSERT INTO odyssey_tasks (title, description, task_type, evaluation_type, step_order, active_date, reward_coins, reward_xp, is_active, created_by, family_id, target_scope)
    VALUES ('V34 Auto', 'Auto test', 'VIDEO', 'AUTO', 1, v_month_start, 200, 100, true, v_admin_uid, v_fam, 'ALL')
    RETURNING id INTO v_task_auto;

    INSERT INTO odyssey_tasks (title, description, task_type, evaluation_type, step_order, active_date, reward_coins, reward_xp, is_active, created_by, family_id, target_scope)
    VALUES ('V34 Manual', 'Manual test', 'TEXT_RESPONSE', 'ADMIN_REVIEW', 2, v_today, 500, 100, true, v_admin_uid, v_fam, 'ALL')
    RETURNING id INTO v_task_manual;

    -- Previous-month task rejected with P0015
    INSERT INTO odyssey_tasks (title, description, task_type, evaluation_type, step_order, active_date, reward_coins, reward_xp, is_active, created_by, family_id, target_scope)
    VALUES ('V34 Old Month', 'Expired', 'VIDEO', 'AUTO', 1, (v_month_start - interval '1 day')::DATE, 100, 100, true, v_admin_uid, v_fam, 'ALL')
    RETURNING id INTO v_task_src;

    v_err_code := NULL;
    BEGIN
        PERFORM odyssey_submit_auto_task(v_task_src, v_u_b, '{}'::jsonb);
    EXCEPTION WHEN SQLSTATE 'P0015' THEN
        v_err_code := 'P0015';
    END;
    ASSERT v_err_code = 'P0015', 'Expected P0015 for previous-month task';

    -- Manual task reserves 500 coins; ceiling=0 MUST trigger P0029 because 500 reserved > 0!
    v_res := odyssey_submit_manual_task(v_task_manual, v_u_b, '{"text":"Bukti lengkap dan valid untuk review."}'::jsonb);
    v_sub_id := (v_res->>'submission_id')::BIGINT;
    ASSERT (v_res->>'reserved_coins')::INT = 500, 'Expected 500 reserved coins';

    -- 4. Ceiling = 0 P0029 guard & direct SQL bypass P0031 rejection
    v_err_code := NULL;
    BEGIN
        PERFORM odyssey_admin_set_global_earning_cap_ceiling(v_admin_uid, 0);
    EXCEPTION WHEN SQLSTATE 'P0029' THEN
        v_err_code := 'P0029';
    END;
    ASSERT v_err_code = 'P0029', 'Expected P0029 when lowering ceiling to 0 with pending reservation';

    v_err_code := NULL;
    BEGIN
        UPDATE odyssey_system_config SET value = '5000' WHERE key = 'max_monthly_earning_cap_ceiling';
    EXCEPTION WHEN SQLSTATE 'P0031' THEN
        v_err_code := 'P0031';
    END;
    ASSERT v_err_code = 'P0031', 'Expected P0031 for direct SQL write to global ceiling';

    v_err_code := NULL;
    BEGIN
        UPDATE odyssey_system_config SET value = 'UTC' WHERE key = 'timezone';
    EXCEPTION WHEN SQLSTATE 'P0031' THEN
        v_err_code := 'P0031';
    END;
    ASSERT v_err_code = 'P0031', 'Expected P0031 for direct SQL write to timezone';

    -- Role change with pending reservation must raise P0029
    v_err_code := NULL;
    BEGIN
        UPDATE odyssey_user_profiles SET role = 'ADMIN' WHERE uid = v_u_b;
    EXCEPTION WHEN SQLSTATE 'P0029' THEN
        v_err_code := 'P0029';
    END;
    ASSERT v_err_code = 'P0029', 'Expected P0029 when changing role with pending reservation';

    -- Direct monthly_targets cap reduction must raise P0029
    v_err_code := NULL;
    BEGIN
        UPDATE odyssey_member_monthly_targets
        SET monthly_earning_cap = 100
        WHERE user_uid = v_u_b AND period_start = v_month_start;
    EXCEPTION WHEN SQLSTATE 'P0029' THEN
        v_err_code := 'P0029';
    END;
    ASSERT v_err_code = 'P0029', 'Expected P0029 when lowering current monthly_targets row below commitments';

    -- Verify manual submission settles cleanly
    v_res := odyssey_verify_submission(v_sub_id, v_admin_uid, 'APPROVED', 'OK', 0);
    ASSERT (v_res->>'coins_earned')::INT = 500, 'Expected 500 settled';

    -- 5. Batch Duplicate: Replay, Fingerprint Conflict P0030, & Immutable Receipt P0012
    v_res := odyssey_admin_duplicate_task_to_dates(
        v_task_auto, v_admin_uid,
        ARRAY[v_month_start + interval '1 day', v_month_start + interval '2 days']::DATE[],
        true, true, 'stg-idem-1'
    );
    ASSERT (v_res->>'replayed')::BOOLEAN = false AND (v_res->>'created_count')::INT = 2, 'Expected 2 created tasks';

    v_res2 := odyssey_admin_duplicate_task_to_dates(
        v_task_auto, v_admin_uid,
        ARRAY[v_month_start + interval '2 days', v_month_start + interval '1 day']::DATE[],
        true, true, 'stg-idem-1'
    );
    ASSERT (v_res2->>'replayed')::BOOLEAN = true, 'Expected idempotent replay even with reordered dates array';

    v_err_code := NULL;
    BEGIN
        PERFORM odyssey_admin_duplicate_task_to_dates(
            v_task_auto, v_admin_uid,
            ARRAY[v_month_start + interval '3 days']::DATE[],
            true, true, 'stg-idem-1'
        );
    EXCEPTION WHEN SQLSTATE 'P0030' THEN
        v_err_code := 'P0030';
    END;
    ASSERT v_err_code = 'P0030', 'Expected P0030 on mismatched payload for existing idempotency key';

    v_err_code := NULL;
    BEGIN
        DELETE FROM odyssey_system_config WHERE key = 'idem:task_dup:' || v_fam || ':stg-idem-1';
    EXCEPTION WHEN SQLSTATE 'P0012' THEN
        v_err_code := 'P0012';
    END;
    ASSERT v_err_code = 'P0012', 'Expected P0012 immutability on DELETE idem:task_dup:* receipt';

    -- 6. Privilege boundaries
    ASSERT NOT has_function_privilege('anon', 'odyssey_admin_set_global_earning_cap_ceiling(TEXT, INT)', 'EXECUTE'),
        'anon must NOT execute global ceiling RPC';
    ASSERT NOT has_function_privilege('authenticated', 'odyssey_admin_set_member_monthly_income_config(TEXT, TEXT, INT, INT, TEXT, INT, TEXT)', 'EXECUTE'),
        'authenticated must NOT execute member monthly config RPC';
    ASSERT NOT has_function_privilege('anon', 'odyssey_admin_duplicate_task_to_dates(BIGINT, TEXT, DATE[], BOOLEAN, BOOLEAN, TEXT)', 'EXECUTE'),
        'anon must NOT execute batch duplicate RPC';

    RAISE NOTICE 'ALL_MIGRATION_111_STAGING_CHECKS_PASSED';
END $$;

ROLLBACK;
