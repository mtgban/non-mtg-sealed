// Package prices reads the store ids out of the price files bantool
// publishes, one directory per scraper.
package prices

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// Listing is one store id and the datastore product it is priced as.
type Listing struct {
	StoreID   string
	ProductID string // the id of the datastore's sealed entry
}

type file struct {
	Inventory map[string][]entry `json:"inventory"`
	Buylist   map[string][]entry `json:"buylist"`
}

type entry struct {
	OriginalID string `json:"original_id"`
}

// Read returns what the files under dir/retail and dir/buylist price, each
// pair once, sorted. A store with no files prices nothing.
func Read(dir string) ([]Listing, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*", "*.json"))
	if err != nil {
		return nil, err
	}
	found := map[Listing]bool{}
	for _, path := range paths {
		if err := read(path, found); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	return slices.SortedFunc(maps.Keys(found), func(a, b Listing) int {
		return slices.Compare([]string{a.StoreID, a.ProductID}, []string{b.StoreID, b.ProductID})
	}), nil
}

func read(path string, found map[Listing]bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var doc file
	if err := json.NewDecoder(f).Decode(&doc); err != nil {
		return err
	}
	if doc.Inventory == nil && doc.Buylist == nil {
		return errors.New("it holds neither an inventory nor a buylist")
	}
	for _, side := range []map[string][]entry{doc.Inventory, doc.Buylist} {
		for product, entries := range side {
			for _, e := range entries {
				if e.OriginalID != "" {
					found[Listing{StoreID: e.OriginalID, ProductID: product}] = true
				}
			}
		}
	}
	return nil
}
