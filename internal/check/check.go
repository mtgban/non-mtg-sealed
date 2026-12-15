// Package check keeps the id files in step with the datastore and holds
// them to the rules a person's or a tool's edit must not break.
package check

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/mtgban/non-mtg-sealed/internal/datastore"
	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

// Report says what Sync changed and what it found.
type Report struct {
	Added    int          // products new to the files
	Renamed  int          // names rewritten from the datastore
	Moved    int          // products moved to another set's file
	Adopted  []idfile.Ref // created products that took the TCGplayer id listed under their name
	Suffixed []idfile.Ref // products that took "<name> [<id>]" this run, their name being held
	Gone     []string     // TCGplayer ids the datastore no longer lists, kept as they are
	NoSet    []idfile.Ref // created products whose set the datastore lists no product of
	Unknown  []idfile.Ref // datastore products with no TCGplayer id that match no product
}

// placing is a product Sync is putting under a set and name.
type placing struct {
	id      string // its TCGplayer id
	set     string
	name    string // the datastore's name for it
	product idfile.Product
	from    *idfile.Ref // where it was, nil for a new product
}

// Sync brings g in line with the datastore's products, in place. Products
// are matched by TCGplayer id, and a created product by set and name; ids
// are never touched but for the one a created product adopts.
func Sync(g *idfile.Game, products []datastore.Product) Report {
	var r Report
	if g.Sets == nil {
		g.Sets = map[string]map[string]idfile.Product{}
	}
	where := map[string]idfile.Ref{} // TCGplayer id -> product, first as Find answers
	for _, code := range slices.Sorted(maps.Keys(g.Sets)) {
		for _, name := range slices.Sorted(maps.Keys(g.Sets[code])) {
			id := g.Sets[code][name].Identifiers[idfile.TCGplayerID]
			if _, ok := where[id]; id != "" && !ok {
				where[id] = idfile.Ref{SetCode: code, Name: name}
			}
		}
	}
	listed := map[string]bool{}
	dsSets := map[string]bool{}
	var pending []placing
	// Products that change place leave first, so a swap of two names or a
	// name vacated this run is free for the product taking it.
	for _, p := range products {
		dsSets[p.SetCode] = true
		if p.TCGplayerID == 0 {
			if q, ok := g.Sets[p.SetCode][p.Name]; !ok || q.Identifiers[idfile.TCGplayerID] != "" {
				r.Unknown = append(r.Unknown, idfile.Ref{SetCode: p.SetCode, Name: p.Name})
			}
			continue
		}
		id := strconv.Itoa(p.TCGplayerID)
		if listed[id] {
			continue
		}
		listed[id] = true
		at, found := where[id]
		if !found {
			q, ok := g.Sets[p.SetCode][p.Name]
			if ok && q.Identifiers[idfile.TCGplayerID] == "" {
				q.Identifiers = maps.Clone(q.Identifiers)
				if q.Identifiers == nil {
					q.Identifiers = map[string]string{}
				}
				q.Identifiers[idfile.TCGplayerID] = id
				g.Sets[p.SetCode][p.Name] = q
				where[id] = idfile.Ref{SetCode: p.SetCode, Name: p.Name}
				r.Adopted = append(r.Adopted, where[id])
				continue
			}
			pending = append(pending, placing{id: id, set: p.SetCode, name: p.Name})
			continue
		}
		if at == (idfile.Ref{SetCode: p.SetCode, Name: p.Name}) {
			continue
		}
		q := g.Sets[at.SetCode][at.Name]
		delete(g.Sets[at.SetCode], at.Name)
		if len(g.Sets[at.SetCode]) == 0 {
			delete(g.Sets, at.SetCode)
		}
		pending = append(pending, placing{id: id, set: p.SetCode, name: p.Name, product: q, from: &at})
	}
	for _, pl := range pending {
		if g.Sets[pl.set] == nil {
			g.Sets[pl.set] = map[string]idfile.Product{}
		}
		name := freeName(g.Sets[pl.set], pl.name, pl.id)
		now := idfile.Ref{SetCode: pl.set, Name: name}
		if pl.from == nil {
			pl.product = idfile.Product{Identifiers: map[string]string{idfile.TCGplayerID: pl.id}}
			r.Added++
		} else {
			if pl.from.SetCode != pl.set {
				r.Moved++
			}
			if pl.from.Name != name {
				r.Renamed++
			}
		}
		if name != pl.name && (pl.from == nil || *pl.from != now) {
			r.Suffixed = append(r.Suffixed, now)
		}
		g.Sets[pl.set][name] = pl.product
		where[pl.id] = now
	}
	for id := range where {
		if !listed[id] {
			r.Gone = append(r.Gone, id)
		}
	}
	slices.SortFunc(r.Gone, func(a, b string) int {
		x, _ := strconv.Atoi(a)
		y, _ := strconv.Atoi(b)
		return cmp.Or(cmp.Compare(x, y), strings.Compare(a, b))
	})
	for _, code := range slices.Sorted(maps.Keys(g.Sets)) {
		if dsSets[code] {
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(g.Sets[code])) {
			if g.Sets[code][name].Identifiers[idfile.TCGplayerID] == "" {
				r.NoSet = append(r.NoSet, idfile.Ref{SetCode: code, Name: name})
			}
		}
	}
	slices.SortFunc(r.Unknown, compareRefs)
	return r
}

