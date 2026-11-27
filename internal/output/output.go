// Package output writes outputs/<game>.json, the file datastore-gen reads.
package output

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

// numeric reports whether a store's ids are written as JSON numbers.
func numeric(store string) bool { return store == "mcmId" || store == "cardtraderId" }

// Build is outputs/<game>.json: every product holding an id, keyed by its
// TCGplayer product id. It fails on an unknown store, or on a number
// store's id that is not a positive number.
func Build(g *idfile.Game) ([]byte, error) {
	ids := map[int]map[string][]string{} // product -> store -> ids
	for _, entries := range g.Sets {
		for _, e := range entries {
			for store, list := range e.Identifiers {
				pid := e.TCGplayerProductID
				if !slices.Contains(idfile.Stores, store) {
					return nil, fmt.Errorf("product %d: unknown store %q", pid, store)
				}
				if len(list) == 0 {
					continue
				}
				if ids[pid] == nil {
					ids[pid] = map[string][]string{}
				}
				for _, id := range list {
					if numeric(store) {
						n, err := strconv.Atoi(id)
						if err != nil || n <= 0 {
							return nil, fmt.Errorf("product %d: %s %q is not a positive number", pid, store, id)
						}
						id = strconv.Itoa(n)
					}
					if !slices.Contains(ids[pid][store], id) {
						ids[pid][store] = append(ids[pid][store], id)
					}
				}
			}
		}
	}
	var buf bytes.Buffer
	if len(ids) == 0 {
		return []byte("{}\n"), nil
	}
	_, _ = buf.WriteString("{\n")
	first := true
	for _, pid := range slices.Sorted(maps.Keys(ids)) {
		var lines []string
		for _, store := range idfile.Stores {
			list := ids[pid][store]
			if len(list) == 0 {
				continue
			}
			vals, err := items(pid, store, list)
			if err != nil {
				return nil, err
			}
			lines = append(lines, fmt.Sprintf("    %q: [%s]", store, strings.Join(vals, ", ")))
		}
		if len(lines) == 0 {
			continue
		}
		if !first {
			_, _ = buf.WriteString(",\n")
		}
		first = false
		fmt.Fprintf(&buf, "  \"%d\": {\n%s\n  }", pid, strings.Join(lines, ",\n"))
	}
	_, _ = buf.WriteString("\n}\n")
	if first {
		return []byte("{}\n"), nil
	}
	return buf.Bytes(), nil
}

// items renders one store's ids as sorted JSON values.
func items(pid int, store string, list []string) ([]string, error) {
	if numeric(store) {
		nums := make([]int, 0, len(list))
		for _, id := range list {
			n, err := strconv.Atoi(id)
			if err != nil {
				return nil, fmt.Errorf("product %d: %s %q is not a number", pid, store, id)
			}
			nums = append(nums, n)
		}
		slices.SortFunc(nums, cmp.Compare[int])
		out := make([]string, len(nums))
		for i, n := range nums {
			out[i] = strconv.Itoa(n)
		}
		return out, nil
	}
	sorted := slices.Sorted(slices.Values(list))
	out := make([]string, len(sorted))
	for i, s := range sorted {
		b, err := json.Marshal(s)
		if err != nil {
			return nil, fmt.Errorf("product %d: %s %q: %w", pid, store, s, err)
		}
		out[i] = string(b)
	}
	return out, nil
}
