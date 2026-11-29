package freshdesk_test

import (
	"context"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
)

// An AI backtest replaying a ticket "as of then" reads an article only when its updated_at is not after
// the reply (docs/internals/ai-retrieval.md, point 5). An import must therefore leave every article and
// translation at the time it was last edited in Freshdesk, through its files, images and link rewrite,
// or every replay after an import would find no article at all.
func TestImportedArticlesKeepTheirFreshdeskEditTimeForBacktests(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.fake.fileBody["kb-8001"] = "part,count\nscrew,4\n"
	env.withArticleFiles(map[string]any{"id": 1.0, "name": "Parts.csv", "content_type": "text/csv", "size": 18.0, "attachment_url": env.fake.files.URL + "/kb-8001"})
	if report := env.mustRun(t); report.Status != freshdesk.StatusOK {
		t.Fatalf("status=%s failures=%+v", report.Status, report.Failures)
	}
	var articles, moved int
	if err := env.pool.QueryRow(context.Background(), `SELECT count(*), count(*) FILTER (WHERE a.updated_at IS DISTINCT FROM i.source_updated_at)
		FROM kb_articles a JOIN import_items i ON i.workspace_id=a.workspace_id AND i.target_id=a.id AND i.entity='kb_article'
		WHERE a.workspace_id=$1`, env.workspaceID).Scan(&articles, &moved); err != nil {
		t.Fatal(err)
	}
	if articles == 0 || moved != 0 {
		t.Fatalf("%d of %d imported articles moved away from their Freshdesk edit time", moved, articles)
	}
	if err := env.pool.QueryRow(context.Background(), `SELECT count(*) FROM kb_article_translations t JOIN import_items i ON i.workspace_id=t.workspace_id AND i.entity='kb_translation'
		AND i.target_id=t.article_id WHERE t.workspace_id=$1 AND t.updated_at > now() - interval '1 hour' AND i.source_updated_at < now() - interval '1 hour'`, env.workspaceID).Scan(&moved); err != nil {
		t.Fatal(err)
	}
	if moved != 0 {
		t.Fatalf("%d imported translations carry the import's time", moved)
	}
}
