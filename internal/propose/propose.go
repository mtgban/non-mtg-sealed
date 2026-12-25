// Package propose adds the store ids found in the price files to the id
// files, or leaves them for review.
package propose

import (
	"fmt"
	"maps"
	"slices"

	"github.com/mtgban/non-mtg-sealed/internal/datastore"
	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

// Answer is one store id and the datastore product the store's prices file
// it under.
type Answer struct {
	StoreID string
	Product datastore.Product
}

// Stats counts what Apply did for one store.
type Stats struct {
	Proposed int // ids written
	Known    int // ids already in the files or ignored
	Reviewed int // ids it left for review
	Unplaced int // answers whose product or id the files do not hold
	Held     int // ids on products when it began
	Priced   int // those of them the answers mention
	// Ignored has a line for each id in ignore.yaml the answers still price:
	// the scraper is wrong, or the reason no longer holds.
	Ignored []string
}

// A store's prices are short when they mention under a quarter of its ids,
// once it has minHeld of them on products. A store sells far from everything
// it lists, so the line is low.
const (
	minHeld     = 20
	shortFactor = 4
)

// Short reports prices that mention so few of the ids on products that the
// scrape likely came back short.
func (s Stats) Short() bool { return s.Held >= minHeld && s.Priced*shortFactor < s.Held }

// Held counts the ids of store on g's products.
func Held(g *idfile.Game, store string) int {
	n := 0
	for _, products := range g.Sets {
		for _, p := range products {
			if p.Identifiers[store] != "" {
				n++
			}
		}
	}
	return n
}

// NowListed has a line for each id of store in ignore.yaml whose name is
// exactly that of a product holding no id of store, in g or by given, which
// may be nil. Scrapers skip an ignored id, so no price says when TCGplayer has
// come to list the product.
func NowListed(g *idfile.Game, store string, given func(ref idfile.Ref, store string) bool) []string {
	free := map[string][]idfile.Ref{}
	for code, products := range g.Sets {
		for name, p := range products {
			ref := idfile.Ref{SetCode: code, Name: name}
			if p.Identifiers[store] == "" && (given == nil || !given(ref, store)) {
				free[name] = append(free[name], ref)
			}
		}
	}
	var out []string
	for _, ig := range g.Ignore {
		if ig.Store == store && len(free[ig.Name]) > 0 {
			out = append(out, fmt.Sprintf("%s %q is ignored, yet named as %s", store, ig.ID, joinRefs(free[ig.Name])))
		}
	}
	return out
}

// Apply adds one store's answers to g, in place. An id already in the files
// is never changed: the scrapers match by it, so their prices repeat it.
func Apply(g *idfile.Game, store string, answers []Answer) Stats {
	byTCG := map[string]idfile.Ref{}    // TCGplayer id -> product
	holds := map[idfile.Ref]string{}    // product -> its id of store
	settled := map[string]bool{}        // ids on a product or ignored
	ignored := map[string]bool{}        // those of them ignored
	inReview := map[string]bool{}       // ids review.yaml lists
	held := map[string]bool{}           // those of them marked hold
	on := map[string][]idfile.Ref{}     // id -> the products it is priced as
	takers := map[idfile.Ref][]string{} // product -> the new ids priced as it alone
	for _, code := range slices.Sorted(maps.Keys(g.Sets)) {
		for name, p := range g.Sets[code] {
			ref := idfile.Ref{SetCode: code, Name: name}
			if id := p.Identifiers[idfile.TCGplayerID]; id != "" {
				byTCG[id] = ref
			}
			if id := p.Identifiers[store]; id != "" {
				holds[ref] = id
				settled[id] = true
			}
		}
	}
	for _, ig := range g.Ignore {
		if ig.Store == store {
			settled[ig.ID] = true
			ignored[ig.ID] = true
		}
	}
	for _, r := range g.Review {
		if r.Store == store {
			inReview[r.ID] = true
			held[r.ID] = r.Hold
		}
	}
	st := Stats{Held: len(holds)}
	for _, a := range answers {
		id, err := idfile.NormID(store, a.StoreID)
		if err != nil {
			st.Unplaced++
			continue
		}
		ref, ok := place(g, byTCG, a.Product)
		if !ok {
			st.Unplaced++
		} else if !slices.Contains(on[id], ref) {
			on[id] = append(on[id], ref)
		}
	}
	ids := slices.SortedFunc(maps.Keys(on), idfile.CompareIDs)
	for _, id := range ids {
		if !settled[id] && len(on[id]) == 1 {
			takers[on[id][0]] = append(takers[on[id][0]], id)
		}
	}

	proposed := map[string]bool{}
	for _, id := range ids {
		if settled[id] {
			st.Known++
			if ignored[id] {
				st.Ignored = append(st.Ignored, fmt.Sprintf("%s %q is ignored, yet priced as %s", store, id, joinRefs(on[id])))
			} else {
				st.Priced++
			}
			continue
		}
		if held[id] {
			continue
		}
		ref := on[id][0]
		others := slices.DeleteFunc(slices.Clone(takers[ref]), func(s string) bool { return s == id })
		var reason string
		switch {
		case len(on[id]) > 1:
			reason = fmt.Sprintf("the store's prices file it under %d products: %s", len(on[id]), joinRefs(on[id]))
		case holds[ref] != "":
			reason = fmt.Sprintf("the store's prices file it under %s, which already has %s %q", ref, store, holds[ref])
		case len(others) > 0:
			reason = fmt.Sprintf("the store's prices file it under %s, as they do %s %s", ref, store, idfile.QuoteAll(others))
		default:
			propose(g, ref, store, id)
			proposed[id] = true
			st.Proposed++
			continue
		}
		if !inReview[id] {
			g.Review = append(g.Review, idfile.Review{Store: store, ID: id, Name: ref.Name, Reason: reason})
			st.Reviewed++
		}
	}
	g.Review = slices.DeleteFunc(g.Review, func(r idfile.Review) bool {
		return r.Store == store && (settled[r.ID] || proposed[r.ID])
	})
	slices.SortStableFunc(g.Review, idfile.CompareReview)
	return st
}

// place finds the product of the files a datastore product is: by TCGplayer
// id, or by set and name for a Magic product or one created here.
func place(g *idfile.Game, byTCG map[string]idfile.Ref, p datastore.Product) (idfile.Ref, bool) {
	if p.TCGplayerID != 0 {
		ref, ok := byTCG[fmt.Sprint(p.TCGplayerID)]
		return ref, ok
	}
	made, ok := g.Sets[p.SetCode][p.Name]
	return idfile.Ref{SetCode: p.SetCode, Name: p.Name}, ok && (g.Name == idfile.Magic || made.Identifiers[idfile.TCGplayerID] == "")
}

func joinRefs(refs []idfile.Ref) string {
	sorted := slices.SortedFunc(slices.Values(refs), func(a, b idfile.Ref) int {
		return slices.Compare([]string{a.SetCode, a.Name}, []string{b.SetCode, b.Name})
	})
	s := sorted[0].String()
	for _, r := range sorted[1:] {
		s += " and " + r.String()
	}
	return s
}

// propose writes id as the product's id of store and adds store to its
// proposed list. It replaces the product's map and list rather than writing
// into ones a caller may share.
func propose(g *idfile.Game, ref idfile.Ref, store, id string) {
	p := g.Sets[ref.SetCode][ref.Name]
	p.Identifiers = maps.Clone(p.Identifiers)
	if p.Identifiers == nil {
		p.Identifiers = map[string]string{}
	}
	p.Identifiers[store] = id
	p.Proposed = append(slices.Clone(p.Proposed), store)
	slices.SortFunc(p.Proposed, func(a, b string) int { return idfile.StoreIndex(a) - idfile.StoreIndex(b) })
	p.Proposed = slices.Compact(p.Proposed)
	g.Sets[ref.SetCode][ref.Name] = p
}
