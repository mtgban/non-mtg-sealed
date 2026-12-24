package output

import (
	"fmt"
	"strings"

	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

// ignoredKey names the section of an output file that holds the ids of
// ignore.yaml. It stands beside the set codes, or Magic's uuids.
const ignoredKey = "ignored"

// ignored is that section: identifier name, then each id with the store's
// name for the product, identifier names in file order and ids in the order
// ignore.yaml keeps. It is "" when nothing is ignored.
func ignored(g *idfile.Game) (string, error) {
	lines := map[string][]string{}
	for _, ig := range g.Ignore {
		id, err := idfile.NormID(ig.Store, ig.ID)
		if err != nil {
			return "", fmt.Errorf("ignored %s %q: %w", ig.Store, ig.ID, err)
		}
		lines[ig.Store] = append(lines[ig.Store], "      "+quote(id)+": "+quote(ig.Name))
	}
	var stores []string
	for _, store := range idfile.Stores {
		if len(lines[store]) > 0 {
			stores = append(stores, "    "+quote(store)+": {\n"+strings.Join(lines[store], ",\n")+"\n    }")
		}
	}
	if len(stores) == 0 {
		return "", nil
	}
	return "  " + quote(ignoredKey) + ": {\n" + strings.Join(stores, ",\n") + "\n  }", nil
}
