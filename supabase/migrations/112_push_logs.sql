-- Deduplication log for scheduled push notifications (e.g. daily reminder)
CREATE TABLE IF NOT EXISTS public.odyssey_push_logs (
    id BIGSERIAL PRIMARY KEY,
    uid TEXT NOT NULL,
    notif_type TEXT NOT NULL,
    notif_date DATE NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT timezone('utc'::text, now()),
    UNIQUE (uid, notif_type, notif_date)
);

ALTER TABLE public.odyssey_push_logs ENABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS service_role_all_push_logs ON public.odyssey_push_logs;
CREATE POLICY service_role_all_push_logs ON public.odyssey_push_logs FOR ALL USING (true);
REVOKE ALL ON public.odyssey_push_logs FROM anon, authenticated;
GRANT ALL ON public.odyssey_push_logs TO service_role;
