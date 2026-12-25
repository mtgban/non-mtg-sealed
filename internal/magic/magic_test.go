package magic

import (
	"maps"
	"slices"
	"testing"

	"github.com/mtgban/non-mtg-sealed/internal/datastore"
	"github.com/mtgban/non-mtg-sealed/internal/idfile"
	"github.com/mtgban/non-mtg-sealed/internal/prices"
	"github.com/mtgban/non-mtg-sealed/internal/propose"
)

func product(proposed []string, ids ...string) idfile.Product {
	p := idfile.Product{Proposed: proposed, Identifiers: map[string]string{}}
	for i := 0; i < len(ids); i += 2 {
		p.Identifiers[ids[i]] = ids[i+1]
	}
	return p
}

func same(a, b map[string]idfile.Product) bool {
	return maps.EqualFunc(a, b, func(p, q idfile.Product) bool {
		return maps.Equal(p.Identifiers, q.Identifiers) && slices.Equal(p.Proposed, q.Proposed)
	})
}

func TestFill(t *testing.T) {
	csi := []string{"csiId"}
	g := &idfile.Game{Name: idfile.Magic, Sets: map[string]map[string]idfile.Product{"AAA": {
		"Given":     product(csi, "csiId", "1", "scgId", "s"),
		"Elsewhere": product(csi, "csiId", "2"),
		"Ours":      product(csi, "csiId", "3"),
		"By Hand":   product(nil, "csiId", "1"),
		"Gone":      product(csi, "csiId", "4"),
	}}}
	dropped := New([]datastore.MagicProduct{
		{SetCode: "AAA", Name: "Given", UUID: "u1", Identifiers: map[string]string{"csiId": "1"}},
		{SetCode: "AAA", Name: "Elsewhere", UUID: "u2"},
		{SetCode: "AAA", Name: "Ours", UUID: "u3", Identifiers: map[string]string{"scgId": "9"}},
		{SetCode: "AAA", Name: "By Hand", UUID: "u4"},
		{SetCode: "BBB", Name: "Teferi’s Box", UUID: "u5", Identifiers: map[string]string{"csiId": "2"}},
	}).Fill(g)
	if want := []string{`"Elsewhere" (set "AAA"): csiId "2"`, `"Given" (set "AAA"): csiId "1"`}; !slices.Equal(dropped, want) {
		t.Errorf("dropped %q, want %q", dropped, want)
	}
	want := map[string]map[string]idfile.Product{
		"AAA": {
			"Given":     product(nil, "scgId", "s"),
			"Elsewhere": product(nil),
			"Ours":      product(csi, "csiId", "3"),
			"By Hand":   product(nil, "csiId", "1"),
			"Gone":      product(csi, "csiId", "4"),
		},
		"BBB": {"Teferi's Box": {}},
	}
	if !maps.EqualFunc(g.Sets, want, same) {
		t.Errorf("sets %v, want %v", g.Sets, want)
	}
}

// TestAnswersFollowARename has MTGJSON rename two products: a proposed id
// follows its listing to the new name, one confirmed by hand stays.
func TestAnswersFollowARename(t *testing.T) {
	g := &idfile.Game{Name: idfile.Magic, Sets: map[string]map[string]idfile.Product{"AAA": {
		"Old Box":    product([]string{"csiId"}, "csiId", "1"),
		"Old Bundle": product(nil, "csiId", "2"),
		"Unpriced":   product([]string{"csiId"}, "csiId", "3"),
	}}}
	c := New([]datastore.MagicProduct{
		{SetCode: "AAA", Name: "New Box", UUID: "u1"},
		{SetCode: "AAA", Name: "New Bundle", UUID: "u2"},
		{SetCode: "AAA", Name: "Given", UUID: "u3", Identifiers: map[string]string{"csiId": "7"}},
	})
	c.Fill(g)
	answers, unknown := c.Answers(g, "csiId", []prices.Listing{
		{StoreID: "1", ProductID: "u1"},
		{StoreID: "2", ProductID: "u2"},
		{StoreID: "7", ProductID: "u2"}, // MTGJSON has it on another product
		{StoreID: "8", ProductID: "u3"}, // MTGJSON has another id there
		{StoreID: "9", ProductID: "unknown"},
	})
	if unknown != 1 {
		t.Errorf("%d unknown, want 1", unknown)
	}
	propose.Apply(g, "csiId", answers)
	want := map[string]idfile.Product{
		"Old Box":    product(nil),
		"New Box":    product([]string{"csiId"}, "csiId", "1"),
		"Old Bundle": product(nil, "csiId", "2"),
		"New Bundle": {},
		"Given":      {},
		"Unpriced":   product([]string{"csiId"}, "csiId", "3"),
	}
	if !same(g.Sets["AAA"], want) {
		t.Errorf("got %v, want %v", g.Sets["AAA"], want)
	}
	if len(g.Review) != 0 {
		t.Errorf("review %v", g.Review)
	}
}

func TestGives(t *testing.T) {
	c := New([]datastore.MagicProduct{
		{SetCode: "BBB", Name: "Teferi’s Box", UUID: "u5", Identifiers: map[string]string{"csiId": "2"}},
	})
	ref := idfile.Ref{SetCode: "BBB", Name: "Teferi's Box"}
	if !c.Gives(ref, "csiId") || c.Gives(ref, "scgId") || c.Gives(idfile.Ref{SetCode: "AAA", Name: ref.Name}, "csiId") {
		t.Error("Gives does not answer by set, name and store")
	}
}
