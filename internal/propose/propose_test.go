package propose

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/mtgban/go-mtgban/mtgban"

	"github.com/mtgban/non-mtg-sealed/internal/check"
	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

type sets = map[string]map[string]idfile.Product

// base is a small game: catalog products in AAA and BBB, and two products
// created here in BBB.
func base() *idfile.Game {
	return &idfile.Game{
		Sets: sets{
			"AAA": {
				"Alpha Box": {
					Identifiers: map[string]string{"tcgplayerProductId": "100", "mcmId": "11", "scgId": "s-1"},
					Proposed:    []string{"scgId"},
				},
				"Beta Box": {
					Identifiers: map[string]string{"tcgplayerProductId": "200", "mcmId": "21"},
					Proposed:    []string{"mcmId"},
				},
				"Gamma Box": {Identifiers: map[string]string{"tcgplayerProductId": "300"}},
			},
			"BBB": {
				"Delta Tin": {
					Identifiers: map[string]string{"tcgplayerProductId": "400", "csiId": "c-4"},
					Proposed:    []string{"csiId"},
				},
				"Epsilon Pack": {
					Identifiers: map[string]string{"tcgplayerProductId": "500", "mcmId": "51", "csiId": "c-5"},
					Proposed:    []string{"mcmId", "csiId"},
				},
				"Made Here": {Identifiers: map[string]string{"scgId": "s-9"}},
				"Made Proposed": {
					Identifiers: map[string]string{"mcmId": "61", "csiId": "c-m"},
					Proposed:    []string{"mcmId"},
				},
			},
		},
		Ignore: []idfile.Ignored{{Store: "mcmId", ID: "5", Name: "Sleeves", Reason: "accessory"}},
		Review: []idfile.Review{
			{Store: "mcmId", ID: "77", Name: "Listing 77", Reason: "held", Hold: true},
			{Store: "mcmId", ID: "88", Name: "Listing 88", Reason: "old"},
			{Store: "cardtraderId", ID: "44", Name: "Starter", Reason: "held too", Hold: true},
		},
	}
}

// ansT answers id as placed on the backend product with TCGplayer id pid
// ("" for none).
func ansT(id string, via mtgban.SealedVia, pid, reason string) Answer {
	return Answer{
		SealedMatch: mtgban.SealedMatch{StoreID: id, Name: "Listing " + id, Via: via, Reason: reason},
		TCGplayerID: pid,
	}
}

// ansN answers id as placed on a backend product with no TCGplayer id.
func ansN(id string, via mtgban.SealedVia, set, name string) Answer {
	return Answer{
		SealedMatch: mtgban.SealedMatch{StoreID: id, Name: "Listing " + id, Via: via},
		ProductSet:  set,
		ProductName: name,
	}
}

// edit changes one product of g in place.
func edit(g *idfile.Game, set, name string, f func(p *idfile.Product)) {
	p := g.Sets[set][name]
	p.Identifiers = maps.Clone(p.Identifiers)
	p.Proposed = slices.Clone(p.Proposed)
	f(&p)
	if len(p.Proposed) == 0 {
		p.Proposed = nil
	}
	g.Sets[set][name] = p
}

// drop takes store's id off a product, and the store off its proposed.
func drop(g *idfile.Game, set, name, store string) {
	edit(g, set, name, func(p *idfile.Product) {
		delete(p.Identifiers, store)
		p.Proposed = slices.DeleteFunc(p.Proposed, func(s string) bool { return s == store })
	})
}

// put writes a proposed id of store on a product.
func put(g *idfile.Game, set, name, store, id string, proposed ...string) {
	edit(g, set, name, func(p *idfile.Product) {
		p.Identifiers[store] = id
		p.Proposed = proposed
	})
}

func addReview(g *idfile.Game, r idfile.Review) {
	g.Review = append(g.Review, r)
	slices.SortStableFunc(g.Review, idfile.CompareReview)
}

func dropReview(g *idfile.Game, store, id string) {
	g.Review = slices.DeleteFunc(g.Review, func(r idfile.Review) bool { return r.Store == store && r.ID == id })
}

func held(id, reason string) idfile.Review {
	return idfile.Review{Store: "mcmId", ID: id, Name: "Listing " + id, Hold: true, Reason: reason}
}

func review(id, reason string) idfile.Review {
	return idfile.Review{Store: "mcmId", ID: id, Name: "Listing " + id, Reason: reason}
}

func productEqual(a, b idfile.Product) bool {
	return slices.Equal(a.Proposed, b.Proposed) && maps.Equal(a.Identifiers, b.Identifiers)
}

func gamesEqual(a, b *idfile.Game) bool {
	if !maps.EqualFunc(a.Sets, b.Sets, func(x, y map[string]idfile.Product) bool {
		return maps.EqualFunc(x, y, productEqual)
	}) {
		return false
	}
	return slices.Equal(a.Ignore, b.Ignore) && slices.Equal(a.Review, b.Review)
}

