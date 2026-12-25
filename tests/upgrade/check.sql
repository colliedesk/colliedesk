-- Snapshot and compare for tests/upgrade-test.sh and tests/restore-test.sh. psql runs it after the
-- caller has created and filled the temp table input(kind, a, b, c) and set three settings:
--   upgrade.mode       'snapshot' prints this database's snapshot;
--                      'compare' also fails when it differs from the snapshot given as input
--   upgrade.workspace  '' for the whole database, or one workspace id: then only that workspace's rows
--   upgrade.allow      '' or the input kind of the declared changes to apply ('allow')
-- Input kinds: column (table, columns), rows (table, count, md5), owner (table, workspace, count) are a
-- previous snapshot; allow (table, column) is a declared change; file (storage key, sha256, size) is
-- every file in the attachments directory now; nofiles (no columns) skips the file check.
-- A declared change with column * also lets the table gain rows (a migration queueing work); a table
-- that keeps its name never passes with fewer rows.
--
-- A table's checksum is the md5 of its rows as text, sorted, over the columns of the snapshot it is
-- compared with, so a column a migration adds does not count and a dropped one fails.

SET TimeZone = 'UTC';
SET DateStyle = 'ISO, YMD';
SET IntervalStyle = 'postgres';
SET extra_float_digits = 3;
SET bytea_output = 'hex';

CREATE TEMP TABLE problems (problem text NOT NULL);
CREATE TEMP TABLE output (kind text NOT NULL, a text NOT NULL, b text NOT NULL, c text NOT NULL DEFAULT '');
-- How many tables the help center check below read as each help center's reader, for its Go test.
CREATE TEMP TABLE help_center_checked (help_center_id uuid NOT NULL, tables integer NOT NULL);

DO $check$
DECLARE
    mode text := current_setting('upgrade.mode');
    only_workspace text := current_setting('upgrade.workspace');
    allow_kind text := current_setting('upgrade.allow');
    t record;
    cols text[];
    present text[];
    hashed text[];
    filter text;
    n bigint;
    sum text;
    expected record;
