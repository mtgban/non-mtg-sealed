package propose

import (
	"maps"
	"slices"
	"testing"

	"github.com/mtgban/non-mtg-sealed/internal/datastore"
	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

type sets = map[string]map[string]idfile.Product

func base() *idfile.Game {
	return &idfile.Game{
		Sets: sets{
			"AAA": {
				"Alpha Box": {Identifiers: map[string]string{"tcgplayerProductId": "100", "mcmId": "11"}},
				"Beta Box":  {Identifiers: map[string]string{"tcgplayerProductId": "200", "csiId": "c-2"}, Proposed: []string{"csiId"}},
			},
			"BBB": {
				"Gamma Box": {Identifiers: map[string]string{"tcgplayerProductId": "300"}},
				"Made Here": {Identifiers: map[string]string{"scgId": "s-9"}},
			},
		},
		Ignore: []idfile.Ignored{{Store: "mcmId", ID: "5", Name: "Sleeves", Reason: "accessory"}},
		Review: []idfile.Review{
			{Store: "mcmId", ID: "77", Name: "Listing 77", Reason: "replaced", Hold: true},
			{Store: "mcmId", ID: "88", Name: "Listing 88", Reason: "old"},
			{Store: "cardtraderId", ID: "88", Name: "Starter", Reason: "another store's"},
		},
	}
}

// tcg answers id as priced on the product with TCGplayer id n.
func tcg(id string, n int) Answer {
	return Answer{StoreID: id, Product: datastore.Product{TCGplayerID: n}}
}

// made answers id as priced on a product with no TCGplayer id.
func made(id, set, name string) Answer {
	return Answer{StoreID: id, Product: datastore.Product{SetCode: set, Name: name}}
}

func put(g *idfile.Game, set, name, id string, proposed ...string) {
	p := g.Sets[set][name]
	p.Identifiers = maps.Clone(p.Identifiers)
	p.Identifiers["mcmId"] = id
	p.Proposed = proposed
	g.Sets[set][name] = p
}

func review(g *idfile.Game, id, name, reason string) {
	g.Review = append(g.Review, idfile.Review{Store: "mcmId", ID: id, Name: name, Reason: reason})
}

func gamesEqual(a, b *idfile.Game) bool {
	return slices.Equal(a.Ignore, b.Ignore) && slices.Equal(a.Review, b.Review) &&
		maps.EqualFunc(a.Sets, b.Sets, func(x, y map[string]idfile.Product) bool {
			return maps.EqualFunc(x, y, func(p, q idfile.Product) bool {
				return maps.Equal(p.Identifiers, q.Identifiers) && slices.Equal(p.Proposed, q.Proposed)
			})
		})
}

func statsEqual(a, b Stats) bool {
	return a.Proposed == b.Proposed && a.Known == b.Known && a.Reviewed == b.Reviewed &&
		a.Unplaced == b.Unplaced && a.Held == b.Held && a.Priced == b.Priced && slices.Equal(a.Ignored, b.Ignored)
}

func TestShort(t *testing.T) {
	for _, c := range []struct {
		held, priced int
		want         bool
	}{{62, 12, true}, {62, 16, false}, {20, 4, true}, {20, 5, false}, {19, 0, false}, {0, 0, false}} {
		if got := (Stats{Held: c.held, Priced: c.priced}).Short(); got != c.want {
			t.Errorf("%d of %d: short = %v, want %v", c.priced, c.held, got, c.want)
		}
	}
}

func TestHeld(t *testing.T) {
	for store, want := range map[string]int{"mcmId": 1, "csiId": 1, "cardtraderId": 0} {
		if got := Held(base(), store); got != want {
			t.Errorf("%s: %d, want %d", store, got, want)
		}
	}
}

// An ignored id is reported once a product takes its exact name, unless the
// product already holds an id of the store.
func TestNowListed(t *testing.T) {
	g := &idfile.Game{
		Sets: map[string]map[string]idfile.Product{"A": {
			"Tin":  {Identifiers: map[string]string{"tcgplayerProductId": "1"}},
			"Case": {Identifiers: map[string]string{"mcmId": "3"}},
		}},
		Ignore: []idfile.Ignored{
			{Store: "mcmId", ID: "4", Name: "Tin"},
			{Store: "mcmId", ID: "5", Name: "Case"},
			{Store: "mcmId", ID: "6", Name: "Sleeves"},
		},
	}
	want := []string{`mcmId "4" is ignored, yet named as "Tin" (set "A")`}
	if got := NowListed(g, "mcmId", nil); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	given := func(ref idfile.Ref, store string) bool {
		return ref == idfile.Ref{SetCode: "A", Name: "Tin"} && store == "mcmId"
	}
	if got := NowListed(g, "mcmId", given); len(got) != 0 {
		t.Errorf("got %q for a product the datastore gives an id", got)
	}
}

func TestApply(t *testing.T) {
	const gamma = `"Gamma Box" (set "BBB")`
	for name, c := range map[string]struct {
		answers []Answer
		want    func(g *idfile.Game) // edits base into the expected game
		stats   Stats
	}{
		"nothing": {nil, func(*idfile.Game) {}, Stats{}},
		"new id": {[]Answer{tcg("62", 300)},
			func(g *idfile.Game) { put(g, "BBB", "Gamma Box", "62", "mcmId") }, Stats{Proposed: 1}},
		"beside another store's": {[]Answer{tcg("62", 200)},
			func(g *idfile.Game) { put(g, "AAA", "Beta Box", "62", "mcmId", "csiId") }, Stats{Proposed: 1}},
		"on a created product": {[]Answer{made("64", "BBB", "Made Here")},
			func(g *idfile.Game) { put(g, "BBB", "Made Here", "64", "mcmId") }, Stats{Proposed: 1}},
		"known":                   {[]Answer{tcg("11", 100)}, func(*idfile.Game) {}, Stats{Known: 1, Priced: 1}},
		"known, priced elsewhere": {[]Answer{tcg("11", 300)}, func(*idfile.Game) {}, Stats{Known: 1, Priced: 1}},
		"ignored": {[]Answer{tcg("5", 300)}, func(*idfile.Game) {},
			Stats{Known: 1, Ignored: []string{`mcmId "5" is ignored, yet priced as ` + gamma}}},
		"held": {[]Answer{tcg("77", 300)}, func(*idfile.Game) {}, Stats{}},
		"out of review": {[]Answer{tcg("88", 300)}, func(g *idfile.Game) {
			put(g, "BBB", "Gamma Box", "88", "mcmId")
			g.Review = slices.Delete(g.Review, 1, 2)
		}, Stats{Proposed: 1}},
		"already in review":                           {[]Answer{tcg("88", 100)}, func(*idfile.Game) {}, Stats{}},
		"product not in the files":                    {[]Answer{tcg("62", 999), made("63", "AAA", "Nope")}, func(*idfile.Game) {}, Stats{Unplaced: 2}},
		"a created product by a name the catalog has": {[]Answer{made("63", "BBB", "Gamma Box")}, func(*idfile.Game) {}, Stats{Unplaced: 1}},
		"an id the files cannot hold":                 {[]Answer{tcg(" 62", 300), tcg("", 300)}, func(*idfile.Game) {}, Stats{Unplaced: 2}},
		"product has one": {[]Answer{tcg("62", 100)}, func(g *idfile.Game) {
			review(g, "62", "Alpha Box", `the store's prices file it under "Alpha Box" (set "AAA"), which already has mcmId "11"`)
		}, Stats{Reviewed: 1}},
		"two ids, one product": {[]Answer{tcg("63", 300), tcg("9", 300)}, func(g *idfile.Game) {
			review(g, "9", "Gamma Box", "the store's prices file it under "+gamma+`, as they do mcmId "63"`)
			review(g, "63", "Gamma Box", "the store's prices file it under "+gamma+`, as they do mcmId "9"`)
		}, Stats{Reviewed: 2}},
		"one id, two products": {[]Answer{tcg("62", 300), tcg("62", 200)}, func(g *idfile.Game) {
			review(g, "62", "Gamma Box", `the store's prices file it under 2 products: "Beta Box" (set "AAA") and `+gamma)
		}, Stats{Reviewed: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			g, want := base(), base()
			c.want(want)
			slices.SortStableFunc(g.Review, idfile.CompareReview)
			slices.SortStableFunc(want.Review, idfile.CompareReview)
			c.stats.Held = 1 // Alpha Box's
			if st := Apply(g, "mcmId", c.answers); !statsEqual(st, c.stats) {
				t.Errorf("stats = %+v, want %+v", st, c.stats)
			}
			if !gamesEqual(g, want) {
				t.Errorf("game\n got %+v\nwant %+v", g, want)
			}
			// What a run settles stays settled.
			before := *g
			before.Review = slices.Clone(g.Review)
			if st := Apply(g, "mcmId", c.answers); st.Proposed != 0 || st.Reviewed != 0 || !slices.Equal(g.Review, before.Review) {
				t.Errorf("a second run did %+v", st)
			}
		})
	}
}
