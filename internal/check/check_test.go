package check

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/mtgban/non-mtg-sealed/internal/datastore"
	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

func products() []datastore.Product {
	return []datastore.Product{
		{TCGplayerID: 1, Name: "One", SetCode: "AAA"},
		{TCGplayerID: 2, Name: "Two", SetCode: "AAA"},
		{TCGplayerID: 3, Name: "Three", SetCode: "BBB"},
	}
}

func TestSyncAdds(t *testing.T) {
	g := &idfile.Game{Sets: map[string][]idfile.Entry{}}
	r := Sync(g, products())
	if r.Added != 3 || r.Renamed != 0 || r.Moved != 0 || len(r.Gone) != 0 {
		t.Fatalf("report = %+v", r)
	}
	if len(g.Sets["AAA"]) != 2 || len(g.Sets["BBB"]) != 1 {
		t.Fatalf("sets = %+v", g.Sets)
	}
	for _, es := range g.Sets {
		for _, e := range es {
			if len(e.Identifiers) != 0 || e.Name == "" {
				t.Errorf("entry %+v", e)
			}
		}
	}
}

func TestSyncRenames(t *testing.T) {
	ids := map[string][]string{"mcmId": {"7"}}
	g := &idfile.Game{Sets: map[string][]idfile.Entry{
		"AAA": {{TCGplayerProductID: 1, Name: "Old", Identifiers: ids}},
	}}
	r := Sync(g, products()[:1])
	if r.Renamed != 1 || r.Added != 0 {
		t.Fatalf("report = %+v", r)
	}
	e := g.Sets["AAA"][0]
	if e.Name != "One" || !slices.Equal(e.Identifiers["mcmId"], []string{"7"}) {
		t.Fatalf("entry = %+v", e)
	}
}

func TestSyncMoves(t *testing.T) {
	g := &idfile.Game{Sets: map[string][]idfile.Entry{
		"OLD": {{TCGplayerProductID: 3, Name: "Three", Identifiers: map[string][]string{"csiId": {"x"}}, Proposed: []string{"csiId"}}},
	}}
	r := Sync(g, products()[2:])
	if r.Moved != 1 || r.Added != 0 || r.Renamed != 0 {
		t.Fatalf("report = %+v", r)
	}
	if _, ok := g.Sets["OLD"]; ok {
		t.Fatalf("old set still present: %+v", g.Sets)
	}
	e := g.Sets["BBB"][0]
	if !slices.Equal(e.Identifiers["csiId"], []string{"x"}) || !slices.Equal(e.Proposed, []string{"csiId"}) {
		t.Fatalf("entry = %+v", e)
	}
}

func TestSyncMoveKeepsOldSet(t *testing.T) {
	stay := idfile.Entry{TCGplayerProductID: 8, Name: "Eight", Identifiers: map[string][]string{"mcmId": {"4"}}, Proposed: []string{"mcmId"}}
	g := &idfile.Game{Sets: map[string][]idfile.Entry{
		"OLD": {{TCGplayerProductID: 3, Name: "Three"}, stay},
	}}
	r := Sync(g, products()[2:])
	if r.Moved != 1 || !slices.Equal(r.Gone, []int{8}) {
		t.Fatalf("report = %+v", r)
	}
	if old := g.Sets["OLD"]; len(old) != 1 || !entryEqual(old[0], stay) {
		t.Fatalf("old set = %+v, want only %+v", old, stay)
	}
	if moved := g.Sets["BBB"]; len(moved) != 1 || moved[0].TCGplayerProductID != 3 {
		t.Fatalf("BBB = %+v", moved)
	}
}

func entryEqual(a, b idfile.Entry) bool {
	return a.TCGplayerProductID == b.TCGplayerProductID && a.Name == b.Name &&
		slices.Equal(a.Proposed, b.Proposed) &&
		maps.EqualFunc(a.Identifiers, b.Identifiers, slices.Equal[[]string])
}

func TestSyncKeepsGone(t *testing.T) {
	g := &idfile.Game{Sets: map[string][]idfile.Entry{
		"AAA": {{TCGplayerProductID: 9, Name: "Nine", Identifiers: map[string][]string{"mcmId": {"5"}}}},
	}}
	r := Sync(g, nil)
	if !slices.Equal(r.Gone, []int{9}) {
		t.Fatalf("gone = %v", r.Gone)
	}
	if len(g.Sets["AAA"]) != 1 || g.Sets["AAA"][0].Identifiers["mcmId"][0] != "5" {
		t.Fatalf("sets = %+v", g.Sets)
	}
}

