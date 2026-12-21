// Command example runs one public search only after explicit provider selection.
package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/karust/openserp/contextdev"
	"github.com/karust/openserp/core"
)

func selectedKey(args []string) (string, bool) {
	if len(args) == 1 && args[0] == "contextdev" {
		return "", true
	}
	if len(args) == 2 && args[0] == "contextdev" && args[1] == "--with-key" {
		key := strings.TrimSpace(os.Getenv("CONTEXTDEV_API_KEY"))
		return key, key != ""
	}
	return "", false
}

func main() {
	key, ok := selectedKey(os.Args[1:])
	if !ok {
		fmt.Fprintln(os.Stderr, "No query sent. Use contextdev for anonymous search, or contextdev --with-key with CONTEXTDEV_API_KEY set (may consume credits).")
		if len(os.Args) > 1 {
			os.Exit(1)
		}
		return
	}
	var engine core.SearchEngine = contextdev.New(key)
	rows, err := engine.Search(context.Background(), core.Query{Text: "Go documentation", Limit: 3})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("%d sources from %s\n", len(rows), engine.Name())
	for _, row := range rows {
		fmt.Printf("%d. %q <%q>\n", row.Rank, row.Title, row.URL)
	}
}
