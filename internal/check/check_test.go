package check

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/mtgban/non-mtg-sealed/internal/datastore"
	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

type sets = map[string]map[string]idfile.Product

func products() []datastore.Product {
	return []datastore.Product{
		{TCGplayerID: 1, Name: "One", SetCode: "AAA"},
		{TCGplayerID: 2, Name: "Two", SetCode: "AAA"},
		{TCGplayerID: 3, Name: "Three", SetCode: "BBB"},
	}
}

// tcg is a product holding a TCGplayer id, plus any store ids given as
// name, id pairs.
func tcg(id string, more ...string) idfile.Product {
	p := idfile.Product{Identifiers: map[string]string{"tcgplayerProductId": id}}
	for i := 0; i+1 < len(more); i += 2 {
		p.Identifiers[more[i]] = more[i+1]
	}
	return p
}

// made is a product our list created: store ids only.
func made(more ...string) idfile.Product {
	p := idfile.Product{Identifiers: map[string]string{}}
	for i := 0; i+1 < len(more); i += 2 {
		p.Identifiers[more[i]] = more[i+1]
	}
	return p
}

func productEqual(a, b idfile.Product) bool {
	return slices.Equal(a.Proposed, b.Proposed) && maps.Equal(a.Identifiers, b.Identifiers)
}

func setsEqual(a, b sets) bool {
	return maps.EqualFunc(a, b, func(x, y map[string]idfile.Product) bool {
		return maps.EqualFunc(x, y, productEqual)
	})
}

// clone copies s deep enough that Sync cannot reach the original.
func clone(s sets) sets {
	out := sets{}
	for code, ps := range s {
		out[code] = map[string]idfile.Product{}
		for n, p := range ps {
			out[code][n] = idfile.Product{Identifiers: maps.Clone(p.Identifiers), Proposed: slices.Clone(p.Proposed)}
		}
	}
	return out
}

func reportEqual(a, b Report) bool {
	return a.Added == b.Added && a.Renamed == b.Renamed && a.Moved == b.Moved &&
		slices.Equal(a.Adopted, b.Adopted) && slices.Equal(a.Suffixed, b.Suffixed) &&
		slices.Equal(a.Gone, b.Gone) && slices.Equal(a.NoSet, b.NoSet) && slices.Equal(a.Unknown, b.Unknown)
}

func ref(set, name string) idfile.Ref { return idfile.Ref{SetCode: set, Name: name} }

func withProposed(p idfile.Product, s ...string) idfile.Product {
	p.Proposed = s
	return p
}