type applyCase struct {
	store   string
	answers []Answer
	absent  map[idfile.Ref]bool  // products the datastore does not hold today
	want    func(g *idfile.Game) // edits base into the expected game
	stats   Stats
}

const (
	beta    = `"Beta Box" (set "AAA")`
	gamma   = `"Gamma Box" (set "AAA")`
	epsilon = `"Epsilon Pack" (set "BBB")`
	madeP   = `"Made Proposed" (set "BBB")`
)

var cases = map[string]applyCase{
	"ignored": {
		answers: []Answer{ansT("5", mtgban.SealedByName, "300", "")},
		want:    func(*idfile.Game) {},
		stats:   Stats{Known: 1, Reviewed: 2},
	},
	"confirmed": {
		answers: []Answer{ansT("11", mtgban.SealedRefused, "", "no match")},
		want:    func(*idfile.Game) {},
		stats:   Stats{Known: 1, Reviewed: 2},
	},
	"confirmed placed elsewhere": {
		answers: []Answer{ansT("11", mtgban.SealedByName, "300", "")},
		want:    func(*idfile.Game) {},
		stats:   Stats{Known: 1, Reviewed: 2},
	},
	"skipped": {
		answers: []Answer{ansT("90", mtgban.SealedSkipped, "", "single card")},
		want:    func(*idfile.Game) {},
		stats:   Stats{Reviewed: 2},
	},
	"proposed same": {
		answers: []Answer{ansT("21", mtgban.SealedByBridge, "200", "")},
		want:    func(*idfile.Game) {},
		stats:   Stats{Known: 1, Reviewed: 2},
	},
	"proposed same by id": {
		answers: []Answer{ansT("21", mtgban.SealedByID, "200", "")},
		want:    func(*idfile.Game) {},
		stats:   Stats{Known: 1, Reviewed: 2},
	},
	"proposed moved": {
		answers: []Answer{ansT("21", mtgban.SealedByName, "300", "")},
		want: func(g *idfile.Game) {
			drop(g, "AAA", "Beta Box", "mcmId")
			addReview(g, held("21", "taken back from "+beta+", as the store's matching now places it on "+gamma))
		},
		stats: Stats{Withdrawn: 1, Reviewed: 3},
	},
	"proposed refused": {
		answers: []Answer{ansT("51", mtgban.SealedRefused, "", "two candidates")},
		want: func(g *idfile.Game) {
			drop(g, "BBB", "Epsilon Pack", "mcmId")
			addReview(g, held("51", "taken back from "+epsilon+", as the store's matching now refuses it (two candidates)"))
		},
		stats: Stats{Withdrawn: 1, Reviewed: 3},
	},
	"proposed to unknown product": {
		answers: []Answer{ansT("21", mtgban.SealedByBridge, "999", "")},
		want: func(g *idfile.Game) {
			drop(g, "AAA", "Beta Box", "mcmId")
			addReview(g, held("21", "taken back from "+beta+", as the store's matching now places it on TCGplayer product 999, which is not in the files"))
		},
		stats: Stats{Withdrawn: 1, Reviewed: 3},
	},
	"proposed to no product": {
		answers: []Answer{ansT("21", mtgban.SealedByName, "", "")},
		want: func(g *idfile.Game) {
			drop(g, "AAA", "Beta Box", "mcmId")
			addReview(g, held("21", "taken back from "+beta+", as the store's matching now places it on a product that is not in the files"))
		},
		stats: Stats{Withdrawn: 1, Reviewed: 3},
	},
	"skipped proposed": {
		answers: []Answer{ansT("51", mtgban.SealedSkipped, "", "single card")},
		want: func(g *idfile.Game) {
			drop(g, "BBB", "Epsilon Pack", "mcmId")
			addReview(g, held("51", "taken back from "+epsilon+", as the store's matching now skips it (single card)"))
		},
		stats: Stats{Withdrawn: 1, Reviewed: 3},
	},
	"proposed not unique": {
		answers: []Answer{
			ansT("21", mtgban.SealedRefused, "", "x"),
			ansT("21", mtgban.SealedByBridge, "200", ""),
		},
		want: func(g *idfile.Game) {
			drop(g, "AAA", "Beta Box", "mcmId")
			addReview(g, held("21", "taken back from "+beta+", as the store's matching now answers it 2 ways: places it on "+beta+" and refuses it (x)"))
		},
		stats: Stats{Withdrawn: 1, Reviewed: 3},
	},
	"absent product": {
		answers: []Answer{
			ansT("21", mtgban.SealedRefused, "", "no match"),
			ansT("51", mtgban.SealedSkipped, "", "single card"),
		},
		absent: map[idfile.Ref]bool{{SetCode: "AAA", Name: "Beta Box"}: true, {SetCode: "BBB", Name: "Epsilon Pack"}: true},
		want:   func(*idfile.Game) {},
		stats:  Stats{Known: 2, Reviewed: 2},
	},
	"absent created product": {
		answers: []Answer{ansT("61", mtgban.SealedRefused, "", "no match")},
		absent:  map[idfile.Ref]bool{{SetCode: "BBB", Name: "Made Proposed"}: true},
		want:    func(*idfile.Game) {},
		stats:   Stats{Known: 1, Reviewed: 2},
	},
	"created product withdrawn": {
		answers: []Answer{ansT("61", mtgban.SealedByName, "300", "")},
		want: func(g *idfile.Game) {
			drop(g, "BBB", "Made Proposed", "mcmId")
			addReview(g, held("61", "taken back from "+madeP+", as the store's matching now places it on "+gamma))
		},
		stats: Stats{Withdrawn: 1, Reviewed: 3},
	},
	"created product same": {
		answers: []Answer{ansN("61", mtgban.SealedByName, "BBB", "Made Proposed")},
		want:    func(*idfile.Game) {},
		stats:   Stats{Known: 1, Reviewed: 2},
	},
	"held": {
		answers: []Answer{ansT("77", mtgban.SealedByName, "300", "")},
		want:    func(*idfile.Game) {},
		stats:   Stats{Reviewed: 2},
	},
	"by bridge": {
		answers: []Answer{ansT("62", mtgban.SealedByBridge, "300", "")},
		want:    func(g *idfile.Game) { put(g, "AAA", "Gamma Box", "mcmId", "62", "mcmId") },
		stats:   Stats{Proposed: 1, Reviewed: 2},
	},
	"by name": {
		answers: []Answer{ansT("63", mtgban.SealedByName, "400", "")},
		want:    func(g *idfile.Game) { put(g, "BBB", "Delta Tin", "mcmId", "63", "mcmId", "csiId") },
		stats:   Stats{Proposed: 1, Reviewed: 2},
	},
	"by set and name onto a created product": {
		answers: []Answer{ansN("64", mtgban.SealedByName, "BBB", "Made Here")},
		want:    func(g *idfile.Game) { put(g, "BBB", "Made Here", "mcmId", "64", "mcmId") },
		stats:   Stats{Proposed: 1, Reviewed: 2},
	},
	"by set and name needs a created product": {
		answers: []Answer{ansN("64", mtgban.SealedByName, "AAA", "Gamma Box")},
		want: func(g *idfile.Game) {
			addReview(g, review("64", `the store's matching places it on "Gamma Box" (set "AAA"), which is not in the files as a product created here`))
		},
		stats: Stats{Reviewed: 3},
	},
	"by id": {
		answers: []Answer{ansT("65", mtgban.SealedByID, "300", "")},
		want: func(g *idfile.Game) {
			addReview(g, review("65", "the store's matching places it on "+gamma+" by an id the datastore holds, "+
				"though every store id was stripped from it before matching: look at how the datastore was read"))
		},
		stats: Stats{Reviewed: 3},
	},
	"review replaced": {
		answers: []Answer{ansT("88", mtgban.SealedByName, "300", "")},
		want: func(g *idfile.Game) {
			put(g, "AAA", "Gamma Box", "mcmId", "88", "mcmId")
			dropReview(g, "mcmId", "88")
		},
		stats: Stats{Proposed: 1, Reviewed: 1},
	},
	"unknown product": {
		answers: []Answer{
			ansT("66", mtgban.SealedByName, "999", "nearest name"),
			ansT("67", mtgban.SealedByBridge, "", ""),
			ansN("68", mtgban.SealedByName, "ZZZ", "Nope"),
		},
		want: func(g *idfile.Game) {
			addReview(g, review("66", "the store's matching places it on TCGplayer product 999, which is not in the files"))
			addReview(g, review("67", "the store's matching places it on a product that is not in the files"))
			addReview(g, review("68", `the store's matching places it on "Nope" (set "ZZZ"), which is not in the files as a product created here`))
		},
		stats: Stats{Reviewed: 5},
	},
	"refused": {
		answers: []Answer{
			ansT("69", mtgban.SealedRefused, "", "two candidates"),
			ansT("70", mtgban.SealedRefused, "", ""),
		},
		want: func(g *idfile.Game) {
			addReview(g, review("69", "two candidates"))
			addReview(g, review("70", "the store's matching refuses it"))
		},
		stats: Stats{Reviewed: 4},
	},
	"confirmed product": {
		answers: []Answer{ansT("71", mtgban.SealedByName, "100", "")},
		want: func(g *idfile.Game) {
			addReview(g, review("71", `the store's matching places it on "Alpha Box" (set "AAA"), which already has mcmId "11"`))
		},
		stats: Stats{Reviewed: 3},
	},
	"proposed product": {
		answers: []Answer{ansT("72", mtgban.SealedByBridge, "200", "")},
		want: func(g *idfile.Game) {
			addReview(g, review("72", "the store's matching places it on "+beta+`, which already has mcmId "21"`))
		},
		stats: Stats{Reviewed: 3},
	},
	"duplicate": {
		answers: []Answer{
			ansT("73", mtgban.SealedByBridge, "400", ""),
			ansT("73", mtgban.SealedByName, "300", ""),
		},
		want: func(g *idfile.Game) {
			addReview(g, review("73", `the store's matching answers it 2 ways: places it on `+gamma+` and places it on "Delta Tin" (set "BBB")`))
		},
		stats: Stats{Reviewed: 3},
	},
	"duplicate agrees": {
		answers: []Answer{
			ansT("74", mtgban.SealedByBridge, "300", ""),
			ansT("74", mtgban.SealedByName, "300", ""),
		},
		want:  func(g *idfile.Game) { put(g, "AAA", "Gamma Box", "mcmId", "74", "mcmId") },
		stats: Stats{Proposed: 1, Reviewed: 2},
	},
	"duplicate by id and by name": {
		answers: []Answer{
			ansT("75", mtgban.SealedByID, "300", ""),
			ansT("75", mtgban.SealedByName, "300", ""),
		},
		want: func(g *idfile.Game) {
			addReview(g, review("75", "the store's matching answers it 2 ways: places it on "+gamma+
				" and places it on "+gamma+" by an id the datastore holds"))
		},
		stats: Stats{Reviewed: 3},
	},
	"normalised": {
		answers: []Answer{
			ansT("005", mtgban.SealedByName, "300", ""),
			ansT("0021", mtgban.SealedByName, "200", ""),
			ansT("", mtgban.SealedByName, "300", ""),
		},
		want:  func(*idfile.Game) {},
		stats: Stats{Known: 2, Reviewed: 2},
	},
	"unwritable": {
		answers: []Answer{
			ansT("abc", mtgban.SealedByName, "300", ""),
			ansT("-3", mtgban.SealedRefused, "", "no match"),
			ansT("abc", mtgban.SealedByBridge, "400", ""),
			ansT("", mtgban.SealedByName, "300", ""),
		},
		want:  func(*idfile.Game) {},
		stats: Stats{Reviewed: 2, Unwritable: 2},
	},
	"two ids one product": {
		answers: []Answer{
			ansT("76", mtgban.SealedByName, "300", ""),
			ansT("8", mtgban.SealedByBridge, "300", ""),
		},
		want: func(g *idfile.Game) {
			addReview(g, review("8", "the store's matching places it on "+gamma+`, as it does mcmId "76"`))
			addReview(g, review("76", "the store's matching places it on "+gamma+`, as it does mcmId "8"`))
		},
		stats: Stats{Reviewed: 4},
	},
	"held id beside a new id": {
		answers: []Answer{
			ansT("77", mtgban.SealedByName, "300", ""),
			ansT("99", mtgban.SealedByName, "300", ""),
		},
		want: func(g *idfile.Game) {
			addReview(g, review("99", "the store's matching places it on "+gamma+`, as it does mcmId "77"`))
		},
		stats: Stats{Reviewed: 3},
	},
	"withdrawal then new id": {
		answers: []Answer{
			ansT("21", mtgban.SealedByName, "300", ""),
			ansT("78", mtgban.SealedByName, "200", ""),
		},
		want: func(g *idfile.Game) {
			drop(g, "AAA", "Beta Box", "mcmId")
			addReview(g, held("21", "taken back from "+beta+", as the store's matching now places it on "+gamma))
			addReview(g, review("78", "the store's matching places it on "+beta+`, which already has mcmId "21"`))
		},
		stats: Stats{Withdrawn: 1, Reviewed: 4},
	},
	"new id then withdrawal": {
		answers: []Answer{
			ansT("9", mtgban.SealedByName, "200", ""),
			ansT("21", mtgban.SealedRefused, "", "gone"),
		},
		want: func(g *idfile.Game) {
			drop(g, "AAA", "Beta Box", "mcmId")
			addReview(g, held("21", "taken back from "+beta+", as the store's matching now refuses it (gone)"))
			addReview(g, review("9", "the store's matching places it on "+beta+`, which already has mcmId "21"`))
		},
		stats: Stats{Withdrawn: 1, Reviewed: 4},
	},
	"other store": {
		store: "csiId",
		answers: []Answer{
			ansT("21", mtgban.SealedByName, "300", ""),
			ansT("c-5", mtgban.SealedRefused, "", "gone"),
		},
		want: func(g *idfile.Game) {
			put(g, "AAA", "Gamma Box", "csiId", "21", "csiId")
			drop(g, "BBB", "Epsilon Pack", "csiId")
			addReview(g, idfile.Review{Store: "csiId", ID: "c-5", Name: "Listing c-5", Hold: true,
				Reason: "taken back from " + epsilon + ", as the store's matching now refuses it (gone)"})
		},
		stats: Stats{Proposed: 1, Withdrawn: 1, Reviewed: 1},
	},
}