func TestSyncTwiceIsQuiet(t *testing.T) {
	g := &idfile.Game{Sets: map[string][]idfile.Entry{
		"OLD": {{TCGplayerProductID: 3, Name: "x"}, {TCGplayerProductID: 9, Name: "Nine"}},
	}}
	Sync(g, products())
	r := Sync(g, products())
	if r.Added != 0 || r.Renamed != 0 || r.Moved != 0 {
		t.Fatalf("second report = %+v", r)
	}
	if !slices.Equal(r.Gone, []int{9}) {
		t.Fatalf("gone = %v", r.Gone)
	}
}

func TestVerify(t *testing.T) {
	ids := func(store string, v ...string) map[string][]string { return map[string][]string{store: v} }
	tests := []struct {
		name string
		g    idfile.Game
		want []string // substrings, one per expected line
	}{
		{"clean", idfile.Game{Sets: map[string][]idfile.Entry{
			"A": {{TCGplayerProductID: 1, Identifiers: ids("mcmId", "5"), Proposed: []string{"mcmId"}}, {TCGplayerProductID: 2}},
		}, Ignore: []idfile.Ignored{{Store: "csiId", ID: "z", Name: "n", Reason: "r"}}}, nil},
		{"duplicate product", idfile.Game{Sets: map[string][]idfile.Entry{
			"A": {{TCGplayerProductID: 4}}, "B": {{TCGplayerProductID: 4}},
		}}, []string{"product 4"}},
		{"repeated product", idfile.Game{Sets: map[string][]idfile.Entry{
			"B": {{TCGplayerProductID: 4}},
			"A": {{TCGplayerProductID: 4}},
		}}, []string{"product 4 appears 2 times, in sets A, B"}},
		{"bad product id", idfile.Game{Sets: map[string][]idfile.Entry{
			"A": {{TCGplayerProductID: 0}},
		}}, []string{"product 0"}},
		{"unknown store", idfile.Game{Sets: map[string][]idfile.Entry{
			"A": {{TCGplayerProductID: 5, Identifiers: ids("bogusId", "1")}},
		}}, []string{"product 5", "bogusId"}},
		{"unknown proposed store", idfile.Game{Sets: map[string][]idfile.Entry{
			"A": {{TCGplayerProductID: 5, Proposed: []string{"bogusId"}}},
		}}, []string{"product 5", "bogusId"}},
		{"empty id", idfile.Game{Sets: map[string][]idfile.Entry{
			"A": {{TCGplayerProductID: 6, Identifiers: ids("csiId", "")}},
		}}, []string{"product 6", "csiId"}},
		{"shared id", idfile.Game{Sets: map[string][]idfile.Entry{
			"A": {{TCGplayerProductID: 7, Identifiers: ids("scgId", "q")}, {TCGplayerProductID: 8, Identifiers: ids("scgId", "q")}},
		}}, []string{"products 7, 8", "scgId", "\"q\""}},
		{"in set and ignore", idfile.Game{Sets: map[string][]idfile.Entry{
			"A": {{TCGplayerProductID: 9, Identifiers: ids("mcmId", "12")}},
		}, Ignore: []idfile.Ignored{{Store: "mcmId", ID: "12", Name: "n", Reason: "r"}}}, []string{"product 9", "mcmId", "12", "ignore"}},
		{"proposed without ids", idfile.Game{Sets: map[string][]idfile.Entry{
			"A": {{TCGplayerProductID: 10, Identifiers: ids("mcmId", "1"), Proposed: []string{"csiId"}}},
		}}, []string{"product 10", "csiId"}},
		{"ignored incomplete", idfile.Game{Ignore: []idfile.Ignored{{Store: "csiId", ID: "k"}}},
			[]string{"csiId", "\"k\"", "reason"}},
		{"ignored no store", idfile.Game{Ignore: []idfile.Ignored{{ID: "k", Reason: "r"}}},
			[]string{"\"k\"", "store"}},
		{"ignored no id", idfile.Game{Ignore: []idfile.Ignored{{Store: "scgId", Reason: "r"}}},
			[]string{"ignored entry (store \"scgId\", id \"\") lacks its id"}},
		{"ignored unknown store", idfile.Game{Ignore: []idfile.Ignored{{Store: "bogusId", ID: "k", Reason: "r"}}},
			[]string{"ignored entry (store \"bogusId\", id \"k\") names an unknown store"}},
		{"ignored twice", idfile.Game{Ignore: []idfile.Ignored{
			{Store: "mcmId", ID: "12", Reason: "r"}, {Store: "csiId", ID: "12", Reason: "r"},
			{Store: "mcmId", ID: "12", Reason: "s"}, {Store: "mcmId", ID: "12", Reason: "t"},
		}}, []string{"ignore.yaml lists mcmId \"12\" more than once"}},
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
			if !slices.IsSorted(got) {
				t.Errorf("not sorted: %q", got)
			}
		})
	}
}