func TestSync(t *testing.T) {
	cases := []struct {
		name     string
		before   sets
		products []datastore.Product
		after    sets
		report   Report
	}{
		{"adds", sets{}, products(),
			sets{"AAA": {"One": tcg("1"), "Two": tcg("2")}, "BBB": {"Three": tcg("3")}},
			Report{Added: 3}},
		{"renames", sets{"AAA": {"Old": tcg("1", "mcmId", "7")}}, products()[:1],
			sets{"AAA": {"One": tcg("1", "mcmId", "7")}},
			Report{Renamed: 1}},
		{"moves", sets{"OLD": {"Three": withProposed(tcg("3", "csiId", "x"), "csiId")}}, products()[2:],
			sets{"BBB": {"Three": withProposed(tcg("3", "csiId", "x"), "csiId")}},
			Report{Moved: 1}},
		{"moves and renames", sets{"OLD": {"Old": tcg("3"), "Stay": tcg("8", "mcmId", "4")}}, products()[2:],
			sets{"OLD": {"Stay": tcg("8", "mcmId", "4")}, "BBB": {"Three": tcg("3")}},
			Report{Moved: 1, Renamed: 1, Gone: []string{"8"}}},
		{"keeps gone", sets{"AAA": {"Nine": tcg("9", "mcmId", "5"), "Ten": tcg("10")}}, nil,
			sets{"AAA": {"Nine": tcg("9", "mcmId", "5"), "Ten": tcg("10")}},
			Report{Gone: []string{"9", "10"}}},
		{"adopts", sets{"AAA": {"One": withProposed(made("mcmId", "7", "csiId", "c"), "csiId")}}, products()[:1],
			sets{"AAA": {"One": withProposed(tcg("1", "mcmId", "7", "csiId", "c"), "csiId")}},
			Report{Adopted: []idfile.Ref{ref("AAA", "One")}}},
		{"adoption needs the exact name", sets{"AAA": {"one": made("mcmId", "7")}}, products()[:1],
			sets{"AAA": {"one": made("mcmId", "7"), "One": tcg("1")}},
			Report{Added: 1}},
		{"adoption needs the set", sets{"BBB": {"One": made("mcmId", "7")}}, products()[:1],
			sets{"BBB": {"One": made("mcmId", "7")}, "AAA": {"One": tcg("1")}},
			Report{Added: 1, NoSet: []idfile.Ref{ref("BBB", "One")}}},
		{"created left alone", sets{"AAA": {"Made": made("scgId", "s")}}, products()[:2],
			sets{"AAA": {"Made": made("scgId", "s"), "One": tcg("1"), "Two": tcg("2")}},
			Report{Added: 2}},
		{"created in a set the datastore lacks", sets{"ZZZ": {"Made": made("scgId", "s")}}, products()[:1],
			sets{"ZZZ": {"Made": made("scgId", "s")}, "AAA": {"One": tcg("1")}},
			Report{Added: 1, NoSet: []idfile.Ref{ref("ZZZ", "Made")}}},
		{"created entry found", sets{"AAA": {"Made": made("scgId", "s")}},
			[]datastore.Product{{TCGplayerID: 1, Name: "One", SetCode: "AAA"}, {Name: "Made", SetCode: "AAA"}},
			sets{"AAA": {"Made": made("scgId", "s"), "One": tcg("1")}},
			Report{Added: 1}},
		{"created entry unknown", sets{"AAA": {"Made": made("scgId", "s"), "Has": tcg("5")}},
			[]datastore.Product{{TCGplayerID: 5, Name: "Has", SetCode: "AAA"}, {Name: "Has", SetCode: "AAA"}, {Name: "Other", SetCode: "AAA"}},
			sets{"AAA": {"Made": made("scgId", "s"), "Has": tcg("5")}},
			Report{Unknown: []idfile.Ref{ref("AAA", "Has"), ref("AAA", "Other")}}},
		{"collision on an addition", sets{"AAA": {"One": tcg("9", "mcmId", "1")}}, products()[:1],
			sets{"AAA": {"One": tcg("9", "mcmId", "1"), "One [1]": tcg("1")}},
			Report{Added: 1, Suffixed: []idfile.Ref{ref("AAA", "One [1]")}, Gone: []string{"9"}}},
		{"collision on a rename", sets{"AAA": {"One": tcg("9"), "Old": tcg("1", "mcmId", "4")}}, products()[:1],
			sets{"AAA": {"One": tcg("9"), "One [1]": tcg("1", "mcmId", "4")}},
			Report{Renamed: 1, Suffixed: []idfile.Ref{ref("AAA", "One [1]")}, Gone: []string{"9"}}},
		{"collision with a created product on a rename", sets{"AAA": {"One": made("mcmId", "8"), "Old": tcg("1")}}, products()[:1],
			sets{"AAA": {"One": made("mcmId", "8"), "One [1]": tcg("1")}},
			Report{Renamed: 1, Suffixed: []idfile.Ref{ref("AAA", "One [1]")}}},
		{"collision on a move", sets{"BBB": {"Three": made("csiId", "c")}, "OLD": {"Three": tcg("3", "mcmId", "2")}}, products()[2:],
			sets{"BBB": {"Three": made("csiId", "c"), "Three [3]": tcg("3", "mcmId", "2")}},
			Report{Moved: 1, Renamed: 1, Suffixed: []idfile.Ref{ref("BBB", "Three [3]")}}},
		{"suffix kept quietly", sets{"AAA": {"One": tcg("9"), "One [1]": tcg("1")}}, products()[:1],
			sets{"AAA": {"One": tcg("9"), "One [1]": tcg("1")}},
			Report{Gone: []string{"9"}}},
		{"suffix dropped", sets{"AAA": {"One [1]": tcg("1", "mcmId", "3")}}, products()[:1],
			sets{"AAA": {"One": tcg("1", "mcmId", "3")}},
			Report{Renamed: 1}},
		{"swapped names", sets{"AAA": {"One": tcg("2"), "Two": tcg("1")}}, products()[:2],
			sets{"AAA": {"One": tcg("1"), "Two": tcg("2")}},
			Report{Renamed: 2}},
		{"one name twice in the datastore", sets{},
			[]datastore.Product{{TCGplayerID: 4, Name: "Box", SetCode: "S"}, {TCGplayerID: 5, Name: "Box", SetCode: "S"}},
			sets{"S": {"Box": tcg("4"), "Box [5]": tcg("5")}},
			Report{Added: 2, Suffixed: []idfile.Ref{ref("S", "Box [5]")}}},
		{"suffixed name taken too", sets{"S": {"Box": tcg("4"), "Box [5]": made("mcmId", "1")}},
			[]datastore.Product{{TCGplayerID: 4, Name: "Box", SetCode: "S"}, {TCGplayerID: 5, Name: "Box", SetCode: "S"}},
			sets{"S": {"Box": tcg("4"), "Box [5]": made("mcmId", "1"), "Box [5] [5]": tcg("5")}},
			Report{Added: 1, Suffixed: []idfile.Ref{ref("S", "Box [5] [5]")}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := &idfile.Game{Sets: clone(c.before)}
			r := Sync(g, c.products)
			if !setsEqual(g.Sets, c.after) {
				t.Errorf("sets\n got %+v\nwant %+v", g.Sets, c.after)
			}
			if !reportEqual(r, c.report) {
				t.Errorf("report\n got %+v\nwant %+v", r, c.report)
			}
			again := Sync(g, c.products)
			if again.Added != 0 || again.Renamed != 0 || again.Moved != 0 || len(again.Adopted) != 0 || len(again.Suffixed) != 0 {
				t.Errorf("second run changed something: %+v", again)
			}
			if !setsEqual(g.Sets, c.after) {
				t.Errorf("second run changed the sets: %+v", g.Sets)
			}
		})
	}
}