func storeOf(c applyCase) string {
	if c.store == "" {
		return "mcmId"
	}
	return c.store
}

func runCase(t *testing.T, name string) {
	t.Helper()
	c, ok := cases[name]
	if !ok {
		t.Fatalf("no case %q", name)
	}
	g := base()
	st := Apply(g, storeOf(c), c.answers, c.absent)
	want := base()
	c.want(want)
	if !gamesEqual(g, want) {
		t.Fatalf("%s: game\n got %+v\nwant %+v", name, g, want)
	}
	if st != c.stats {
		t.Fatalf("%s: stats = %+v, want %+v", name, st, c.stats)
	}
}

func TestApplyIgnored(t *testing.T)                  { runCase(t, "ignored") }
func TestApplyConfirmed(t *testing.T)                { runCase(t, "confirmed") }
func TestApplyConfirmedPlacedElsewhere(t *testing.T) { runCase(t, "confirmed placed elsewhere") }
func TestApplySkipped(t *testing.T)                  { runCase(t, "skipped") }
func TestApplyProposedSame(t *testing.T)             { runCase(t, "proposed same") }
func TestApplyProposedSameByID(t *testing.T)         { runCase(t, "proposed same by id") }
func TestApplyProposedMoved(t *testing.T)            { runCase(t, "proposed moved") }
func TestApplyProposedRefused(t *testing.T)          { runCase(t, "proposed refused") }
func TestApplyProposedToUnknown(t *testing.T)        { runCase(t, "proposed to unknown product") }
func TestApplyProposedToNoProduct(t *testing.T)      { runCase(t, "proposed to no product") }
func TestApplySkippedWithdrawsProposed(t *testing.T) {
	runCase(t, "skipped proposed")
}
func TestApplyProposedNotUnique(t *testing.T)    { runCase(t, "proposed not unique") }
func TestApplyAbsentProduct(t *testing.T)        { runCase(t, "absent product") }
func TestApplyAbsentCreatedProduct(t *testing.T) { runCase(t, "absent created product") }
func TestApplyCreatedProductWithdrawn(t *testing.T) {
	runCase(t, "created product withdrawn")
}
func TestApplyCreatedProductSame(t *testing.T) { runCase(t, "created product same") }
func TestApplyHeld(t *testing.T)               { runCase(t, "held") }
func TestApplyByBridge(t *testing.T)           { runCase(t, "by bridge") }
func TestApplyByName(t *testing.T)             { runCase(t, "by name") }
func TestApplyBySetAndName(t *testing.T) {
	runCase(t, "by set and name onto a created product")
	runCase(t, "by set and name needs a created product")
}
func TestApplyByID(t *testing.T)               { runCase(t, "by id") }
func TestApplyReviewReplaced(t *testing.T)     { runCase(t, "review replaced") }
func TestApplyUnknownProduct(t *testing.T)     { runCase(t, "unknown product") }
func TestApplyRefused(t *testing.T)            { runCase(t, "refused") }
func TestApplyConfirmedProduct(t *testing.T)   { runCase(t, "confirmed product") }
func TestApplyProposedProduct(t *testing.T)    { runCase(t, "proposed product") }
func TestApplyDuplicate(t *testing.T)          { runCase(t, "duplicate") }
func TestApplyDuplicateAgrees(t *testing.T)    { runCase(t, "duplicate agrees") }
func TestApplyDuplicateByID(t *testing.T)      { runCase(t, "duplicate by id and by name") }
func TestApplyNormalisesIDs(t *testing.T)      { runCase(t, "normalised") }
func TestApplySkipsUnwritableIDs(t *testing.T) { runCase(t, "unwritable") }
func TestApplyTwoIDsOneProduct(t *testing.T)   { runCase(t, "two ids one product") }
func TestApplyWithdrawalAndNewID(t *testing.T) {
	runCase(t, "withdrawal then new id")
	runCase(t, "new id then withdrawal")
}