BEGIN
    FOR t IN
        SELECT c.relname AS name,
               array_agg(a.attname::text ORDER BY a.attnum) AS columns,
               bool_or(a.attname = 'workspace_id') AS scoped
        FROM pg_class c
        JOIN pg_namespace ns ON ns.oid = c.relnamespace AND ns.nspname = current_schema()
        JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
        WHERE c.relkind IN ('r', 'p') AND c.relname <> 'schema_migrations'
        GROUP BY c.relname
        ORDER BY c.relname
    LOOP
        IF only_workspace <> '' AND NOT t.scoped AND t.name <> 'workspaces' THEN
            CONTINUE;
        END IF;
        filter := CASE
            WHEN only_workspace = '' THEN 'true'
            WHEN t.name = 'workspaces' THEN format('id = %L::uuid', only_workspace)
            ELSE format('workspace_id = %L::uuid', only_workspace) END;
        IF mode = 'compare' THEN
            SELECT string_to_array(i.b, ',') INTO cols FROM input i WHERE i.kind = 'column' AND i.a = t.name;
            IF cols IS NULL THEN
                -- A table the previous release did not have.
                cols := t.columns;
            END IF;
        ELSE
            cols := t.columns;
        END IF;
        hashed := ARRAY(
            SELECT col FROM unnest(cols) AS col
            WHERE col = ANY (t.columns)
              AND NOT EXISTS (SELECT 1 FROM input i WHERE i.kind = allow_kind AND i.a = t.name AND i.b IN (col, '*')));
        FOR sum IN SELECT col FROM unnest(cols) AS col WHERE NOT (col = ANY (t.columns)) LOOP
            IF NOT EXISTS (SELECT 1 FROM input i WHERE i.kind = allow_kind AND i.a = t.name AND i.b IN (sum, '*')) THEN
                INSERT INTO problems VALUES (format('%s.%s: column is gone and tests/upgrade/allowed-changes.tsv does not declare it', t.name, sum));
            END IF;
        END LOOP;
        EXECUTE format('SELECT count(*), md5(coalesce(string_agg(r, E''\n'' ORDER BY r), '''')) FROM (SELECT ROW(%s)::text AS r FROM %I WHERE %s) s',
                       CASE WHEN cardinality(hashed) = 0 THEN 'NULL' ELSE (SELECT string_agg(quote_ident(col), ', ') FROM unnest(hashed) AS col) END,
                       t.name, filter)
            INTO n, sum;
        -- Each column on its own too, for a table whose declared change leaves the row checksum moot.
        EXECUTE format('SELECT ARRAY[%s] FROM %I WHERE %s',
                       (SELECT string_agg(format('md5(coalesce(string_agg(coalesce(%1$I::text, ''\N''), E''\n'' ORDER BY coalesce(%1$I::text, ''\N'')), ''''))', col), ', ')
                        FROM unnest(t.columns) AS col),
                       t.name, filter)
            INTO present;
        INSERT INTO output VALUES ('column', t.name, array_to_string(t.columns, ','));
        INSERT INTO output VALUES ('rows', t.name, n::text, sum);
        INSERT INTO output SELECT 'colsum', t.name || '.' || col, present[k] FROM unnest(t.columns) WITH ORDINALITY AS u(col, k);
        IF t.scoped THEN
            EXECUTE format('INSERT INTO output SELECT ''owner'', %L, workspace_id::text, count(*)::text FROM %I WHERE %s GROUP BY workspace_id',
                           t.name, t.name, filter);
        END IF;
    END LOOP;

    IF mode = 'compare' THEN
        -- Every table the snapshot had is still here with the same rows.
        FOR expected IN SELECT i.a, i.b, i.c FROM input i WHERE i.kind = 'rows' LOOP
            SELECT o.b, o.c INTO n, sum FROM output o WHERE o.kind = 'rows' AND o.a = expected.a;
            IF NOT FOUND THEN
                IF NOT EXISTS (SELECT 1 FROM input i WHERE i.kind = allow_kind AND i.a = expected.a AND i.b = '*') THEN
                    INSERT INTO problems VALUES (format('%s: table is gone (had %s rows)', expected.a, expected.b));
                END IF;
            ELSIF n <> expected.b::bigint
                  -- A table declared with * may gain rows (a migration queueing work), never lose one.
                  AND NOT (n > expected.b::bigint AND EXISTS (SELECT 1 FROM input i WHERE i.kind = allow_kind AND i.a = expected.a AND i.b = '*')) THEN
                INSERT INTO problems VALUES (format('%s: %s rows, had %s', expected.a, n, expected.b));
            ELSIF NOT EXISTS (SELECT 1 FROM input i WHERE i.kind = allow_kind AND i.a = expected.a) THEN
                IF sum <> expected.c THEN
                    INSERT INTO problems VALUES (format('%s: same %s rows but their content changed', expected.a, n));
                END IF;
            ELSE
                -- A declared change: compare the columns it leaves alone one by one.
                INSERT INTO problems
                SELECT format('%s: same rows but the values of column %s changed', expected.a, split_part(i.a, '.', 2))
                FROM input i JOIN output o ON o.kind = 'colsum' AND o.a = i.a
                WHERE i.kind = 'colsum' AND split_part(i.a, '.', 1) = expected.a AND o.b <> i.b
                  AND NOT EXISTS (SELECT 1 FROM input x WHERE x.kind = allow_kind AND x.a = expected.a AND x.b IN (split_part(i.a, '.', 2), '*'));
            END IF;
        END LOOP;
        -- No row moved from one workspace to another.
        INSERT INTO problems
        SELECT format('%s: workspace %s has %s rows, had %s', coalesce(i.a, o.a), coalesce(i.b, o.b), coalesce(o.c, '0'), coalesce(i.c, '0'))
        FROM (SELECT * FROM input WHERE kind = 'owner') i
        FULL JOIN (SELECT * FROM output WHERE kind = 'owner') o ON o.a = i.a AND o.b = i.b
        WHERE coalesce(i.c, '0') <> coalesce(o.c, '0')
          AND EXISTS (SELECT 1 FROM input x WHERE x.kind = 'column' AND x.a = coalesce(i.a, o.a))
          AND NOT EXISTS (SELECT 1 FROM input x WHERE x.kind = allow_kind AND x.a = coalesce(i.a, o.a) AND x.b = '*');
    END IF;

    -- Every stored file a row points at is there with the bytes the row recorded.
    IF NOT EXISTS (SELECT 1 FROM input WHERE kind = 'nofiles') THEN
        INSERT INTO problems
        SELECT format('attachment %s: %s', a.id,
                      CASE WHEN f.a IS NULL THEN 'file ' || a.storage_key || ' is missing'
                           ELSE 'file ' || a.storage_key || ' has sha256 ' || f.b || ' and ' || f.c || ' bytes, the row says ' || a.sha256 || ' and ' || a.size END)
        FROM attachments a
        LEFT JOIN input f ON f.kind = 'file' AND f.a = a.storage_key
        WHERE (only_workspace = '' OR a.workspace_id = only_workspace::uuid)
          AND (f.a IS NULL OR f.b <> a.sha256 OR f.c <> a.size::text);
        IF to_regclass('mail_image_cache') IS NOT NULL THEN
            INSERT INTO problems
            SELECT format('mail image %s: file %s is %s', m.url_hash, m.storage_key, CASE WHEN f.a IS NULL THEN 'missing' ELSE f.c || ' bytes, the row says ' || m.size END)
            FROM mail_image_cache m
            LEFT JOIN input f ON f.kind = 'file' AND f.a = m.storage_key
            WHERE (only_workspace = '' OR m.workspace_id = only_workspace::uuid)
              AND (f.a IS NULL OR f.c <> m.size::text);
        END IF;
    END IF;
