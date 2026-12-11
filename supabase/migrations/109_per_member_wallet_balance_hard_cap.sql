-- ============================================================
-- Migration 109: Per-Member Wallet Balance Hard Cap
--
-- Features:
-- 1. Schema Expansion:
--    - odyssey_user_profiles.wallet_balance_cap INT NULL
--      (NULL = no wallet accumulation cap; > 0 = strict hard cap on
--       wallet_balance + all_pending_reserved_coins across all periods).
--    - odyssey_cap_audit_logs: optional old_wallet_cap / new_wallet_cap columns.
-- 2. Authoritative Cross-Period Reservation & Headroom Resolvers:
--    - odyssey_reserved_all_periods(p_user_uid)
--    - odyssey_get_wallet_balance_cap(p_user_uid)
--    - odyssey_get_wallet_headroom(p_user_uid)
-- 3. Defense-in-Depth Trigger:
--    - trg_enforce_wallet_balance_cap on odyssey_user_profiles (BEFORE UPDATE OF coins)
--      rejects any balance increase that pushes (coins + all_pending_reserved_coins)
--      above wallet_balance_cap (ERRCODE P0029).
-- 4. Updated Atomic Reward RPCs (preserving Migration 107 invariants):
--    - odyssey_submit_auto_task: clamps reward to LEAST(reward, monthly_allowance, wallet_headroom).
--    - odyssey_submit_manual_task: full reservation only when BOTH monthly_allowance AND
--      wallet_headroom >= reward_coins; preserves strict PENDING retry no-op.
--    - odyssey_process_claim: locks profile FOR UPDATE on refund.
-- 5. Dedicated Admin RPC:
--    - odyssey_admin_set_wallet_balance_cap(p_target_uid, p_admin_uid, p_wallet_cap, p_reason)
--      validates admin role, family isolation, current invariant, and writes audit log.
-- ============================================================

-- 1. Schema Expansion
ALTER TABLE odyssey_user_profiles
ADD COLUMN IF NOT EXISTS wallet_balance_cap INT DEFAULT NULL
CHECK (wallet_balance_cap IS NULL OR (wallet_balance_cap > 0 AND wallet_balance_cap <= 100000));

ALTER TABLE odyssey_cap_audit_logs
ADD COLUMN IF NOT EXISTS old_wallet_cap INT,
ADD COLUMN IF NOT EXISTS new_wallet_cap INT;

-- 2. Cross-Period Outstanding Reservation Resolver
CREATE OR REPLACE FUNCTION odyssey_reserved_all_periods(p_user_uid TEXT)
RETURNS INT
LANGUAGE sql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
    SELECT COALESCE(SUM(reserved_coins), 0)::INT
    FROM odyssey_task_submissions
    WHERE user_uid = p_user_uid
      AND status = 'PENDING'
      AND reserved_coins > 0;