func TestApplyHeldBesideNewID(t *testing.T) { runCase(t, "held id beside a new id") }

// A listing proposed, then refused while a second listing is placed on the
// product, then both placed on it: the second waits for a person.
func TestApplyFlapKeepsSecondListingInReview(t *testing.T) {
	g := &idfile.Game{Sets: sets{"AAA": {"Gamma Box": {Identifiers: map[string]string{"tcgplayerProductId": "300"}}}}}
	days := [][]Answer{
		{ansT("1", mtgban.SealedByName, "300", "")},
		{ansT("1", mtgban.SealedRefused, "", "flap"), ansT("2", mtgban.SealedByName, "300", "")},
		{ansT("1", mtgban.SealedByName, "300", ""), ansT("2", mtgban.SealedByName, "300", "")},
		{ansT("1", mtgban.SealedByName, "300", ""), ansT("2", mtgban.SealedByName, "300", "")},
	}
	for day, answers := range days {
		Apply(g, "mcmId", answers, nil)
		if day < 2 {
			continue
		}
		if id := g.Sets["AAA"]["Gamma Box"].Identifiers["mcmId"]; id != "" {
			t.Fatalf("day %d: mcmId %s written beside the held listing", day+1, id)
		}
		want := []idfile.Review{
			held("1", `taken back from `+gamma+`, as the store's matching now refuses it (flap)`),
			review("2", "the store's matching places it on "+gamma+`, as it does mcmId "1"`),
		}
		if !slices.Equal(g.Review, want) {
			t.Fatalf("day %d: review\n got %+v\nwant %+v", day+1, g.Review, want)
		}
	}
}