END
$check$;

-- Rows of one workspace never point at rows of another: for every foreign key that does not
-- carry workspace_id itself, the two rows it joins must belong to the same workspace.
DO $isolation$
DECLARE
    fk record;
    leaks bigint;
BEGIN
    FOR fk IN
        SELECT con.conname, child.relname AS child, parent.relname AS parent,
               (SELECT string_agg(format('c.%I = p.%I', ca.attname, pa.attname), ' AND ')
                FROM unnest(con.conkey, con.confkey) AS k(c, p)
                JOIN pg_attribute ca ON ca.attrelid = con.conrelid AND ca.attnum = k.c
                JOIN pg_attribute pa ON pa.attrelid = con.confrelid AND pa.attnum = k.p) AS joins
        FROM pg_constraint con
        JOIN pg_class child ON child.oid = con.conrelid
        JOIN pg_class parent ON parent.oid = con.confrelid
        JOIN pg_namespace ns ON ns.oid = child.relnamespace AND ns.nspname = current_schema()
        WHERE con.contype = 'f'
          AND EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid = con.conrelid AND attname = 'workspace_id' AND NOT attisdropped)
          AND EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid = con.confrelid AND attname = 'workspace_id' AND NOT attisdropped)
          AND NOT EXISTS (SELECT 1 FROM unnest(con.conkey) AS k(c) JOIN pg_attribute a ON a.attrelid = con.conrelid AND a.attnum = k.c
                          WHERE a.attname = 'workspace_id')
    LOOP
        -- One pointer crosses on purpose: a session in a sandbox names the session of the workspace it
        -- copies that it was opened from, its way back. Only to that workspace.
        EXECUTE format('SELECT count(*) FROM %I c JOIN %I p ON %s WHERE c.workspace_id <> p.workspace_id', fk.child, fk.parent, fk.joins)
            || CASE WHEN fk.conname = 'sessions_opened_from_session_id_fkey'
                    THEN ' AND NOT EXISTS (SELECT 1 FROM workspaces w WHERE w.id = c.workspace_id AND w.sandbox_of = p.workspace_id)'
                    ELSE '' END INTO leaks;
        IF leaks > 0 THEN
            INSERT INTO problems VALUES (format('%s: %s rows of %s point at a row of %s in another workspace', fk.conname, leaks, fk.child, fk.parent));
        END IF;
    END LOOP;
    -- Row-level security stays on, and forced, for every table that holds workspace rows.
    INSERT INTO problems
    SELECT format('%s: row-level security is %s', c.relname, CASE WHEN NOT c.relrowsecurity THEN 'off' ELSE 'not forced' END)
    FROM pg_class c
    JOIN pg_namespace ns ON ns.oid = c.relnamespace AND ns.nspname = current_schema()
    WHERE c.relkind IN ('r', 'p')
      AND EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid = c.oid AND attname = 'workspace_id' AND NOT attisdropped)
      AND NOT (c.relrowsecurity AND c.relforcerowsecurity);