func TestSyncNilSets(t *testing.T) {
	g := &idfile.Game{}
	r := Sync(g, products()[:1])
	if r.Added != 1 || len(g.Sets["AAA"]) != 1 {
		t.Fatalf("report %+v, sets %+v", r, g.Sets)
	}
}

func TestSyncDropsEmptiedSet(t *testing.T) {
	g := &idfile.Game{Sets: clone(sets{"OLD": {"Three": tcg("3")}})}
	Sync(g, products()[2:])
	if _, ok := g.Sets["OLD"]; ok {
		t.Fatalf("emptied set kept: %+v", g.Sets)
	}
}

func TestVerify(t *testing.T) {
	tests := []struct {
		name string
		g    idfile.Game
		want []string // substrings, one per expected line
	}{
		{"clean", idfile.Game{Sets: sets{
			"A": {
				"One":  withProposed(tcg("1", "mcmId", "5"), "mcmId"),
				"Two":  tcg("2"),
				"Made": made("csiId", "c"),
				"Also": made("scgId", "s"),
			},
			"B": {"Made": made("csiId", "d")},
		}, Ignore: []idfile.Ignored{{Store: "csiId", ID: "z", Name: "n", Reason: "r"}}}, nil},
		{"shared tcgplayer id", idfile.Game{Sets: sets{
			"A": {"x": tcg("4")}, "B": {"y": tcg("4")},
		}}, []string{`products "x" (set "A"), "y" (set "B") share tcgplayerProductId "4"`}},
		{"shared store id", idfile.Game{Sets: sets{
			"A": {"x": tcg("7", "scgId", "q"), "y": made("scgId", "q")},
		}}, []string{`products "x" (set "A"), "y" (set "A") share scgId "q"`}},
		{"same id two stores", idfile.Game{Sets: sets{
			"A": {"x": tcg("7", "csiId", "q"), "y": made("scgId", "q")},
		}}, nil},
		{"bad tcgplayer id", idfile.Game{Sets: sets{"A": {"x": tcg("0")}}},
			[]string{`product "x" of set "A"`, "tcgplayerProductId"}},
		{"padded id", idfile.Game{Sets: sets{"A": {"x": tcg("1", "csiId", " c")}}},
			[]string{`product "x" of set "A"`, "csiId"}},
		{"unnormalised id", idfile.Game{Sets: sets{"A": {"x": tcg("01")}}},
			[]string{`product "x" of set "A"`, "tcgplayerProductId"}},
		{"empty id", idfile.Game{Sets: sets{"A": {"x": tcg("1", "csiId", "")}}},
			[]string{`product "x" of set "A"`, "csiId"}},
		{"unknown identifier", idfile.Game{Sets: sets{"A": {"x": tcg("5", "bogusId", "1")}}},
			[]string{`product "x" of set "A"`, "bogusId"}},
		{"unknown proposed store", idfile.Game{Sets: sets{"A": {"x": withProposed(tcg("5"), "bogusId")}}},
			[]string{`product "x" of set "A"`, "bogusId"}},
		{"proposed without id", idfile.Game{Sets: sets{"A": {"x": withProposed(tcg("5", "mcmId", "1"), "csiId")}}},
			[]string{`product "x" of set "A" proposes csiId but has no csiId id`}},
		{"proposed tcgplayer", idfile.Game{Sets: sets{"A": {"x": withProposed(tcg("5"), "tcgplayerProductId")}}},
			[]string{`product "x" of set "A"`, "tcgplayerProductId"}},
		{"created without store id", idfile.Game{Sets: sets{"A": {"x": made()}}},
			[]string{`product "x" of set "A" has neither a tcgplayerProductId nor a store id`}},
		{"empty name", idfile.Game{Sets: sets{"A": {"": tcg("5")}}},
			[]string{`set "A" has a product with no name`}},
		{"empty slug", idfile.Game{Sets: sets{"A": {"***": made("mcmId", "1")}}},
			[]string{`product "***" of set "A"`, "slug"}},
		{"digit slug", idfile.Game{Sets: sets{"A": {"2024!": made("mcmId", "1")}}},
			[]string{`product "2024!" of set "A"`, "slug", `"2024"`}},
		{"shared slug", idfile.Game{Sets: sets{"A": {"Big Box": made("mcmId", "1"), "big-box": made("mcmId", "2")}}},
			[]string{`created products "Big Box", "big-box" of set "A" share the slug "big-box"`}},
		{"slug of a catalog product is free", idfile.Game{Sets: sets{"A": {"***": tcg("5"), "Big Box": tcg("6"), "big-box": made("mcmId", "2")}}}, nil},
		{"typographic quote", idfile.Game{Sets: sets{"A": {"Trainer’s Box": tcg("5")}}},
			[]string{`product "Trainer’s Box" of set "A"`, "typographic"}},
		{"typographic double quote", idfile.Game{Sets: sets{"A": {"“Box”": tcg("5")}}},
			[]string{"typographic"}},
		{"empty set code", idfile.Game{Sets: sets{"": {"x": tcg("5"), "y": tcg("6")}}},
			[]string{`products "x", "y" are in a set with an empty code`}},
		{"control character", idfile.Game{Sets: sets{"A": {"evil\x1b[2J": tcg("5")}}},
			[]string{`product "evil\x1b[2J" of set "A"`, "control character"}},
		{"line break", idfile.Game{Sets: sets{"A": {"a\nb": made("mcmId", "1")}}},
			[]string{`product "a\nb" of set "A"`, "control character"}},
		{"invalid utf-8", idfile.Game{Sets: sets{"A": {"Caf\xe9 Box": tcg("5")}}},
			[]string{`product "Caf\xe9 Box" of set "A"`, "UTF-8"}},
		{"space around a created name", idfile.Game{Sets: sets{"A": {"Box ": made("mcmId", "1")}}},
			[]string{`product "Box " of set "A"`, "space around"}},
		{"space around a catalog name is the datastore's", idfile.Game{Sets: sets{"A": {" Box": tcg("5")}}}, nil},
		{"in set and ignore", idfile.Game{Sets: sets{"A": {"x": tcg("9", "mcmId", "12")}},
			Ignore: []idfile.Ignored{{Store: "mcmId", ID: "12", Name: "n", Reason: "r"}}},
			[]string{`product "x" of set "A" has mcmId "12" that is also in ignore.yaml`}},
		{"ignored incomplete", idfile.Game{Ignore: []idfile.Ignored{{Store: "csiId", ID: "k"}}},
			[]string{"csiId", "\"k\"", "reason"}},
		{"ignored no store", idfile.Game{Ignore: []idfile.Ignored{{ID: "k", Reason: "r"}}},
			[]string{"\"k\"", "store"}},
		{"ignored no id", idfile.Game{Ignore: []idfile.Ignored{{Store: "scgId", Reason: "r"}}},
			[]string{"ignored entry (store \"scgId\", id \"\") lacks its id"}},
		{"ignored unknown store", idfile.Game{Ignore: []idfile.Ignored{{Store: "bogusId", ID: "k", Reason: "r"}}},
			[]string{"ignored entry (store \"bogusId\", id \"k\") names an unknown store"}},
		{"ignored tcgplayer", idfile.Game{Ignore: []idfile.Ignored{{Store: "tcgplayerProductId", ID: "1", Reason: "r"}}},
			[]string{"names an unknown store"}},
		{"ignored twice", idfile.Game{Ignore: []idfile.Ignored{
			{Store: "mcmId", ID: "12", Reason: "r"}, {Store: "csiId", ID: "12", Reason: "r"},
			{Store: "mcmId", ID: "12", Reason: "s"}, {Store: "mcmId", ID: "12", Reason: "t"},
		}}, []string{"ignore.yaml lists mcmId \"12\" more than once"}},
		{"clean review", idfile.Game{Sets: sets{"A": {"x": tcg("1", "mcmId", "5")}},
			Ignore: []idfile.Ignored{{Store: "mcmId", ID: "6", Reason: "r"}},
			Review: []idfile.Review{{Store: "mcmId", ID: "7", Reason: "r", Hold: true}, {Store: "csiId", ID: "5", Reason: "r"}}}, nil},
		{"in set and review", idfile.Game{Sets: sets{"A": {"x": tcg("9", "mcmId", "12")}},
			Review: []idfile.Review{{Store: "mcmId", ID: "12", Reason: "r"}}},
			[]string{`product "x" of set "A" has mcmId "12" that is also in review.yaml`}},
		{"in ignore and review", idfile.Game{
			Ignore: []idfile.Ignored{{Store: "scgId", ID: "q", Reason: "r"}},
			Review: []idfile.Review{{Store: "scgId", ID: "q", Reason: "r"}}},
			[]string{"scgId \"q\" is in both ignore.yaml and review.yaml"}},
		{"review no reason", idfile.Game{Review: []idfile.Review{{Store: "csiId", ID: "k"}}},
			[]string{"review entry (store \"csiId\", id \"k\") lacks its reason"}},
		{"review no id", idfile.Game{Review: []idfile.Review{{Store: "scgId", Reason: "r"}}},
			[]string{"review entry (store \"scgId\", id \"\") lacks its id"}},
		{"review unknown store", idfile.Game{Review: []idfile.Review{{Store: "bogusId", ID: "k", Reason: "r"}}},
			[]string{"review entry (store \"bogusId\", id \"k\") names an unknown store"}},
		{"reviewed twice", idfile.Game{Review: []idfile.Review{
			{Store: "mcmId", ID: "12", Reason: "r"}, {Store: "mcmId", ID: "12", Reason: "s"},
		}}, []string{"review.yaml lists mcmId \"12\" more than once"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Verify(&tc.g)
			if (len(got) == 0) != (len(tc.want) == 0) || len(got) > 1 {
				t.Fatalf("got %q, want one line with %q", got, tc.want)
			}
			if len(got) == 0 {
				return
			}
			for _, w := range tc.want {
				if !strings.Contains(got[0], w) {
					t.Errorf("line %q lacks %q", got[0], w)
				}
			}
		})
	}
}