// Store text reaches review.yaml valid and free of control characters, so
// one odd listing cannot stop the game's save.
func TestApplyCleansStoreText(t *testing.T) {
	g := base()
	a := ansT("90", mtgban.SealedRefused, "", "no\x1b[2J match\n")
	a.Name = "Caf\xe9 Box\r"
	b := ansT("21", mtgban.SealedSkipped, "", "single\x07 card")
	b.Name = "Beta\x00"
	Apply(g, "mcmId", []Answer{a, b}, nil)
	want := []idfile.Review{
		{Store: "mcmId", ID: "21", Name: "Beta", Hold: true,
			Reason: "taken back from " + beta + ", as the store's matching now skips it (single card)"},
		{Store: "mcmId", ID: "90", Name: "Caf� Box", Reason: "no[2J match"},
	}
	for _, w := range want {
		if !slices.Contains(g.Review, w) {
			t.Errorf("review lacks %+v: %+v", w, g.Review)
		}
	}
	if err := g.Save(t.TempDir()); err != nil {
		t.Fatalf("save: %v", err)
	}
}

func TestApplyLeavesOtherStores(t *testing.T) {
	runCase(t, "other store")
	runCase(t, "proposed refused")
}

func TestApplyKeepsUnmentioned(t *testing.T) {
	g := base()
	Apply(g, "mcmId", []Answer{ansT("62", mtgban.SealedByBridge, "300", "")}, nil)
	if g.Sets["AAA"]["Beta Box"].Identifiers["mcmId"] != "21" {
		t.Fatalf("Beta Box = %v", g.Sets["AAA"]["Beta Box"])
	}
	if !slices.Equal(g.Sets["BBB"]["Epsilon Pack"].Proposed, []string{"mcmId", "csiId"}) {
		t.Fatalf("Epsilon proposed = %v", g.Sets["BBB"]["Epsilon Pack"].Proposed)
	}
	i := slices.IndexFunc(g.Review, func(r idfile.Review) bool { return r.Store == "mcmId" && r.ID == "88" })
	if i < 0 || g.Review[i].Reason != "old" || g.Review[i].Hold {
		t.Fatalf("review 88 lost: %+v", g.Review)
	}
}

