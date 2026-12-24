package output

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/mtgban/non-mtg-sealed/internal/check"
	"github.com/mtgban/non-mtg-sealed/internal/datastore"
	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

// MagicReport lists what the files say that MTGJSON already says, or says
// differently; both are still written, go-mtgban decides at load. Gone are the
// products left out, as MTGJSON has them no more and all their ids are
// proposed. Unsettled is what else is left out, for a person to move: such a
// product with an id confirmed by hand, and an id MTGJSON gives to another
// product.
type MagicReport struct {
	Redundant, Conflicts, Gone, Unsettled []string
}

type idKey struct{ idName, id string }

// BuildMagic is outputs/magic.json: each product of g's files found in
// products by set and name, keyed by uuid, with its identifiers in file
// order, and last what ignore.yaml settles. What MTGJSON no longer agrees with is left out and reported, so one
// change there cannot hold back every other id. It fails on an id the files
// give to two products, listing every such line.
func BuildMagic(g *idfile.Game, products []datastore.MagicProduct) ([]byte, MagicReport, error) {
	type ref struct{ set, name string }
	byRef := map[ref]datastore.MagicProduct{}
	names := map[string][]string{}
	given := map[idKey]map[string]string{} // MTGJSON's uuid -> label
	held := map[idKey]string{}             // the file product holding the id
	label := func(set, name string) string { return fmt.Sprintf("product %q of set %q", name, set) }
	for _, p := range products {
		n := check.PlainQuotes(p.Name)
		byRef[ref{p.SetCode, n}] = p
		names[p.SetCode] = append(names[p.SetCode], n)
		for idName, id := range p.Identifiers {
			k := idKey{idName, id}
			if given[k] == nil {
				given[k] = map[string]string{}
			}
			given[k][p.UUID] = label(p.SetCode, p.Name)
		}
	}
	var rep MagicReport
	var errs []string
	lines := map[string]string{}
	for _, code := range slices.Sorted(maps.Keys(g.Sets)) {
		for _, name := range slices.Sorted(maps.Keys(g.Sets[code])) {
			p, ok := byRef[ref{code, check.PlainQuotes(name)}]
			if !ok && len(g.Sets[code][name].Proposed) == len(g.Sets[code][name].Identifiers) {
				rep.Gone = append(rep.Gone, label(code, name)+" is no longer in the datastore")
				continue
			}
			if !ok {
				rep.Unsettled = append(rep.Unsettled, fmt.Sprintf("%s is not a sealed product of the datastore%s", label(code, name), closest(names[code], check.PlainQuotes(name))))
				continue
			}
			ids := g.Sets[code][name].Identifiers
			norm := map[string]string{}
			for _, idName := range idfile.IDNames {
				id, ok := ids[idName]
				if !ok {
					continue
				}
				n, err := idfile.NormIdentifier(idName, id)
				if err != nil {
					errs = append(errs, fmt.Sprintf("%s: %v", label(code, name), err))
					continue
				}
				k := idKey{idName, n}
				if other, ok := held[k]; ok {
					errs = append(errs, fmt.Sprintf("%s: %s %q is also held by %s", label(code, name), idName, n, other))
				}
				held[k] = label(code, name)
				// An id MTGJSON itself gives this product is redundant,
				// not a new duplicate, whoever else MTGJSON gave it to.
				if others := given[k]; len(others) > 0 && p.Identifiers[idName] != n {
					for uuid, other := range others {
						rep.Unsettled = append(rep.Unsettled, fmt.Sprintf("%s: %s %q is also held by %s (%s)", label(code, name), idName, n, other, uuid))
					}
					continue
				}
				norm[idName] = n
				switch have := p.Identifiers[idName]; {
				case have == n:
					rep.Redundant = append(rep.Redundant, fmt.Sprintf("%s: %s %q is already in the datastore", label(code, name), idName, n))
				case have != "":
					rep.Conflicts = append(rep.Conflicts, fmt.Sprintf("%s: %s %q, the datastore has %q", label(code, name), idName, n, have))
				}
			}
			if len(norm) > 0 {
				line, _, err := fields(norm)
				if err != nil {
					errs = append(errs, fmt.Sprintf("%s: %v", label(code, name), err))
					continue
				}
				lines[p.UUID] = line
			}
		}
	}
	slices.Sort(rep.Redundant)
	slices.Sort(rep.Conflicts)
	slices.Sort(rep.Unsettled)
	if len(errs) > 0 {
		slices.Sort(errs)
		return nil, rep, fmt.Errorf("%s", strings.Join(slices.Compact(errs), "\n"))
	}
	var out []string
	for _, uuid := range slices.Sorted(maps.Keys(lines)) {
		out = append(out, "  "+quote(uuid)+": "+lines[uuid])
	}
	section, err := ignored(g)
	if err != nil {
		return nil, rep, err
	}
	if section != "" {
		out = append(out, section)
	}
	if len(out) == 0 {
		return []byte("{}\n"), rep, nil
	}
	return []byte("{\n" + strings.Join(out, ",\n") + "\n}\n"), rep, nil
}

// closest lists up to three of names sharing the longest prefix with name.
func closest(names []string, name string) string {
	prefix := func(s string) int {
		n := 0
		for n < len(s) && n < len(name) && s[n] == name[n] {
			n++
		}
		return n
	}
	sorted := slices.Clone(names)
	slices.Sort(sorted)
	slices.SortStableFunc(sorted, func(a, b string) int { return prefix(b) - prefix(a) })
	if len(sorted) > 3 {
		sorted = sorted[:3]
	}
	if len(sorted) == 0 {
		return ""
	}
	return " (closest: " + strings.Join(sorted, "; ") + ")"
}