$$;
REVOKE ALL ON FUNCTION odyssey_reserved_all_periods(TEXT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_reserved_all_periods(TEXT) TO service_role;

-- 3. Per-Member Wallet Balance Cap Resolver (NULL = unlimited)
CREATE OR REPLACE FUNCTION odyssey_get_wallet_balance_cap(p_user_uid TEXT)
RETURNS INT
LANGUAGE plpgsql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_role TEXT;
    v_cap INT;
BEGIN
    SELECT role, wallet_balance_cap
    INTO v_role, v_cap
    FROM odyssey_user_profiles
    WHERE uid = p_user_uid;

    IF NOT FOUND OR v_role IS NULL OR v_role != 'MEMBER' THEN
        RETURN NULL;
    END IF;

    IF v_cap IS NULL OR v_cap <= 0 THEN
        RETURN NULL;
    END IF;

    RETURN v_cap;
END;
$$;
REVOKE ALL ON FUNCTION odyssey_get_wallet_balance_cap(TEXT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_get_wallet_balance_cap(TEXT) TO service_role;

-- 4. Wallet Headroom Resolver (NULL = unlimited; >= 0 when configured)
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
    v_reserved INT;
BEGIN
    SELECT CASE WHEN role = 'MEMBER' THEN wallet_balance_cap ELSE NULL END,
           COALESCE(coins, 0)
    INTO v_cap, v_coins
    FROM odyssey_user_profiles
    WHERE uid = p_user_uid;

    IF NOT FOUND OR v_cap IS NULL OR v_cap <= 0 THEN
        RETURN NULL;
    END IF;

    v_reserved := odyssey_reserved_all_periods(p_user_uid);
    RETURN GREATEST(0, v_cap - v_coins - v_reserved);
END;
$$;
REVOKE ALL ON FUNCTION odyssey_get_wallet_headroom(TEXT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_get_wallet_headroom(TEXT) TO service_role;

-- 5. Defense-in-Depth Trigger on odyssey_user_profiles.coins
CREATE OR REPLACE FUNCTION odyssey_enforce_wallet_balance_cap()
RETURNS TRIGGER
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_reserved INT;
BEGIN
    IF NEW.coins > COALESCE(OLD.coins, 0)
       AND NEW.wallet_balance_cap IS NOT NULL
       AND NEW.wallet_balance_cap > 0
    THEN
        v_reserved := odyssey_reserved_all_periods(NEW.uid);
        IF (NEW.coins + v_reserved) > NEW.wallet_balance_cap THEN
            RAISE EXCEPTION 'Penambahan saldo ditolak: total saldo (% koin) + reservasi pending (% koin) melebihi batas maksimal wallet (% koin)',
                NEW.coins, v_reserved, NEW.wallet_balance_cap
                USING ERRCODE = 'P0029';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_enforce_wallet_balance_cap ON odyssey_user_profiles;
CREATE TRIGGER trg_enforce_wallet_balance_cap
BEFORE UPDATE OF coins ON odyssey_user_profiles
FOR EACH ROW
EXECUTE FUNCTION odyssey_enforce_wallet_balance_cap();

-- 6. Update odyssey_submit_manual_task to respect wallet headroom alongside monthly allowance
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
    -- 1. Canonical Root Lock: Lock user profile first
    SELECT * INTO v_profile FROM odyssey_user_profiles WHERE uid = p_user_uid FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'User profile tidak ditemukan' USING ERRCODE = 'P0007';
    END IF;
    IF NOT v_profile.is_active THEN
        RAISE EXCEPTION 'Akun Anda diblokir, tidak dapat mengumpulkan tugas' USING ERRCODE = 'P0021';
    END IF;

    -- 2. Verify Task existence & family isolation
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

    -- 5. Calculate Review Cycle Version: increment strictly on resubmission after REJECTED
    IF v_submission.id IS NOT NULL AND v_submission.status = 'REJECTED' THEN
        v_next_version := COALESCE(v_submission.submission_version, 1) + 1;
    ELSE
        v_next_version := 1;
    END IF;

    -- 6. Current accounting period, Monthly Allowance, and Wallet Headroom
    v_cur_year := EXTRACT(YEAR FROM (timezone('Asia/Jakarta', now())))::INT;
    v_cur_month := EXTRACT(MONTH FROM (timezone('Asia/Jakarta', now())))::INT;
    v_cap := odyssey_get_effective_earning_cap(p_user_uid);
    v_available := odyssey_get_available_allowance(p_user_uid);
    v_wallet_cap := odyssey_get_wallet_balance_cap(p_user_uid);
    v_wallet_headroom := odyssey_get_wallet_headroom(p_user_uid);
    v_reward_req := COALESCE(v_task.reward_coins, 0);

    -- Full Reservation Policy: requires BOTH monthly allowance AND wallet headroom >= reward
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
        'cap_reached', (v_cap > 0 AND v_available = 0),
        'wallet_cap_reached', (v_wallet_cap IS NOT NULL AND v_wallet_headroom = 0),
        'wallet_headroom', odyssey_get_wallet_headroom(p_user_uid)
    );
END;
$$;
REVOKE ALL ON FUNCTION odyssey_submit_manual_task(BIGINT, TEXT, JSONB) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_submit_manual_task(BIGINT, TEXT, JSONB) TO service_role;

-- 7. Update odyssey_submit_auto_task to clamp to LEAST(reward, monthly_allowance, wallet_headroom)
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
    -- 1. Canonical Root Lock: Lock user profile first
    SELECT * INTO v_profile FROM odyssey_user_profiles WHERE uid = p_user_uid FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'User profile tidak ditemukan' USING ERRCODE = 'P0007';
    END IF;
    IF NOT v_profile.is_active THEN
        RAISE EXCEPTION 'Akun Anda diblokir, tidak dapat mengumpulkan tugas' USING ERRCODE = 'P0021';
    END IF;

    -- 2. Verify Task existence & family isolation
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
    v_cur_year := EXTRACT(YEAR FROM (timezone('Asia/Jakarta', now())))::INT;
    v_cur_month := EXTRACT(MONTH FROM (timezone('Asia/Jakarta', now())))::INT;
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
        'cap_reached', (v_cap > 0 AND odyssey_get_available_allowance(p_user_uid) = 0),
        'wallet_cap_reached', (v_wallet_cap IS NOT NULL AND odyssey_get_wallet_headroom(p_user_uid) = 0),
        'wallet_headroom', odyssey_get_wallet_headroom(p_user_uid)
    );
END;
$$;
REVOKE ALL ON FUNCTION odyssey_submit_auto_task(BIGINT, TEXT, JSONB) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_submit_auto_task(BIGINT, TEXT, JSONB) TO service_role;

-- 8. Harden odyssey_process_claim with profile FOR UPDATE lock on refund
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
    v_claim RECORD;
BEGIN
    SELECT * INTO v_claim FROM odyssey_claims WHERE id = p_claim_id FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Klaim tidak ditemukan' USING ERRCODE = 'P0002';
    END IF;

    IF v_claim.status != 'PENDING' THEN
        RAISE EXCEPTION 'Klaim sudah diproses sebelumnya' USING ERRCODE = 'P0004';
    END IF;

    IF p_status = 'APPROVED' THEN
        UPDATE odyssey_claims
        SET status = 'APPROVED', admin_notes = p_admin_notes, processed_at = now()
        WHERE id = p_claim_id;

    ELSIF p_status = 'REJECTED' THEN
        PERFORM 1 FROM odyssey_user_profiles WHERE uid = v_claim.user_uid FOR UPDATE;

        UPDATE odyssey_claims
        SET status = 'REJECTED', admin_notes = p_admin_notes, processed_at = now()
        WHERE id = p_claim_id;

        -- 1. Refund to ledger (+amount)
        INSERT INTO odyssey_coin_transactions (user_uid, amount, type, reference_id, description)
        VALUES (v_claim.user_uid, v_claim.coins_redeemed, 'CLAIM_REFUND', p_claim_id::TEXT, 'Pengembalian koin: Klaim ditolak');

        -- 2. Refund balance projection (checked by trg_enforce_wallet_balance_cap if configured)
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

-- 9. Admin RPC to configure per-member wallet_balance_cap safely
CREATE OR REPLACE FUNCTION odyssey_admin_set_wallet_balance_cap(
    p_target_uid TEXT,
    p_admin_uid TEXT,
    p_wallet_cap INT DEFAULT NULL,
    p_reason TEXT DEFAULT NULL
) RETURNS JSONB
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_admin RECORD;
    v_member RECORD;
    v_reserved INT;
    v_old_cap INT;
    v_new_cap INT;
    v_final_reason TEXT;
    v_audit_id UUID;
BEGIN
    IF p_target_uid IS NULL OR trim(p_target_uid) = '' THEN
        RAISE EXCEPTION 'target_uid tidak boleh kosong' USING ERRCODE = 'P0005';
    END IF;
    IF p_admin_uid IS NULL OR trim(p_admin_uid) = '' THEN
        RAISE EXCEPTION 'admin_uid tidak boleh kosong' USING ERRCODE = 'P0005';
    END IF;

    SELECT * INTO v_admin FROM odyssey_user_profiles WHERE uid = p_admin_uid;
    IF NOT FOUND OR v_admin.role NOT IN ('ADMIN', 'GUIDE') THEN
        RAISE EXCEPTION 'Hanya admin keluarga yang dapat mengubah batas saldo wallet' USING ERRCODE = 'P0003';
    END IF;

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

    IF p_wallet_cap IS NOT NULL AND (p_wallet_cap <= 0 OR p_wallet_cap > 100000) THEN
        RAISE EXCEPTION 'wallet_balance_cap harus NULL atau antara 1 dan 100.000' USING ERRCODE = 'P0005';
    END IF;

    v_new_cap := p_wallet_cap;
    v_old_cap := v_member.wallet_balance_cap;

    IF v_new_cap IS NOT NULL THEN
        v_reserved := odyssey_reserved_all_periods(p_target_uid);
        IF (COALESCE(v_member.coins, 0) + v_reserved) > v_new_cap THEN
            RAISE EXCEPTION 'Tidak dapat menetapkan batas wallet %: saldo (% koin) + reservasi aktif (% koin) sudah melebihi batas',
                v_new_cap, COALESCE(v_member.coins, 0), v_reserved
                USING ERRCODE = 'P0029';
        END IF;
    END IF;

    IF v_old_cap IS NOT DISTINCT FROM v_new_cap THEN
        RETURN jsonb_build_object(
            'success', true,
            'changed', false,
            'target_uid', p_target_uid,
            'wallet_balance_cap', v_old_cap
        );
    END IF;

    UPDATE odyssey_user_profiles
    SET wallet_balance_cap = v_new_cap,
        updated_at = timezone('utc'::text, now())
    WHERE uid = p_target_uid;

    v_final_reason := COALESCE(NULLIF(trim(p_reason), ''), 'Perubahan batas maksimal saldo wallet oleh admin');
    INSERT INTO odyssey_cap_audit_logs (
        user_uid, changed_by, old_income_status, new_income_status,
        old_cap, new_cap, old_wallet_cap, new_wallet_cap, reason, created_at
    ) VALUES (
        p_target_uid, p_admin_uid, v_member.income_status, v_member.income_status,
        v_member.monthly_earning_cap, v_member.monthly_earning_cap,
        v_old_cap, v_new_cap, v_final_reason, timezone('utc'::text, now())
    ) RETURNING id INTO v_audit_id;

    RETURN jsonb_build_object(
        'success', true,
        'changed', true,
        'target_uid', p_target_uid,
        'old_wallet_cap', v_old_cap,
        'new_wallet_cap', v_new_cap,
        'audit_id', v_audit_id
    );
END;
$$;
REVOKE ALL ON FUNCTION odyssey_admin_set_wallet_balance_cap(TEXT, TEXT, INT, TEXT) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION odyssey_admin_set_wallet_balance_cap(TEXT, TEXT, INT, TEXT) TO service_role;

-- 10. Bump schema version
INSERT INTO odyssey_schema_version(key, value)
VALUES ('schema_version', '109_per_member_wallet_balance_hard_cap')
ON CONFLICT(key) DO UPDATE SET value = EXCLUDED.value, updated_at = timezone('utc'::text, now());