func TestApplyReviewKeepsStoreName(t *testing.T) {
	g := base()
	a := ansT("21", mtgban.SealedRefused, "", "x")
	a.Name = "The Store's Own Name"
	b := ansT("72", mtgban.SealedByName, "200", "")
	b.Name = "Another Store Name"
	Apply(g, "mcmId", []Answer{a, b}, nil)
	for _, r := range g.Review {
		switch r.ID {
		case "21":
			if r.Name != "The Store's Own Name" {
				t.Errorf("withdrawn row name %q", r.Name)
			}
		case "72":
			if r.Name != "Another Store Name" {
				t.Errorf("review row name %q", r.Name)
			}
		}
	}
}

// settlesNextRun are the cases whose new id waits only because the product
// held the id taken back that run: the next run proposes it, and the one
// after changes nothing.
var settlesNextRun = map[string][2]string{ // case -> new id, product name
	"withdrawal then new id": {"78", "Beta Box"},
	"new id then withdrawal": {"9", "Beta Box"},
}

func TestApplyTwice(t *testing.T) {
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		c := cases[name]
		g := base()
		Apply(g, storeOf(c), c.answers, c.absent)
		want := base()
		c.want(want)
		if next, ok := settlesNextRun[name]; ok {
			st := Apply(g, storeOf(c), c.answers, c.absent)
			if st.Proposed != 1 || g.Sets["AAA"][next[1]].Identifiers["mcmId"] != next[0] {
				t.Errorf("%s: second run did not propose %s: %+v", name, next[0], st)
			}
			dropReview(want, "mcmId", next[0])
			put(want, "AAA", next[1], "mcmId", next[0], "mcmId")
		}
		st := Apply(g, storeOf(c), c.answers, c.absent)
		if !gamesEqual(g, want) {
			t.Errorf("%s: second run changed the game\n got %+v\nwant %+v", name, g, want)
		}
		if st.Proposed != 0 || st.Withdrawn != 0 {
			t.Errorf("%s: second run stats = %+v", name, st)
		}
	}
}

