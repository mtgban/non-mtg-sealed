// Package propose decides what one store's sealed matching answers do to
// the id files: which ids are proposed, taken back or left for review.
package propose

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/mtgban/go-mtgban/mtgban"

	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

// Answer is one store product and the product of ours it was placed on:
// by TCGplayer id when the backend's product has one, else by set and
// name. The embedded SealedMatch.Name stays the store's name.
type Answer struct {
	mtgban.SealedMatch
	TCGplayerID string
	ProductSet  string
	ProductName string
}

// Stats counts what Apply did for one store.
type Stats struct {
	Proposed  int // ids written
	Known     int // ids already in the files or ignored
	Reviewed  int // entries now in review for this store
	Withdrawn int // proposed ids taken back
	// Unwritable counts distinct non-empty store ids the files cannot
	// hold (idfile.NormID refuses them); they are skipped.
	Unwritable int
}

// kind is what an answer does with a store product.
type kind int

const (
	placed kind = iota
	refused
	skipped
)

func kindOf(via mtgban.SealedVia) kind {
	switch via {
	case mtgban.SealedByID, mtgban.SealedByBridge, mtgban.SealedByName:
		return placed
	case mtgban.SealedSkipped:
		return skipped
	}
	return refused
}

// outcome is an answer reduced to what it decides; answers for one id
// that share an outcome agree.
type outcome struct {
	kind kind
	byID bool       // placed through an id the datastore holds
	held bool       // placed on a product of the files, at ref
	ref  idfile.Ref // the product, when held
	// The backend product, when not held: its TCGplayer id, or its set and name.
	tcg, set, pname string
	reason          string // the match's reason, for refused and skipped
	name            string // the store's name for the product
}

func sameDecision(a, b outcome) bool {
	return a.kind == b.kind && a.byID == b.byID && a.held == b.held && a.ref == b.ref &&
		a.tcg == b.tcg && a.set == b.set && a.pname == b.pname
}