func TestNameError(t *testing.T) {
	for _, c := range []struct {
		name    string
		created bool
		want    string // a substring of the error, "" for none
	}{
		{"Booster Box", true, ""},
		{"Pokémon Box (Japanese)", true, ""},
		{"", false, "no name"},
		{"a\x00b", false, "control character"},
		{"a\u0085b", true, "control character"},
		{"\xff", false, "UTF-8"},
		{"Ash’s Box", false, "typographic"},
		{" Box", true, "space around"},
		{" Box", false, ""},
		{"Box\t", false, "control character"},
	} {
		err := NameError(c.name, c.created)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("NameError(%q, %v) = %v", c.name, c.created, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("NameError(%q, %v) = %v, want %q", c.name, c.created, err, c.want)
		}
	}
}

// Read refuses two entries sharing a TCGplayer id, but Sync, called with
// them, keeps the first and moves nothing.
func TestSyncDuplicateProduct(t *testing.T) {
	g := &idfile.Game{}
	r := Sync(g, []datastore.Product{{TCGplayerID: 7, Name: "First", SetCode: "S"}, {TCGplayerID: 7, Name: "Second", SetCode: "T"}})
	want := sets{"S": {"First": tcg("7")}}
	if !setsEqual(g.Sets, want) || r.Added != 1 || r.Moved != 0 || r.Renamed != 0 {
		t.Fatalf("report %+v, sets %+v", r, g.Sets)
	}
}