func TestApplyHeldUntilCleared(t *testing.T) {
	g := base()
	a := []Answer{ansT("21", mtgban.SealedByName, "300", "")}
	Apply(g, "mcmId", a, nil)
	st := Apply(g, "mcmId", a, nil)
	if st.Proposed != 0 || g.Sets["AAA"]["Gamma Box"].Identifiers["mcmId"] != "" {
		t.Fatalf("held id proposed: %+v %+v", st, g.Sets["AAA"]["Gamma Box"])
	}
	dropReview(g, "mcmId", "21")
	st = Apply(g, "mcmId", a, nil)
	if st.Proposed != 1 || g.Sets["AAA"]["Gamma Box"].Identifiers["mcmId"] != "21" {
		t.Fatalf("cleared id not proposed: %+v %+v", st, g.Sets["AAA"]["Gamma Box"])
	}
}

func TestApplyVerifies(t *testing.T) {
	problems := check.Verify(base())
	if len(problems) != 0 {
		t.Fatalf("base: %v", problems)
	}
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		c := cases[name]
		g := base()
		Apply(g, storeOf(c), c.answers, c.absent)
		problems := check.Verify(g)
		if len(problems) != 0 {
			t.Errorf("%s: %v", name, problems)
		}
	}
}

func TestApplyRoundTrips(t *testing.T) {
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		c := cases[name]
		g := base()
		Apply(g, storeOf(c), c.answers, c.absent)
		dir := t.TempDir()
		if err := g.Save(dir); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := idfile.Load(dir)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !gamesEqual(got, g) {
			t.Errorf("%s: Save then Load differs\n got %+v\nwant %+v", name, got, g)
		}
	}
}

func TestApplyOrderIndependent(t *testing.T) {
	var all []Answer
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		if cases[name].store == "" {
			all = append(all, cases[name].answers...)
		}
	}
	g := base()
	Apply(g, "mcmId", all, nil)
	orders := [][]Answer{slices.Clone(all)}
	slices.Reverse(orders[0])
	for seed := range uint64(30) {
		r := rand.New(rand.NewPCG(seed, seed))
		shuffled := slices.Clone(all)
		r.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		orders = append(orders, shuffled)
	}
	for i, order := range orders {
		h := base()
		Apply(h, "mcmId", order, nil)
		if !gamesEqual(g, h) {
			t.Fatalf("order %d changed the result\n%+v\n%+v", i, g, h)
		}
	}
}

func TestApplyDropsReviewNowMapped(t *testing.T) {
	g := base()
	addReview(g, review("21", "x"))
	Apply(g, "mcmId", nil, nil)
	if slices.ContainsFunc(g.Review, func(r idfile.Review) bool { return r.ID == "21" }) {
		t.Fatalf("review row for mapped id 21 kept: %+v", g.Review)
	}
}

func TestApplyDropsReviewNowIgnored(t *testing.T) {
	g := base()
	addReview(g, review("5", "x"))
	Apply(g, "mcmId", nil, nil)
	if slices.ContainsFunc(g.Review, func(r idfile.Review) bool { return r.ID == "5" }) {
		t.Fatalf("review row for ignored id 5 kept: %+v", g.Review)
	}
}

func TestApplyCopiesSharedMaps(t *testing.T) {
	shared := map[string]string{"tcgplayerProductId": "200", "mcmId": "21"}
	empty := map[string]string{"tcgplayerProductId": "300"}
	g := &idfile.Game{Sets: sets{"AAA": {
		"Beta Box":  {Identifiers: shared, Proposed: []string{"mcmId"}},
		"Gamma Box": {Identifiers: empty},
	}}}
	Apply(g, "mcmId", []Answer{
		ansT("21", mtgban.SealedRefused, "", "x"),
		ansT("62", mtgban.SealedByName, "300", ""),
	}, nil)
	if shared["mcmId"] != "21" || len(empty) != 1 {
		t.Fatalf("a map the game shares was written into: %v %v", shared, empty)
	}
	if g.Sets["AAA"]["Gamma Box"].Identifiers["mcmId"] != "62" || g.Sets["AAA"]["Beta Box"].Identifiers["mcmId"] != "" {
		t.Fatalf("sets = %+v", g.Sets)
	}
}

// A created product must hold a store id, so one whose last id is taken
// back goes, and the held review row is what is left of it.
func TestApplyRemovesEmptiedCreatedProduct(t *testing.T) {
	g := base()
	drop(g, "BBB", "Made Proposed", "csiId")
	st := Apply(g, "mcmId", []Answer{ansT("61", mtgban.SealedRefused, "", "gone")}, nil)
	if _, ok := g.Sets["BBB"]["Made Proposed"]; ok {
		t.Fatalf("emptied created product kept: %+v", g.Sets["BBB"])
	}
	if st.Withdrawn != 1 || !slices.ContainsFunc(g.Review, func(r idfile.Review) bool { return r.ID == "61" && r.Hold }) {
		t.Fatalf("61 not held: %+v %+v", st, g.Review)
	}
	problems := check.Verify(g)
	if len(problems) != 0 {
		t.Fatalf("verify: %v", problems)
	}
}

