//go:build integration

package contextdev

import (
	"os"
	"testing"

	"github.com/karust/openserp/core"
	"github.com/karust/openserp/testutil"
)

func TestLiveContextDev(t *testing.T) {
	testutil.RequireIntegration(t)
	if os.Getenv("OPENSERP_CONTEXTDEV_LIVE") != "1" {
		t.Skip("set OPENSERP_CONTEXTDEV_LIVE=1 to send a live request")
	}
	key := testutil.RequireEnv(t, "CONTEXTDEV_API_KEY")
	var engine core.SearchEngine = New(key)
	rows, err := engine.Search(t.Context(), core.Query{Text: "Go documentation", Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 || len(rows) > 3 {
		t.Fatalf("unexpected result count: %d", len(rows))
	}
	for _, row := range rows {
		t.Logf("%d. %q <%q>", row.Rank, row.Title, row.URL)
	}
}