// freeName is want, or while another product holds it, want with
// " [<id>]" added.
func freeName(set map[string]idfile.Product, want, id string) string {
	name := want
	for {
		if _, taken := set[name]; !taken {
			return name
		}
		name += " [" + id + "]"
	}
}

func compareRefs(a, b idfile.Ref) int {
	return cmp.Or(strings.Compare(a.SetCode, b.SetCode), strings.Compare(a.Name, b.Name))
}

// typographic are the quotes datastore-gen makes plain in every name.
const typographic = "‘’“”"

var plain = strings.NewReplacer("‘", "'", "’", "'", "“", `"`, "”", `"`)

// PlainQuotes makes the typographic quotes plain, as datastore-gen does
// in every name it publishes.
func PlainQuotes(s string) string { return plain.Replace(s) }

// CreatedSlug is the slug of a created product's name, with an error when
// datastore-gen could not mint an id from it: empty, or all digits.
func CreatedSlug(name string) (string, error) {
	s := idfile.Slug(name)
	switch {
	case s == "":
		return s, errors.New("its name has an empty slug")
	case strings.Trim(s, "0123456789") == "":
		return s, fmt.Errorf("its name's slug %q is all digits", s)
	}
	return s, nil
}

// NameError says why a product cannot take name, or is nil. A created
// product's name, which datastore-gen mints an id from, has no space around it.
func NameError(name string, created bool) error {
	switch {
	case name == "":
		return errors.New("has no name")
	case !idfile.IsCleanText(name):
		return errors.New("has a name that is not valid UTF-8 or holds a control character")
	case strings.ContainsAny(name, typographic):
		return errors.New("has a typographic quote in its name; datastore-gen publishes names with plain quotes")
	case created && strings.TrimSpace(name) != name:
		return errors.New("was created here and has space around its name")
	}
	return nil
}

// Verify returns every rule g breaks, one line each, sorted; empty is clean.
func Verify(g *idfile.Game) []string {
	var out []string
	magic := g.Name == idfile.Magic
	if magic {
		if len(g.Ignore) > 0 {
			out = append(out, "ignore.yaml is not used for magic")
		}
		if len(g.Review) > 0 {
			out = append(out, "review.yaml is not used for magic")
		}
	}
	owners := map[string]map[string][]idfile.Ref{} // identifier name -> id -> products
	for _, code := range slices.Sorted(maps.Keys(g.Sets)) {
		slugs := map[string][]string{} // slug -> created products of the set
		if code == "" && len(g.Sets[code]) > 0 {
			out = append(out, fmt.Sprintf("products %s are in a set with an empty code", idfile.QuoteAll(slices.Sorted(maps.Keys(g.Sets[code])))))
		}
		for _, name := range slices.Sorted(maps.Keys(g.Sets[code])) {
			p := g.Sets[code][name]
			label := fmt.Sprintf("product %q of set %q", name, code)
			_, catalog := p.Identifiers[idfile.TCGplayerID]
			if name == "" {
				out = append(out, fmt.Sprintf("set %q has a product with no name", code))
			} else if err := NameError(name, !catalog && !magic); err != nil {
				out = append(out, label+" "+err.Error())
			}
			storeIDs := 0
			for idName, id := range p.Identifiers {
				if !slices.Contains(idfile.IDNamesFor(g.Name), idName) {
					out = append(out, fmt.Sprintf("%s has unknown identifier %q", label, idName))
					continue
				}
				n, err := idfile.NormIdentifier(g.Name, idName, id)
				if err != nil || n != id {
					out = append(out, fmt.Sprintf("%s has %s %q, which is not an id the files hold", label, idName, id))
					continue
				}
				if idName != idfile.TCGplayerID {
					storeIDs++
				}
				if owners[idName] == nil {
					owners[idName] = map[string][]idfile.Ref{}
				}
				owners[idName][id] = append(owners[idName][id], idfile.Ref{SetCode: code, Name: name})
			}
			if magic {
				if len(p.Identifiers) == 0 {
					out = append(out, label+" has no id")
				}
				if len(p.Proposed) > 0 {
					out = append(out, label+" has proposed, which a magic file does not use")
				}
			} else if !catalog {
				if storeIDs == 0 {
					out = append(out, label+" has neither a tcgplayerProductId nor a store id")
				}
				if s, err := CreatedSlug(name); err != nil {
					out = append(out, label+" was created here and "+err.Error())
				} else {
					slugs[s] = append(slugs[s], name)
				}
			}
			for _, s := range p.Proposed {
				switch {
				case magic: // already reported above; no store to check
				case !slices.Contains(idfile.StoresFor(g.Name), s):
					out = append(out, fmt.Sprintf("%s proposes unknown store %q", label, s))
				case p.Identifiers[s] == "":
					out = append(out, fmt.Sprintf("%s proposes %s but has no %s id", label, s, s))
				}
			}
		}
		for s, names := range slugs {
			if len(names) > 1 {
				out = append(out, fmt.Sprintf("created products %s of set %q share the slug %q", idfile.QuoteAll(names), code, s))
			}
		}
	}
	for idName, byID := range owners {
		for id, refs := range byID {
			if len(refs) > 1 {
				out = append(out, fmt.Sprintf("products %s share %s %q", joinRefs(refs), idName, id))
			}
		}
	}
	out = append(out, verifyLists(g, owners)...)
	slices.Sort(out)
	return out
}