func TestApplyUnknownStore(t *testing.T) {
	for _, store := range []string{"nope", "tcgplayerProductId"} {
		g := base()
		st := Apply(g, store, []Answer{ansT("62", mtgban.SealedByBridge, "300", "")}, nil)
		if st != (Stats{}) || !gamesEqual(g, base()) {
			t.Fatalf("%s changed things: %+v", store, st)
		}
	}
}

// known gives a game holding mcmIds 1 to n on products, beside other
// stores' ids, and as many mcmIds again in review.yaml and in ignore.yaml,
// which the floor does not count.
func known(n int) *idfile.Game {
	g := &idfile.Game{Sets: sets{"AAA": {}}}
	for id := 1; id <= n; id++ {
		s := strconv.Itoa(id)
		g.Sets["AAA"]["P"+s] = idfile.Product{Identifiers: map[string]string{
			"tcgplayerProductId": s, "mcmId": s, "csiId": "c" + s}}
		g.Review = append(g.Review, idfile.Review{Store: "mcmId", ID: strconv.Itoa(1000 + id), Name: "R" + s, Reason: "r"})
		g.Ignore = append(g.Ignore, idfile.Ignored{Store: "mcmId", ID: strconv.Itoa(2000 + id), Name: "I" + s, Reason: "r"})
	}
	g.Review = append(g.Review, idfile.Review{Store: "csiId", ID: "x", Name: "X", Reason: "r"})
	return g
}

// mention answers for ids 1 to k, padded so they need normalising, plus
// ids the files do not hold.
func mention(k int) []Answer {
	var out []Answer
	for id := 1; id <= k; id++ {
		out = append(out, ansT("0"+strconv.Itoa(id), mtgban.SealedRefused, "", "r"))
	}
	return append(out, ansT("1000", mtgban.SealedByName, "1", ""), ansT("1001", mtgban.SealedByName, "1", ""))
}

func TestShortPull(t *testing.T) {
	for _, c := range []struct {
		known, seen, floor int
		short              bool
	}{
		{20, 15, 75, false},
		{20, 14, 75, true},
		{40, 30, 75, false},
		{40, 29, 75, true},
		{19, 0, 75, false},
		{0, 0, 75, false},
		{20, 20, 75, false},
		{20, 0, 0, false},
		{20, 19, 100, true},
		{20, 20, 100, false},
		{20, 17, 90, true},
	} {
		err := ShortPull(known(c.known), "mcmId", mention(c.seen), c.floor)
		if (err != nil) != c.short {
			t.Errorf("%d known, %d seen, floor %d: err = %v, want short %v", c.known, c.seen, c.floor, err, c.short)
		}
		want := fmt.Sprintf("%d of the %d", c.seen, c.known)
		if err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%d known, %d seen: err %q does not say %q", c.known, c.seen, err, want)
		}
	}
}

// Ids in review.yaml or ignore.yaml may have left the store for good, so
// only ids on products count, of the store asked.
func TestShortPullCountsOnlyProducts(t *testing.T) {
	g := known(30)
	if err := ShortPull(g, "csiId", nil, DefaultFloor); err == nil {
		t.Error("csiId holds 30 ids on products and none was mentioned")
	}
	g = known(19)
	if err := ShortPull(g, "mcmId", nil, DefaultFloor); err != nil {
		t.Errorf("19 mcmIds on products, under the 20 counted: %v", err)
	}
	if err := ShortPull(known(20), "mcmId", mention(15), DefaultFloor); err != nil {
		t.Errorf("the review and ignore rows were counted: %v", err)
	}
}

func TestTooMany(t *testing.T) {
	for _, c := range []struct {
		known, proposed, withdrawn int
		many                       bool
	}{
		{0, 500, 0, false}, // a new store's first run
		{19, 51, 0, false},
		{20, 50, 0, false},
		{20, 51, 0, true},
		{10, 0, 5, false}, // half the ids, but few
		{10, 0, 6, true},
		{60, 0, 6, false},
		{59, 0, 6, true},
		{400, 0, 25, false},
		{400, 0, 26, true},
	} {
		err := TooMany(known(c.known), "mcmId", Stats{Proposed: c.proposed, Withdrawn: c.withdrawn})
		if (err != nil) != c.many {
			t.Errorf("%d known, %d proposed, %d withdrawn: err = %v, want too many %v", c.known, c.proposed, c.withdrawn, err, c.many)
		}
	}
}
