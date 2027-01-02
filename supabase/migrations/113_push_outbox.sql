-- Push notification outbox: guarantees notifications even for direct SQL/RPC actions
CREATE TABLE IF NOT EXISTS public.odyssey_push_outbox (
    id BIGSERIAL PRIMARY KEY,
    uid TEXT NOT NULL,
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    url TEXT NOT NULL DEFAULT '/#/',
    source_event TEXT NOT NULL,
    dedupe_key TEXT UNIQUE,
    sent_at TIMESTAMPTZ,
    attempts INT NOT NULL DEFAULT 0,
    last_error TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT timezone('utc'::text, now())
);

CREATE INDEX IF NOT EXISTS idx_push_outbox_pending ON public.odyssey_push_outbox (id) WHERE sent_at IS NULL;

ALTER TABLE public.odyssey_push_outbox ENABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS service_role_all_push_outbox ON public.odyssey_push_outbox;
CREATE POLICY service_role_all_push_outbox ON public.odyssey_push_outbox FOR ALL USING (true);
REVOKE ALL ON public.odyssey_push_outbox FROM anon, authenticated;
GRANT ALL ON public.odyssey_push_outbox TO service_role;

-- Trigger 1: queue notification whenever an active task is inserted
CREATE OR REPLACE FUNCTION public.odyssey_enqueue_task_push()
RETURNS TRIGGER
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_today DATE;
    v_title TEXT;
    v_body TEXT;
    v_uid TEXT;
BEGIN
    IF NOT COALESCE(NEW.is_active, FALSE) THEN
        RETURN NEW;
    END IF;

    v_today := (now() AT TIME ZONE 'Asia/Jakarta')::DATE;
    v_title := CASE
        WHEN NEW.active_date IS NOT NULL AND NEW.active_date != v_today THEN 'Tugas Baru Dijadwalkan 📅'
        ELSE 'Tugas Baru Tersedia! 🎯'
    END;
    v_body := trim(COALESCE(NEW.title, 'Tugas Baru'));
    IF COALESCE(NEW.reward_coins, 0) > 0 THEN
        v_body := v_body || ' (+' || NEW.reward_coins || ' Koin)';
    END IF;
    IF NEW.active_date IS NOT NULL AND NEW.active_date != v_today THEN
        v_body := v_body || ' • ' || to_char(NEW.active_date, 'YYYY-MM-DD');
    END IF;

    IF upper(COALESCE(NEW.target_scope, '')) = 'USER' AND trim(COALESCE(NEW.target_user_uid, '')) != '' THEN
        INSERT INTO public.odyssey_push_outbox (uid, title, body, url, source_event, dedupe_key)
        VALUES (
            trim(NEW.target_user_uid),
            v_title,
            v_body,
            '/#/',
            'TASK_CREATED',
            'task:' || NEW.id || ':' || trim(NEW.target_user_uid)
        )
        ON CONFLICT (dedupe_key) DO NOTHING;
    ELSE
        FOR v_uid IN
            SELECT uid FROM public.odyssey_user_profiles
            WHERE family_id = NEW.family_id AND is_active = TRUE AND role = 'MEMBER'
        LOOP
            INSERT INTO public.odyssey_push_outbox (uid, title, body, url, source_event, dedupe_key)
            VALUES (
                v_uid,
                v_title,
                v_body,
                '/#/',
                'TASK_CREATED',
                'task:' || NEW.id || ':' || v_uid
            )
            ON CONFLICT (dedupe_key) DO NOTHING;
        END LOOP;
    END IF;

    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_odyssey_task_push_outbox ON public.odyssey_tasks;
CREATE TRIGGER trg_odyssey_task_push_outbox
AFTER INSERT ON public.odyssey_tasks
FOR EACH ROW
EXECUTE FUNCTION public.odyssey_enqueue_task_push();

-- Trigger 2: queue notification whenever a submission is APPROVED or REJECTED
CREATE OR REPLACE FUNCTION public.odyssey_enqueue_submission_push()
RETURNS TRIGGER
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
DECLARE
    v_task_title TEXT;
    v_title TEXT;
    v_body TEXT;
    v_notes TEXT;
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.status IS NOT DISTINCT FROM NEW.status THEN
        RETURN NEW;
    END IF;
    IF NEW.status NOT IN ('APPROVED', 'REJECTED') THEN
        RETURN NEW;
    END IF;

    SELECT COALESCE(NULLIF(trim(title), ''), 'Tugas') INTO v_task_title
    FROM public.odyssey_tasks WHERE id = NEW.task_id;
    IF v_task_title IS NULL THEN
        v_task_title := 'Tugas';
    END IF;

    IF NEW.status = 'APPROVED' THEN
        v_title := 'Tugas Disetujui! 🎉';
        IF COALESCE(NEW.coins_earned, 0) > 0 THEN
            v_body := v_task_title || ' disetujui (+' || NEW.coins_earned || ' Koin).';
        ELSE
            v_body := v_task_title || ' telah disetujui admin.';
        END IF;
    ELSE
        v_title := 'Perlu Revisi 🔄';
        v_notes := trim(COALESCE(NEW.admin_notes, ''));
        IF v_notes != '' THEN
            IF length(v_notes) > 140 THEN
                v_notes := left(v_notes, 140) || '…';
            END IF;
            v_body := v_task_title || ': ' || v_notes;
        ELSE
            v_body := v_task_title || ' perlu diperbaiki. Cek catatan revisi dari admin.';
        END IF;
    END IF;

    INSERT INTO public.odyssey_push_outbox (uid, title, body, url, source_event, dedupe_key)
    VALUES (
        NEW.user_uid,
        v_title,
        v_body,
        '/#/',
        'SUBMISSION_' || NEW.status,
        'sub:' || NEW.id || ':' || NEW.status || ':' || COALESCE(NEW.submission_version, 1)
    )
    ON CONFLICT (dedupe_key) DO NOTHING;

    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_odyssey_submission_push_outbox ON public.odyssey_task_submissions;
CREATE TRIGGER trg_odyssey_submission_push_outbox
AFTER UPDATE OF status ON public.odyssey_task_submissions
FOR EACH ROW
EXECUTE FUNCTION public.odyssey_enqueue_submission_push();

-- Backfill the 2 missed notifications from today (Task 904 & Approved sub_470)
INSERT INTO public.odyssey_push_outbox (uid, title, body, url, source_event, dedupe_key)
VALUES
  (
    'usr_1788196798_d46e4385da497091',
    'Tugas Disetujui! 🎉',
    'Endorsement Daster: Promo Tahun Baru — Ganti Tahun, Ganti Daster! disetujui (+75 Koin).',
    '/#/',
    'SUBMISSION_APPROVED',
    'sub:470:APPROVED:1'
  ),
  (
    'usr_1788196798_d46e4385da497091',
    'Tugas Baru Tersedia! 🎯',
    'Endorsement Baju Sekolah: Game Tatap-Tatapan Low-Angle (HP di Lantai) (+80 Koin)',
    '/#/',
    'TASK_CREATED',
    'task:904:usr_1788196798_d46e4385da497091'
  )
ON CONFLICT (dedupe_key) DO NOTHING;