func joinRefs(refs []idfile.Ref) string {
	s := make([]string, len(refs))
	for i, r := range refs {
		s[i] = r.String()
	}
	return strings.Join(s, ", ")
}

// listRow is one ignore.yaml or review.yaml entry, as Verify sees it.
type listRow struct{ store, id, reason string }

func verifyLists(g *idfile.Game, owners map[string]map[string][]idfile.Ref) []string {
	ignore := make([]listRow, len(g.Ignore))
	ignored := map[[2]string]bool{}
	for i, ig := range g.Ignore {
		ignore[i] = listRow{ig.Store, ig.ID, ig.Reason}
		ignored[[2]string{ig.Store, ig.ID}] = true
	}
	review := make([]listRow, len(g.Review))
	for i, r := range g.Review {
		review[i] = listRow{r.Store, r.ID, r.Reason}
	}
	out := verifyList(g.Name, "ignore.yaml", "ignored entry", ignore, owners)
	out = append(out, verifyList(g.Name, "review.yaml", "review entry", review, owners)...)
	both := map[[2]string]bool{}
	for _, r := range review {
		key := [2]string{r.store, r.id}
		if r.id != "" && ignored[key] && !both[key] {
			both[key] = true
			out = append(out, fmt.Sprintf("%s %q is in both ignore.yaml and review.yaml", r.store, r.id))
		}
	}
	return out
}

// verifyList checks one list file's entries against each other and the sets.
func verifyList(game, file, what string, rows []listRow, owners map[string]map[string][]idfile.Ref) []string {
	var out []string
	seen := map[[2]string]int{} // store and id -> entries listing them
	for _, r := range rows {
		key := [2]string{r.store, r.id}
		if seen[key]++; seen[key] == 2 {
			out = append(out, fmt.Sprintf("%s lists %s %q more than once", file, r.store, r.id))
		}
		var missing []string
		if r.store == "" {
			missing = append(missing, "store")
		}
		if r.id == "" {
			missing = append(missing, "id")
		}
		if r.reason == "" {
			missing = append(missing, "reason")
		}
		if len(missing) > 0 {
			out = append(out, fmt.Sprintf("%s (store %q, id %q) lacks its %s", what, r.store, r.id, strings.Join(missing, ", ")))
		}
		if r.store != "" && !slices.Contains(idfile.StoresFor(game), r.store) {
			out = append(out, fmt.Sprintf("%s (store %q, id %q) names an unknown store", what, r.store, r.id))
			continue
		}
		for _, ref := range owners[r.store][r.id] {
			out = append(out, fmt.Sprintf("product %q of set %q has %s %q that is also in %s", ref.Name, ref.SetCode, r.store, r.id, file))
		}
	}
	return out
}