func TestVerifySorted(t *testing.T) {
	g := &idfile.Game{Sets: sets{
		"B": {"x": made()},
		"A": {"y": tcg("0"), "z": made()},
	}, Review: []idfile.Review{{Store: "csiId", ID: "k"}}}
	got := Verify(g)
	if len(got) != 4 || !slices.IsSorted(got) {
		t.Fatalf("got %q, want four sorted lines", got)
	}
}

func TestPlainQuotes(t *testing.T) {
	for in, want := range map[string]string{
		"Trainer’s Box":     "Trainer's Box",
		"‘Box’":             "'Box'",
		"“Box” Set":         `"Box" Set`,
		`Plain 'and' "so"`:  `Plain 'and' "so"`,
		"«Box» ‚low‛ „low‟": "«Box» ‚low‛ „low‟",
	} {
		got := PlainQuotes(in)
		if got != want {
			t.Errorf("PlainQuotes(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCreatedSlug(t *testing.T) {
	for _, tc := range []struct{ name, slug, err string }{
		{"Big Box!", "big-box", ""},
		{"***", "", "its name has an empty slug"},
		{"2024!", "2024", `its name's slug "2024" is all digits`},
		{"2024 Box", "2024-box", ""},
	} {
		slug, err := CreatedSlug(tc.name)
		got := ""
		if err != nil {
			got = err.Error()
		}
		if slug != tc.slug || got != tc.err {
			t.Errorf("CreatedSlug(%q) = %q, %q; want %q, %q", tc.name, slug, got, tc.slug, tc.err)
		}
	}
}

func magicGame(p idfile.Product) *idfile.Game {
	return &idfile.Game{Name: idfile.Magic, Sets: sets{"DSK": {"Duskmourn Booster Box": p}}}
}

func TestVerifyMagicHasNoCreatedProducts(t *testing.T) {
	if got := Verify(magicGame(made("csiId", "390123"))); len(got) != 0 {
		t.Errorf("csiId only: %v", got)
	}
	// A name no slug could be minted from is fine: nothing is created here.
	g := &idfile.Game{Name: idfile.Magic, Sets: sets{"DSK": {"12345": made("csiId", "1")}}}
	if got := Verify(g); len(got) != 0 {
		t.Errorf("all-digit name: %v", got)
	}
	if got := Verify(magicGame(idfile.Product{})); len(got) != 1 || !strings.Contains(got[0], "has no id") {
		t.Errorf("no ids: %v", got)
	}
	got := Verify(magicGame(withProposed(made("csiId", "390123"), "csiId")))
	if len(got) != 1 || !strings.Contains(got[0], "proposed") {
		t.Errorf("proposed: %v", got)
	}
}

func TestVerifyOtherGamesRefuseMagicNames(t *testing.T) {
	g := &idfile.Game{Name: "lorcana", Sets: sets{"1": {"Booster Box": tcg("5", "cardKingdomId", "7")}}}
	got := Verify(g)
	if len(got) != 1 || !strings.Contains(got[0], `has unknown identifier "cardKingdomId"`) {
		t.Errorf("got %v", got)
	}
}

func TestVerifyMagicRefusesIgnoreAndReview(t *testing.T) {
	g := magicGame(made("csiId", "1"))
	g.Ignore = []idfile.Ignored{{Store: "csiId", ID: "9", Name: "x", Reason: "r"}}
	g.Review = []idfile.Review{{Store: "csiId", ID: "8", Name: "y", Reason: "r"}}
	got := strings.Join(Verify(g), "\n")
	for _, f := range []string{"ignore.yaml", "review.yaml"} {
		if !strings.Contains(got, f+" is not used for magic") {
			t.Errorf("%s not reported: %q", f, got)
		}
	}
}
