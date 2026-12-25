-- Refuse rollback while any sign-up records the page that brought it: dropping the column would
-- lose where that trial came from.
DO $$
DECLARE
    in_use bigint;
BEGIN
    SELECT count(*) INTO in_use FROM workspace_onboarding WHERE landing_path IS NOT NULL;
    IF in_use > 0 THEN
        RAISE EXCEPTION 'cannot roll back: % onboarding row(s) record the page a sign-up came '
            'from; preserve it before rollback', in_use;
    END IF;
END
$$;
ALTER TABLE workspace_onboarding DROP COLUMN landing_path;