END
$isolation$;

-- What the request role reads in each workspace: every row of that workspace and none of another,
-- in every table with workspace_id and in workspaces. This reads through the policies themselves,
-- so a policy or grant that opens another workspace fails here even when the flags above are on.
DO $policies$
DECLARE
    app_role text;
    w record;
    t record;
    own bigint;
    seen_own bigint;
    seen_other bigint;
    key text;
BEGIN
    SELECT roles[1]::text INTO app_role FROM pg_policies
        WHERE schemaname = current_schema() AND tablename = 'workspaces' AND policyname = 'workspace_isolation';
    IF app_role IS NULL THEN
        INSERT INTO problems VALUES ('workspaces: the workspace_isolation policy is gone');
        RETURN;
    END IF;
    FOR w IN SELECT id FROM workspaces ORDER BY id LOOP
        FOR t IN
            SELECT c.relname AS name FROM pg_class c
            JOIN pg_namespace ns ON ns.oid = c.relnamespace AND ns.nspname = current_schema()
            WHERE c.relkind IN ('r', 'p')
              AND (c.relname = 'workspaces' OR EXISTS (
                  SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'workspace_id' AND NOT a.attisdropped))
            ORDER BY c.relname
        LOOP
            key := CASE WHEN t.name = 'workspaces' THEN 'id' ELSE 'workspace_id' END;
            EXECUTE format('SELECT count(*) FROM %I WHERE %I = %L', t.name, key, w.id) INTO own;
            IF NOT has_table_privilege(app_role, format('%I', t.name), 'SELECT') THEN
                CONTINUE;
            END IF;
            PERFORM set_config('app.workspace_id', w.id::text, true);
            EXECUTE format('SET LOCAL ROLE %I', app_role);
            EXECUTE format('SELECT count(*) FILTER (WHERE %1$I = %2$L), count(*) FILTER (WHERE %1$I IS DISTINCT FROM %2$L) FROM %3$I',
                           key, w.id, t.name)
                INTO seen_own, seen_other;
            RESET ROLE;
            PERFORM set_config('app.workspace_id', '', true);
            IF seen_other > 0 THEN
                INSERT INTO problems VALUES (format('%s: the request role in workspace %s reads %s rows of other workspaces', t.name, w.id, seen_other));
            END IF;
            IF seen_own <> own THEN
                INSERT INTO problems VALUES (format('%s: the request role in workspace %s reads %s of its %s rows', t.name, w.id, seen_own, own));
            END IF;
        END LOOP;
    END LOOP;
END
$policies$;