// Apply folds one store's answers into g, in place. store is one of
// idfile.StoresFor(g.Name). A proposed id on a product in absent, which the
// datastore does not hold today, is left as it is.
func Apply(g *idfile.Game, store string, answers []Answer, absent map[idfile.Ref]bool) Stats {
	var st Stats
	if !slices.Contains(idfile.StoresFor(g.Name), store) {
		return st
	}
	byTCG := map[string]idfile.Ref{} // TCGplayer id -> product, first as Find answers
	sits := map[string]idfile.Ref{}  // store id -> product holding it
	start := map[idfile.Ref]string{} // product -> its id of store when the run began
	for _, code := range slices.Sorted(maps.Keys(g.Sets)) {
		for _, name := range slices.Sorted(maps.Keys(g.Sets[code])) {
			ref := idfile.Ref{SetCode: code, Name: name}
			ids := g.Sets[code][name].Identifiers
			if id := ids[idfile.TCGplayerID]; id != "" {
				if _, ok := byTCG[id]; !ok {
					byTCG[id] = ref
				}
			}
			if id := ids[store]; id != "" {
				start[ref] = id
				if _, ok := sits[id]; !ok {
					sits[id] = ref
				}
			}
		}
	}
	ignored := map[string]bool{}
	for _, ig := range g.Ignore {
		if ig.Store == store {
			ignored[ig.ID] = true
		}
	}
	earlier := map[string]idfile.Review{}
	for _, r := range g.Review {
		if _, ok := earlier[r.ID]; r.Store == store && !ok {
			earlier[r.ID] = r
		}
	}

	byID := map[string][]outcome{}
	unwritable := map[string]bool{}
	for _, a := range answers {
		// review.yaml cannot hold an id NormID refuses either.
		id, err := idfile.NormID(g.Name, store, a.StoreID)
		if err != nil {
			if a.StoreID != "" {
				unwritable[a.StoreID] = true
			}
			continue
		}
		o := outcome{kind: kindOf(a.Via), name: idfile.CleanText(a.Name)}
		if o.kind == placed {
			o.byID = a.Via == mtgban.SealedByID
			o.ref, o.held = place(g, byTCG, a)
			if !o.held {
				o.tcg, o.set, o.pname = a.TCGplayerID, a.ProductSet, a.ProductName
			}
		} else {
			o.reason = idfile.CleanText(a.Reason)
		}
		byID[id] = append(byID[id], o)
	}

	ids := slices.SortedFunc(maps.Keys(byID), func(a, b string) int { return idfile.CompareIDs(store, a, b) })
	outs := map[string][]outcome{}
	for _, id := range ids {
		outs[id] = distinct(byID[id])
	}
	// The ids placed on each product that it does not hold, held ones among
	// them, so a new id beside another goes to review.
	takers := map[idfile.Ref][]string{}
	for _, id := range ids {
		o := outs[id]
		if _, mapped := sits[id]; mapped || ignored[id] {
			continue
		}
		if len(o) == 1 && o[0].kind == placed && o[0].held && !o[0].byID {
			takers[o[0].ref] = append(takers[o[0].ref], id)
		}
	}

	fresh := map[string]idfile.Review{} // this run's review entries
	for _, id := range ids {
		o := outs[id]
		name := o[0].name
		where, mapped := sits[id]
		if ignored[id] || (mapped && !slices.Contains(g.Sets[where.SetCode][where.Name].Proposed, store)) {
			st.Known++
			continue
		}
		said := describeAll(o)
		if mapped {
			if absent[where] || (len(o) == 1 && o[0].kind == placed && o[0].held && o[0].ref == where) {
				st.Known++
				continue
			}
			withdraw(g, where, store)
			fresh[id] = idfile.Review{
				Store: store, ID: id, Name: name, Hold: true,
				Reason: fmt.Sprintf("taken back from %s, as the store's matching now %s", where, said),
			}
			st.Withdrawn++
			continue
		}
		if r, ok := earlier[id]; ok && r.Hold {
			fresh[id] = r
			continue
		}
		if len(o) == 1 && o[0].kind == skipped {
			continue
		}
		if len(o) == 1 && o[0].kind == placed && o[0].held && !o[0].byID {
			p := o[0].ref
			if had, ok := start[p]; ok {
				fresh[id] = idfile.Review{Store: store, ID: id, Name: name,
					Reason: fmt.Sprintf("the store's matching %s, which already has %s %q", said, store, had)}
				continue
			}
			if others := slices.DeleteFunc(slices.Clone(takers[p]), func(s string) bool { return s == id }); len(others) > 0 {
				fresh[id] = idfile.Review{Store: store, ID: id, Name: name,
					Reason: fmt.Sprintf("the store's matching %s, as it does %s %s", said, store, idfile.QuoteAll(others))}
				continue
			}
			propose(g, p, store, id)
			st.Proposed++
			continue
		}
		switch {
		case len(o) > 1, o[0].kind == placed && !o[0].held:
			fresh[id] = idfile.Review{Store: store, ID: id, Name: name, Reason: "the store's matching " + said}
		case o[0].kind == refused:
			reason := o[0].reason
			if reason == "" {
				reason = "the store's matching refuses it"
			}
			fresh[id] = idfile.Review{Store: store, ID: id, Name: name, Reason: reason}
		default:
			// A store id found by id: the backend should hold none.
			fresh[id] = idfile.Review{Store: store, ID: id, Name: name, Reason: "the store's matching " + said +
				", though every store id was stripped from it before matching: look at how the datastore was read"}
		}
	}

	// What is mapped or ignored now never stays in review.
	now := map[string]bool{}
	for _, products := range g.Sets {
		for _, p := range products {
			if id := p.Identifiers[store]; id != "" {
				now[id] = true
			}
		}
	}
	var rows []idfile.Review
	for _, r := range g.Review {
		if r.Store != store {
			rows = append(rows, r)
			continue
		}
		if _, mentioned := byID[r.ID]; mentioned || now[r.ID] || ignored[r.ID] {
			continue
		}
		rows = append(rows, r)
		st.Reviewed++
	}
	for _, id := range ids {
		r, ok := fresh[id]
		if !ok || now[id] || ignored[id] {
			continue
		}
		rows = append(rows, r)
		st.Reviewed++
	}
	slices.SortStableFunc(rows, idfile.CompareReview)
	g.Review = rows
	st.Unwritable = len(unwritable)
	return st
}

// place finds the product of the files an answer was placed on: by
// TCGplayer id, or by set and name for a product created here.
func place(g *idfile.Game, byTCG map[string]idfile.Ref, a Answer) (idfile.Ref, bool) {
	if a.TCGplayerID != "" {
		ref, ok := byTCG[a.TCGplayerID]
		return ref, ok
	}
	if a.ProductSet == "" && a.ProductName == "" {
		return idfile.Ref{}, false
	}
	p, ok := g.Sets[a.ProductSet][a.ProductName]
	if !ok || p.Identifiers[idfile.TCGplayerID] != "" {
		return idfile.Ref{}, false
	}
	return idfile.Ref{SetCode: a.ProductSet, Name: a.ProductName}, true
}

// A complete store's pull is checked once its ids sit on minKnown
// products; DefaultFloor is the share of them it must mention.
const (
	minKnown     = 20
	DefaultFloor = 75
)

// ShortPull reports answers that mention under floor percent of store's
// ids on products, a sign the catalog came back short; floor 0 checks nothing.
func ShortPull(g *idfile.Game, store string, answers []Answer, floor int) error {
	held := heldIDs(g, store)
	seen := map[string]bool{}
	for _, a := range answers {
		id, err := idfile.NormID(g.Name, store, a.StoreID)
		if err == nil && held[id] {
			seen[id] = true
		}
	}
	if len(held) < minKnown || len(seen)*100 >= len(held)*floor {
		return nil
	}
	return fmt.Errorf("the catalog mentions %d of the %d %s ids on products, under %d%%, so it looks short",
		len(seen), len(held), store, floor)
}

