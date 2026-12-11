-- ========================================================================
-- STAGING INTEGRATION & CONCURRENCY TEST SUITE: MIGRATION 110 (CLAIM/REFUND)
-- Target: Isolated Local / Staging PostgreSQL Environment ONLY
-- DO NOT EXECUTE AGAINST PRODUCTION!
-- ========================================================================

DO $$
DECLARE
    c_fam TEXT := '00000000-110-fam';
    c_admin TEXT := '00000000-110-admin';
    c_selvi TEXT := '00000000-110-selvi';
    c_other TEXT := '00000000-110-other';
    v_task_auto BIGINT;
    v_claim_id BIGINT;
    v_res JSONB;
    v_hr INT;
    v_coins INT;
    v_claims INT;
BEGIN
    DELETE FROM odyssey_coin_transactions WHERE user_uid IN (c_selvi, c_other);
    DELETE FROM odyssey_claims WHERE user_uid IN (c_selvi, c_other);
    DELETE FROM odyssey_task_submissions WHERE user_uid IN (c_selvi, c_other);
    DELETE FROM odyssey_user_profiles WHERE uid IN (c_admin, c_selvi, c_other);
    DELETE FROM odyssey_tasks WHERE family_id = c_fam;
    DELETE FROM odyssey_families WHERE id = c_fam;

    INSERT INTO odyssey_families (id, name) VALUES (c_fam, 'Staging 110 Family');
    INSERT INTO odyssey_user_profiles (uid, explorer_name, role, family_id, is_active, income_status, monthly_earning_cap, wallet_balance_cap, coins)
    VALUES
        (c_admin, 'Staging Admin', 'ADMIN', c_fam, true, 'DISABLED', 0, NULL, 0),
        (c_selvi, 'Staging Selvi', 'MEMBER', c_fam, true, 'CONFIGURED', 5000, 3200, 3000),
        (c_other, 'Staging Other', 'MEMBER', c_fam, true, 'CONFIGURED', 2000, NULL, 145);

    INSERT INTO odyssey_tasks (family_id, title, task_type, evaluation_type, step_order, active_date, reward_coins, reward_xp, is_active)
    VALUES (c_fam, 'Auto 500', 'MINI_GAME', 'AUTO', 1, CURRENT_DATE, 500, 50, true) RETURNING id INTO v_task_auto;

    -- 1. Wallet 3000, no reservation -> headroom 200
    v_hr := odyssey_get_wallet_headroom(c_selvi);
    IF v_hr != 200 THEN RAISE EXCEPTION 'Expected headroom 200, got %', v_hr; END IF;

    -- 2. Member creates PENDING claim of 1000 -> coins = 2000, pending_claims = 1000, headroom MUST remain 200!
    INSERT INTO odyssey_claims (user_uid, coins_redeemed, target_type, target_value, status)
    VALUES (c_selvi, 1000, 'EWALLET', '0812', 'PENDING') RETURNING id INTO v_claim_id;
    UPDATE odyssey_user_profiles SET coins = coins - 1000 WHERE uid = c_selvi;

    v_hr := odyssey_get_wallet_headroom(c_selvi);
    IF v_hr != 200 THEN RAISE EXCEPTION 'Claim creation falsely freed headroom! Expected 200, got %', v_hr; END IF;

    -- 3. Member earns AUTO reward 500 -> clamped to headroom 200! Wallet = 2200, pending_claims = 1000
    v_res := odyssey_submit_auto_task(v_task_auto, c_selvi, '{"score":100}'::jsonb);
    IF (v_res->>'coins_earned')::INT != 200 THEN RAISE EXCEPTION 'Expected 200 clamped, got %', v_res->>'coins_earned'; END IF;

    -- 4. Admin REJECTS claim -> refund 1000 MUST succeed without P0029! Wallet = 3200, pending_claims = 0
    v_res := odyssey_process_claim(v_claim_id, 'REJECTED', 'test reject');
    SELECT coins INTO v_coins FROM odyssey_user_profiles WHERE uid = c_selvi;
    v_claims := odyssey_pending_claims_total(c_selvi);
    IF v_coins != 3200 OR v_claims != 0 THEN RAISE EXCEPTION 'Refund invariant failed: coins=%, claims=%', v_coins, v_claims; END IF;

    -- 5. Member with NULL wallet_balance_cap unaffected
    IF odyssey_get_wallet_headroom(c_other) IS NOT NULL THEN RAISE EXCEPTION 'NULL cap affected'; END IF;

    DELETE FROM odyssey_coin_transactions WHERE user_uid IN (c_selvi, c_other);
    DELETE FROM odyssey_claims WHERE user_uid IN (c_selvi, c_other);
    DELETE FROM odyssey_task_submissions WHERE user_uid IN (c_selvi, c_other);
    DELETE FROM odyssey_user_profiles WHERE uid IN (c_admin, c_selvi, c_other);
    DELETE FROM odyssey_tasks WHERE family_id = c_fam;
    DELETE FROM odyssey_families WHERE id = c_fam;

    RAISE NOTICE 'ALL STAGING 110 CLAIM/REFUND INVARIANTS PASSED!';
END $$;
