package database

import (
	"context"
	"strings"
	"testing"
)

// readerColumns are the only columns the reader may read or write on a table it has no table-wide
// grant on: what finds the page an old helpdesk address of an imported item became, which version an
// article's text is at, which help chat keeps with what it cites, the search a reader makes (it adds
// the words, never reads them back) and the open and contact click recorded on it, and the names of
// an article's author, and the request a visitor sends from a help center (it adds the text, never reads
// it back).
const readerColumns = "agents.display_name SELECT, agents.id SELECT, agents.public_name SELECT, agents.workspace_id SELECT, " +
	"help_center_requests.channel_id INSERT, help_center_requests.confirmed_at SELECT, help_center_requests.created_at SELECT, " +
	"help_center_requests.dedupe_hash SELECT,INSERT, help_center_requests.description INSERT, help_center_requests.email SELECT,INSERT, " +
	"help_center_requests.expires_at SELECT,INSERT, help_center_requests.help_center_id SELECT,INSERT, help_center_requests.id SELECT, " +
	"help_center_requests.locale INSERT, help_center_requests.page_address INSERT, help_center_requests.site_title INSERT, " +
	"help_center_requests.subject INSERT, help_center_requests.workspace_id SELECT,INSERT, " +
	"import_items.entity SELECT, import_items.source SELECT, import_items.source_id SELECT, " +
	"import_items.status SELECT, import_items.target_id SELECT, import_items.updated_at SELECT, " +
	"import_items.workspace_id SELECT, kb_article_versions.article_id SELECT, kb_article_versions.kind SELECT, " +
	"kb_article_versions.version SELECT, kb_article_versions.workspace_id SELECT, " +
	"kb_searches.contacted_at SELECT,UPDATE, kb_searches.created_at SELECT, kb_searches.help_center_id SELECT,INSERT, " +
	"kb_searches.id SELECT, kb_searches.opened_article_id SELECT,UPDATE, kb_searches.query INSERT, " +
	"kb_searches.query_key INSERT, kb_searches.results SELECT,INSERT, kb_searches.workspace_id SELECT,INSERT"

func TestTheHelpCenterReaderReadsOnlyTheLedgerColumnsARedirectNeeds(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `
		SELECT c.relname || '.' || a.attname || ' ' || array_to_string(ARRAY(SELECT p FROM unnest(ARRAY['SELECT',
			'INSERT', 'UPDATE', 'REFERENCES']) p WHERE has_column_privilege($1, c.oid, a.attnum, p)
			AND NOT has_table_privilege($1, c.oid, p)), ',')
		FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema() AND c.relkind IN ('r', 'p', 'v', 'm') AND a.attnum > 0
			AND NOT a.attisdropped AND has_column_privilege($1, c.oid, a.attnum, 'SELECT, INSERT, UPDATE, REFERENCES')
			AND NOT has_table_privilege($1, c.oid, 'SELECT, INSERT, UPDATE, REFERENCES')
		ORDER BY 1`, readerRole(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var column string
		if err := rows.Scan(&column); err != nil {
			t.Fatal(err)
		}
		got = append(got, column)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ", ") != readerColumns {
		t.Fatalf("reader column privileges:\n%s\nwant:\n%s", strings.Join(got, "\n"), readerColumns)
	}
}