// The most one run may change of a store's ids in a game. A day's catalog
// moves a few; more at once is likelier a fault in the matching.
const (
	maxAdded     = 50
	maxTaken     = 25
	maxTakenPart = 10 // percent of the ids held, past minTaken
	minTaken     = 5
)

// TooMany reports a run whose st changes more of store's ids than a day's
// catalog does; g is the game before it. A store holding fewer than minKnown
// ids may add any number, as a new store's first run does.
func TooMany(g *idfile.Game, store string, st Stats) error {
	held := len(heldIDs(g, store))
	if st.Withdrawn > maxTaken || (st.Withdrawn > minTaken && st.Withdrawn*100 > held*maxTakenPart) {
		return fmt.Errorf("it would take back %d of its %d ids, too many for one run", st.Withdrawn, held)
	}
	if held >= minKnown && st.Proposed > maxAdded {
		return fmt.Errorf("it would add %d ids to its %d, too many for one run", st.Proposed, held)
	}
	return nil
}

// heldIDs are store's ids on the products of g.
func heldIDs(g *idfile.Game, store string) map[string]bool {
	held := map[string]bool{}
	for _, products := range g.Sets {
		for _, p := range products {
			if id := p.Identifiers[store]; id != "" {
				held[id] = true
			}
		}
	}
	return held
}

// distinct sorts one id's outcomes and keeps one per decision, so the
// order answers arrive in does not matter.
func distinct(outs []outcome) []outcome {
	slices.SortFunc(outs, func(a, b outcome) int {
		return cmp.Or(
			cmp.Compare(a.kind, b.kind),
			cmp.Compare(boolInt(!a.held), boolInt(!b.held)),
			strings.Compare(a.ref.SetCode, b.ref.SetCode),
			strings.Compare(a.ref.Name, b.ref.Name),
			strings.Compare(a.tcg, b.tcg),
			strings.Compare(a.set, b.set),
			strings.Compare(a.pname, b.pname),
			cmp.Compare(boolInt(a.byID), boolInt(b.byID)),
			strings.Compare(a.reason, b.reason),
			strings.Compare(a.name, b.name),
		)
	})
	return slices.CompactFunc(outs, sameDecision)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// describeAll says what the matching answers for one id, as a phrase.
func describeAll(outs []outcome) string {
	if len(outs) == 1 {
		return describe(outs[0])
	}
	parts := make([]string, len(outs))
	for i, o := range outs {
		parts[i] = describe(o)
	}
	return fmt.Sprintf("answers it %d ways: %s", len(outs), strings.Join(parts, " and "))
}

func describe(o outcome) string {
	switch o.kind {
	case skipped:
		return withReason("skips it", o.reason)
	case refused:
		return withReason("refuses it", o.reason)
	}
	var s string
	switch {
	case o.held:
		s = "places it on " + o.ref.String()
	case o.tcg != "":
		s = fmt.Sprintf("places it on TCGplayer product %s, which is not in the files", o.tcg)
	case o.set != "" || o.pname != "":
		s = fmt.Sprintf("places it on %s, which is not in the files as a product created here", idfile.Ref{SetCode: o.set, Name: o.pname})
	default:
		s = "places it on a product that is not in the files"
	}
	if o.byID {
		s += " by an id the datastore holds"
	}
	return s
}

func withReason(s, reason string) string {
	if reason == "" {
		return s
	}
	return s + " (" + reason + ")"
}

// withdraw takes store's id and proposed entry off the product at ref,
// removing a created product left with no id. It replaces the product's
// map and list rather than writing into ones a caller may share.
func withdraw(g *idfile.Game, ref idfile.Ref, store string) {
	p := g.Sets[ref.SetCode][ref.Name]
	p.Identifiers = maps.Clone(p.Identifiers)
	delete(p.Identifiers, store)
	if len(p.Identifiers) == 0 {
		delete(g.Sets[ref.SetCode], ref.Name)
		if len(g.Sets[ref.SetCode]) == 0 {
			delete(g.Sets, ref.SetCode)
		}
		return
	}
	p.Proposed = slices.DeleteFunc(slices.Clone(p.Proposed), func(s string) bool { return s == store })
	if len(p.Proposed) == 0 {
		p.Proposed = nil
	}
	g.Sets[ref.SetCode][ref.Name] = p
}

// propose writes id as the product's id of store and adds store to its
// proposed list in store order, replacing them as withdraw does.
func propose(g *idfile.Game, ref idfile.Ref, store, id string) {
	p := g.Sets[ref.SetCode][ref.Name]
	p.Identifiers = maps.Clone(p.Identifiers)
	if p.Identifiers == nil {
		p.Identifiers = map[string]string{}
	}
	p.Identifiers[store] = id
	if !slices.Contains(p.Proposed, store) {
		i := slices.IndexFunc(p.Proposed, func(s string) bool { return idfile.StoreIndex(g.Name, s) > idfile.StoreIndex(g.Name, store) })
		if i < 0 {
			i = len(p.Proposed)
		}
		p.Proposed = slices.Insert(slices.Clone(p.Proposed), i, store)
	}
	g.Sets[ref.SetCode][ref.Name] = p
}