-- What the help center reader reads on each help center: on every table with a help_center_isolation
-- policy, every row that help center shows and no other row, of its workspace or of another. What a
-- help center shows is worked out here from the tables, as the owner, the way the migrations define
-- it: the collections under the top-level ones placed on it (found through parent_id), the articles
-- that live in or are listed in one of them, and the rows that hang off those. A table new to the
-- reader fails until this block says what it shows. Skipped before the reader exists
-- (20261122081247-help-center-row-security).
DO $help_centers$
DECLARE
    only_workspace text := current_setting('upgrade.workspace');
    h record;
    t record;
    collections uuid[];
    articles uuid[];
    media uuid[];
    authors uuid[];
    shows text;
    own bigint;
    seen bigint;
    hidden bigint;
    foreign_rows bigint;
    tables integer;
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_policies WHERE schemaname = current_schema() AND tablename = 'kb_articles'
                   AND policyname = 'help_center_isolation') THEN
        RETURN;
    END IF;
    FOR h IN SELECT id, workspace_id FROM help_centers
             WHERE only_workspace = '' OR workspace_id = only_workspace::uuid ORDER BY workspace_id, id LOOP
        -- Each collection's top found from parent_id, not from top_collection_id (what the policy
        -- reads), so a wrong top fails here: the collection where its parents end, or itself in a loop.
        collections := ARRAY(
            WITH RECURSIVE up(id, at, path) AS (
                SELECT c.id, c.id, ARRAY[c.id] FROM kb_collections c WHERE c.workspace_id = h.workspace_id
                UNION ALL
                SELECT u.id, p.parent_id, u.path || p.parent_id FROM up u
                JOIN kb_collections p ON p.workspace_id = h.workspace_id AND p.id = u.at
                WHERE p.parent_id IS NOT NULL AND NOT p.parent_id = ANY (u.path)
            ), tops AS (
                SELECT u.id, u.at AS top FROM up u
                JOIN kb_collections c ON c.workspace_id = h.workspace_id AND c.id = u.at AND c.parent_id IS NULL
            )
            SELECT c.id FROM kb_collections c LEFT JOIN tops o ON o.id = c.id
            WHERE c.workspace_id = h.workspace_id
              AND COALESCE(o.top, c.id) IN (SELECT p.collection_id FROM kb_collection_help_centers p
                                            WHERE p.workspace_id = h.workspace_id AND p.help_center_id = h.id));
        articles := ARRAY(
            SELECT a.id FROM kb_articles a
            WHERE a.workspace_id = h.workspace_id
              AND (a.collection_id = ANY (collections)
                   OR a.id IN (SELECT x.article_id FROM kb_article_collections x
                               WHERE x.workspace_id = h.workspace_id AND x.collection_id = ANY (collections))));
        media := ARRAY(
            SELECT m.media_id FROM kb_article_media m WHERE m.workspace_id = h.workspace_id AND m.article_id = ANY (articles)
            UNION SELECT f.media_id FROM kb_article_attachments f WHERE f.workspace_id = h.workspace_id AND f.article_id = ANY (articles)
            UNION SELECT c.logo_media_id FROM help_centers c WHERE c.id = h.id AND c.logo_media_id IS NOT NULL
            UNION SELECT c.favicon_media_id FROM help_centers c WHERE c.id = h.id AND c.favicon_media_id IS NOT NULL);
        authors := ARRAY(
            SELECT a.author_agent_id FROM kb_articles a
            WHERE a.workspace_id = h.workspace_id AND a.id = ANY (articles) AND a.author_agent_id IS NOT NULL);
        tables := 0;
        FOR t IN
            SELECT p.tablename::text AS name, p.roles[1]::text AS reader,
                   array_agg(a.attname::text) AS columns
            FROM pg_policies p
            JOIN pg_class c ON c.relname = p.tablename AND c.relnamespace = current_schema()::regnamespace
            JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
            WHERE p.schemaname = current_schema() AND p.policyname = 'help_center_isolation'
            GROUP BY p.tablename, p.roles[1]
            ORDER BY p.tablename
        LOOP
            -- The rows of this help center's workspace the table shows on it.
            shows := CASE
                WHEN t.name = 'help_centers' THEN format('id = %L::uuid', h.id)
                WHEN t.name = 'kb_collections' THEN format('id = ANY (%L::uuid[])', collections)
                WHEN t.name = 'kb_articles' THEN format('id = ANY (%L::uuid[])', articles)
                WHEN t.name = 'kb_media' THEN format('id = ANY (%L::uuid[])', media)
                WHEN t.name = 'agents' THEN format('id = ANY (%L::uuid[])', authors)
                WHEN t.name = 'import_items' THEN format('target_id = ANY (%L::uuid[])', articles || collections)
                WHEN t.name IN ('kb_collection_translations', 'kb_article_collections')
                    THEN format('collection_id = ANY (%L::uuid[])', collections)
                WHEN t.name = 'help_center_request_files'
                    THEN format('request_id IN (SELECT r.id FROM help_center_requests r WHERE r.help_center_id = %L::uuid)', h.id)
                WHEN 'help_center_id' = ANY (t.columns) THEN format('help_center_id = %L::uuid', h.id)
                WHEN 'article_id' = ANY (t.columns) THEN format('article_id = ANY (%L::uuid[])', articles)
                WHEN 'kb_article_id' = ANY (t.columns) THEN format('kb_article_id = ANY (%L::uuid[])', articles)
                END;
            IF shows IS NULL THEN
                INSERT INTO problems SELECT format('%s: tests/upgrade/check.sql does not say which rows a help center reads there; add the table to its help center check', t.name)
                WHERE NOT EXISTS (SELECT 1 FROM problems WHERE problem LIKE t.name || ': tests/upgrade/check.sql %');
                CONTINUE;
            END IF;
            EXECUTE format('SELECT count(*) FROM %I WHERE workspace_id = %L AND %s', t.name, h.workspace_id, shows) INTO own;
            PERFORM set_config('app.workspace_id', h.workspace_id::text, true);
            PERFORM set_config('app.help_center_id', h.id::text, true);
            EXECUTE format('SET LOCAL ROLE %I', t.reader);
            EXECUTE format('SELECT count(*) FILTER (WHERE workspace_id = %1$L AND (%2$s)),
                                   count(*) FILTER (WHERE workspace_id = %1$L AND (%2$s) IS NOT TRUE),
                                   count(*) FILTER (WHERE workspace_id IS DISTINCT FROM %1$L)
                            FROM %3$I', h.workspace_id, shows, t.name)
                INTO seen, hidden, foreign_rows;
            RESET ROLE;
            PERFORM set_config('app.workspace_id', '', true);
            PERFORM set_config('app.help_center_id', '', true);
            tables := tables + 1;
            IF foreign_rows > 0 THEN
                INSERT INTO problems VALUES (format('%s: the reader of help center %s reads %s rows of other workspaces', t.name, h.id, foreign_rows));
            END IF;
            IF hidden > 0 THEN
                INSERT INTO problems VALUES (format('%s: the reader of help center %s reads %s rows of its workspace that the help center does not show', t.name, h.id, hidden));
            END IF;
            IF seen <> own THEN
                INSERT INTO problems VALUES (format('%s: the reader of help center %s reads %s of the %s rows the help center shows', t.name, h.id, seen, own));
            END IF;
        END LOOP;
        INSERT INTO help_center_checked VALUES (h.id, tables);
    END LOOP;
END
$help_centers$;

\pset format unaligned
\pset tuples_only on
\pset fieldsep '\t'
SELECT 'problem', problem FROM problems ORDER BY problem;
SELECT kind, a, b, c FROM output ORDER BY kind, a, b;
DO $fail$
BEGIN
    IF EXISTS (SELECT 1 FROM problems) THEN
        RAISE EXCEPTION 'upgrade check failed: % problems', (SELECT count(*) FROM problems);
    END IF;
END
$fail$;
