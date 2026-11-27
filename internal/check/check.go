// Package check keeps the id files in step with the datastore and holds
// them to the rules a person's or a tool's edit must not break.
package check

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/mtgban/non-mtg-sealed/internal/datastore"
	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

// Report counts what Sync changed.
type Report struct {
	Added   int   // products new to the files
	Renamed int   // names rewritten from the datastore
	Moved   int   // entries moved to another set's file
	Gone    []int // product ids the datastore no longer lists, kept as they are
}

// Sync brings g in line with the datastore's products, in place.
// Entries are matched by TCGplayer product id only; ids are never touched.
func Sync(g *idfile.Game, products []datastore.Product) Report {
	var r Report
	if g.Sets == nil {
		g.Sets = map[string][]idfile.Entry{}
	}
	where := map[int]string{} // product id -> set holding its first entry
	for _, code := range slices.Sorted(maps.Keys(g.Sets)) {
		for _, e := range g.Sets[code] {
			if _, ok := where[e.TCGplayerProductID]; !ok {
				where[e.TCGplayerProductID] = code
			}
		}
	}
	listed := map[int]bool{}
	for _, p := range products {
		if listed[p.TCGplayerID] {
			continue
		}
		listed[p.TCGplayerID] = true
		old, found := where[p.TCGplayerID]
		if !found {
			g.Sets[p.SetCode] = append(g.Sets[p.SetCode], idfile.Entry{TCGplayerProductID: p.TCGplayerID, Name: p.Name})
			where[p.TCGplayerID] = p.SetCode
			r.Added++
			continue
		}
		entries := g.Sets[old]
		i := slices.IndexFunc(entries, func(e idfile.Entry) bool { return e.TCGplayerProductID == p.TCGplayerID })
		e := entries[i]
		if e.Name != p.Name {
			e.Name = p.Name
			r.Renamed++
		}
		if old == p.SetCode {
			entries[i] = e
			continue
		}
		if rest := slices.Delete(entries, i, i+1); len(rest) == 0 {
			delete(g.Sets, old)
		} else {
			g.Sets[old] = rest
		}
		g.Sets[p.SetCode] = append(g.Sets[p.SetCode], e)
		where[p.TCGplayerID] = p.SetCode
		r.Moved++
	}
	for id := range where {
		if !listed[id] {
			r.Gone = append(r.Gone, id)
		}
	}
	slices.Sort(r.Gone)
	return r
}

// Verify returns every rule g breaks, one line each, sorted; empty is clean.
func Verify(g *idfile.Game) []string {
	var out []string
	count := map[int]int{}
	setsOf := map[int][]string{}            // product id -> set codes holding a copy, sorted
	owners := map[string]map[string][]int{} // store -> id -> product ids
	for _, code := range slices.Sorted(maps.Keys(g.Sets)) {
		for _, e := range g.Sets[code] {
			pid := e.TCGplayerProductID
			count[pid]++
			setsOf[pid] = append(setsOf[pid], code)
			if pid <= 0 {
				out = append(out, fmt.Sprintf("product %d (set %q) has no valid TCGplayer product id", pid, code))
			}
			for store, ids := range e.Identifiers {
				if !slices.Contains(idfile.Stores, store) {
					out = append(out, fmt.Sprintf("product %d has ids for unknown store %q", pid, store))
					continue
				}
				for _, id := range ids {
					if id == "" {
						out = append(out, fmt.Sprintf("product %d has an empty %s id", pid, store))
						continue
					}
					if owners[store] == nil {
						owners[store] = map[string][]int{}
					}
					if !slices.Contains(owners[store][id], pid) {
						owners[store][id] = append(owners[store][id], pid)
					}
				}
			}
			for _, s := range e.Proposed {
				switch {
				case !slices.Contains(idfile.Stores, s):
					out = append(out, fmt.Sprintf("product %d proposes unknown store %q", pid, s))
				case len(e.Identifiers[s]) == 0:
					out = append(out, fmt.Sprintf("product %d proposes %s but has no %s ids", pid, s, s))
				}
			}
		}
	}
	for pid, n := range count {
		if n > 1 {
			out = append(out, fmt.Sprintf("product %d appears %d times, in sets %s", pid, n, strings.Join(setsOf[pid], ", ")))
		}
	}
	for store, byID := range owners {
		for id, pids := range byID {
			if len(pids) > 1 {
				slices.Sort(pids)
				out = append(out, fmt.Sprintf("products %s share %s %q", joinInts(pids), store, id))
			}
		}
	}
	out = append(out, verifyIgnore(g, owners)...)
	slices.Sort(out)
	return out
}

func verifyIgnore(g *idfile.Game, owners map[string]map[string][]int) []string {
	var out []string
	seen := map[[2]string]int{} // store and id -> entries listing them
	for _, ig := range g.Ignore {
		key := [2]string{ig.Store, ig.ID}
		if seen[key]++; seen[key] == 2 {
			out = append(out, fmt.Sprintf("ignore.yaml lists %s %q more than once", ig.Store, ig.ID))
		}
		var missing []string
		if ig.Store == "" {
			missing = append(missing, "store")
		}
		if ig.ID == "" {
			missing = append(missing, "id")
		}
		if ig.Reason == "" {
			missing = append(missing, "reason")
		}
		if len(missing) > 0 {
			out = append(out, fmt.Sprintf("ignored entry (store %q, id %q) lacks its %s", ig.Store, ig.ID, strings.Join(missing, ", ")))
		}
		if ig.Store != "" && !slices.Contains(idfile.Stores, ig.Store) {
			out = append(out, fmt.Sprintf("ignored entry (store %q, id %q) names an unknown store", ig.Store, ig.ID))
			continue
		}
		for _, pid := range owners[ig.Store][ig.ID] {
			out = append(out, fmt.Sprintf("product %d has %s %q that is also in ignore.yaml", pid, ig.Store, ig.ID))
		}
	}
	return out
}

func joinInts(ids []int) string {
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = strconv.Itoa(id)
	}
	return strings.Join(s, ", ")
}
