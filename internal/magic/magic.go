// Package magic lets propose and associate work on Magic's files, which list
// only the products holding an id MTGJSON lacks, against MTGJSON's own list.
package magic

import (
	"fmt"
	"maps"
	"slices"

	"github.com/mtgban/non-mtg-sealed/internal/check"
	"github.com/mtgban/non-mtg-sealed/internal/datastore"
	"github.com/mtgban/non-mtg-sealed/internal/idfile"
	"github.com/mtgban/non-mtg-sealed/internal/prices"
	"github.com/mtgban/non-mtg-sealed/internal/propose"
)

// Catalog is MTGJSON's sealed products and the store ids it gives them.
type Catalog struct {
	byUUID map[string]datastore.MagicProduct
	byRef  map[idfile.Ref]datastore.MagicProduct
	given  map[string]map[string]bool // identifier name -> the ids MTGJSON gives
}

// New indexes products.
func New(products []datastore.MagicProduct) *Catalog {
	c := &Catalog{
		byUUID: make(map[string]datastore.MagicProduct, len(products)),
		byRef:  make(map[idfile.Ref]datastore.MagicProduct, len(products)),
		given:  map[string]map[string]bool{},
	}
	for _, p := range products {
		c.byUUID[p.UUID] = p
		c.byRef[refOf(p)] = p
		for idName, id := range p.Identifiers {
			if c.given[idName] == nil {
				c.given[idName] = map[string]bool{}
			}
			c.given[idName][id] = true
		}
	}
	return c
}

// refOf is where the files keep p: its name there holds plain quotes.
func refOf(p datastore.MagicProduct) idfile.Ref {
	return idfile.Ref{SetCode: p.SetCode, Name: check.PlainQuotes(p.Name)}
}

// Gives reports whether MTGJSON itself gives the product at ref an id of store.
func (c *Catalog) Gives(ref idfile.Ref, store string) bool {
	return c.byRef[ref].Identifiers[store] != ""
}

// settles reports whether MTGJSON answers for id on p: it gives p an id of
// the store, or it gives id to some product.
func (c *Catalog) settles(p datastore.MagicProduct, store, id string) bool {
	return p.Identifiers[store] != "" || c.given[store][id]
}

// Fill readies g, in place. It drops each proposed id MTGJSON now settles,
// returning one line for each, and lists every MTGJSON product g lacks, with
// no id; Save leaves out those still without one.
func (c *Catalog) Fill(g *idfile.Game) []string {
	var dropped []string
	for _, code := range slices.Sorted(maps.Keys(g.Sets)) {
		for _, name := range slices.Sorted(maps.Keys(g.Sets[code])) {
			ref := idfile.Ref{SetCode: code, Name: name}
			p := g.Sets[code][name]
			for _, store := range slices.Clone(p.Proposed) {
				if id := p.Identifiers[store]; c.settles(c.byRef[ref], store, id) {
					dropProposed(g, ref, store)
					dropped = append(dropped, fmt.Sprintf("%s: %s %q", ref, store, id))
				}
			}
		}
	}
	if g.Sets == nil {
		g.Sets = map[string]map[string]idfile.Product{}
	}
	for ref := range c.byRef {
		if _, ok := g.Sets[ref.SetCode][ref.Name]; ok {
			continue
		}
		if g.Sets[ref.SetCode] == nil {
			g.Sets[ref.SetCode] = map[string]idfile.Product{}
		}
		g.Sets[ref.SetCode][ref.Name] = idfile.Product{}
	}
	return dropped
}

// Answers are the listings of store that MTGJSON does not settle. A proposed
// id on a product MTGJSON dropped or renamed is taken off it when a listing
// prices the id as a product MTGJSON has, so that it can move there. unknown
// counts the listings priced as a product MTGJSON does not have.
func (c *Catalog) Answers(g *idfile.Game, store string, listings []prices.Listing) (answers []propose.Answer, unknown int) {
	stranded := map[string]idfile.Ref{} // id -> the product MTGJSON no longer has
	for code, products := range g.Sets {
		for name, p := range products {
			ref := idfile.Ref{SetCode: code, Name: name}
			if _, ok := c.byRef[ref]; !ok && slices.Contains(p.Proposed, store) {
				stranded[p.Identifiers[store]] = ref
			}
		}
	}
	for _, l := range listings {
		p, ok := c.byUUID[l.ProductID]
		if !ok {
			unknown++
			continue
		}
		id, err := idfile.NormID(store, l.StoreID)
		if err != nil || c.settles(p, store, id) {
			continue
		}
		if ref, ok := stranded[id]; ok {
			dropProposed(g, ref, store)
			delete(stranded, id)
		}
		ref := refOf(p)
		answers = append(answers, propose.Answer{StoreID: id, Product: datastore.Product{SetCode: ref.SetCode, Name: ref.Name}})
	}
	return answers, unknown
}

// dropProposed takes store's id off a product, replacing the product's map
// and list rather than writing into ones a caller may share.
func dropProposed(g *idfile.Game, ref idfile.Ref, store string) {
	p := g.Sets[ref.SetCode][ref.Name]
	p.Identifiers = maps.Clone(p.Identifiers)
	delete(p.Identifiers, store)
	p.Proposed = slices.DeleteFunc(slices.Clone(p.Proposed), func(s string) bool { return s == store })
	if len(p.Proposed) == 0 {
		p.Proposed = nil
	}
	g.Sets[ref.SetCode][ref.Name] = p
}
