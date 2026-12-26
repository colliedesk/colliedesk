-- How often in a row the write that ends an import job's run was refused. It is counted apart from
-- attempts_without_progress, which every rerun clears by walking the account again, so an end that
-- keeps failing stops the job after a few tries instead of reading the account for ever. An older
-- image ignores the column.
ALTER TABLE import_jobs ADD COLUMN end_failures integer NOT NULL DEFAULT 0;
