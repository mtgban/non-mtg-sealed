package associate

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

type sets = map[string]map[string]idfile.Product

// ids builds an identifiers map from name, id pairs.
func ids(pairs ...string) map[string]string {
	m := map[string]string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		m[pairs[i]] = pairs[i+1]
	}
	return m
}

const refusesIt = "the store's matching refuses it"

// fixture has six products, one of them created, and two review entries,
// the second held.
func fixture() *idfile.Game {
	return &idfile.Game{
		Sets: sets{
			"SV1": {
				"Elite Trainer Box": {Identifiers: ids("tcgplayerProductId", "500")},
				"Booster Box":       {Identifiers: ids("tcgplayerProductId", "501", "mcmId", "90", "csiId", "c-1"), Proposed: []string{"mcmId", "csiId"}},
				"Booster Pack":      {Identifiers: ids("tcgplayerProductId", "502")},
			},
			"SV2": {
				"Booster Box":     {Identifiers: ids("tcgplayerProductId", "601")},
				"Made Here Tin":   {Identifiers: ids("csiId", "c-2")},
				"Sleeved Booster": {Identifiers: ids("tcgplayerProductId", "602")},
			},
		},
		Review: []idfile.Review{
			{Store: "mcmId", ID: "77", Name: "Elite Trainer Box", Reason: refusesIt},
			{Store: "csiId", ID: "c-9", Name: "Booster Box", Reason: "taken back", Hold: true},
		},
	}
}

type ran struct {
	out   string
	n     int
	saves int
	err   error
}

// script runs Run on g with input as the keystrokes.
func script(t *testing.T, g *idfile.Game, store string, sets func(string) bool, input string) ran {
	t.Helper()
	var out strings.Builder
	var r ran
	r.n, r.err = Run(g, store, sets, strings.NewReader(input), &out, func() error {
		r.saves++
		return nil
	})
	r.out = out.String()
	return r
}

func productEqual(a, b idfile.Product) bool {
	return slices.Equal(a.Proposed, b.Proposed) && maps.Equal(a.Identifiers, b.Identifiers)
}

// sameGame fails t unless got holds what want does, lists in any order.
func sameGame(t *testing.T, got, want *idfile.Game) {
	t.Helper()
	if !maps.EqualFunc(got.Sets, want.Sets, func(x, y map[string]idfile.Product) bool {
		return maps.EqualFunc(x, y, productEqual)
	}) {
		t.Errorf("sets = %+v\nwant %+v", got.Sets, want.Sets)
	}
	review := slices.SortedFunc(slices.Values(got.Review), idfile.CompareReview)
	wantReview := slices.SortedFunc(slices.Values(want.Review), idfile.CompareReview)
	if !slices.Equal(review, wantReview) {
		t.Errorf("review = %+v\nwant %+v", got.Review, wantReview)
	}
	if !slices.Equal(got.Ignore, want.Ignore) {
		t.Errorf("ignore = %+v\nwant %+v", got.Ignore, want.Ignore)
	}
}

// index is where ref stands among name's candidates; it must be on the
// first page.
func index(t *testing.T, g *idfile.Game, name string, ref idfile.Ref) int {
	t.Helper()
	i := slices.IndexFunc(Candidates(g, name), func(c Candidate) bool {
		return c.SetCode == ref.SetCode && c.Name == ref.Name
	})
	if i < 0 || i >= 5 {
		t.Fatalf("%+v is candidate %d for %q, want one of the first five", ref, i, name)
	}
	return i
}

// without is g's review less the entry of store and id.
func without(rows []idfile.Review, store, id string) []idfile.Review {
	return slices.DeleteFunc(slices.Clone(rows), func(r idfile.Review) bool { return r.Store == store && r.ID == id })
}

// count fails t unless s holds sub n times.
func count(t *testing.T, s, sub string, n int) {
	t.Helper()
	got := strings.Count(s, sub)
	if got != n {
		t.Errorf("%q appears %d times, want %d, in:\n%s", sub, got, n, s)
	}
}

const header77 = `mcmId 77 "Elite Trainer Box": ` + refusesIt + "\n"

func TestPickFirst(t *testing.T) {
	g := fixture()
	r := script(t, g, "", nil, "\n")
	if r.err != nil || r.n != 1 || r.saves != 1 {
		t.Fatalf("n %d, saves %d, err %v; output:\n%s", r.n, r.saves, r.err, r.out)
	}
	want := fixture()
	want.Sets["SV1"]["Elite Trainer Box"] = idfile.Product{Identifiers: ids("tcgplayerProductId", "500", "mcmId", "77")}
	want.Review = without(want.Review, "mcmId", "77")
	sameGame(t, g, want)
	if !strings.HasPrefix(r.out, header77+"  0 - [SV1] Elite Trainer Box\n") {
		t.Errorf("output does not open with the header and candidate 0:\n%s", r.out)
	}
	at := index(t, fixture(), "Elite Trainer Box", idfile.Ref{SetCode: "SV1", Name: "Booster Box"})
	count(t, r.out, fmt.Sprintf("  %d - [SV1] Booster Box (mcmId 90)\n", at), 1)
	count(t, r.out, "  5 - ", 0)
	count(t, r.out, prompt, 2)
	count(t, r.out, `csiId c-9 "Booster Box": taken back (held)`+"\n", 1)
}

func TestPickNumber(t *testing.T) {
	g := fixture()
	at := index(t, g, "Elite Trainer Box", idfile.Ref{SetCode: "SV1", Name: "Booster Pack"})
	r := script(t, g, "mcmId", nil, fmt.Sprintf("%d\n", at))
	if r.err != nil || r.n != 1 || r.saves != 1 {
		t.Fatalf("n %d, saves %d, err %v; output:\n%s", r.n, r.saves, r.err, r.out)
	}
	want := fixture()
	want.Sets["SV1"]["Booster Pack"] = idfile.Product{Identifiers: ids("tcgplayerProductId", "502", "mcmId", "77")}
	want.Review = without(want.Review, "mcmId", "77")
	sameGame(t, g, want)
}

func TestPickByName(t *testing.T) {
	g := fixture()
	r := script(t, g, "mcmId", nil, "Booster Pack\n")
	if r.err != nil || r.n != 1 || r.saves != 1 {
		t.Fatalf("n %d, saves %d, err %v; output:\n%s", r.n, r.saves, r.err, r.out)
	}
	want := fixture()
	want.Sets["SV1"]["Booster Pack"] = idfile.Product{Identifiers: ids("tcgplayerProductId", "502", "mcmId", "77")}
	want.Review = without(want.Review, "mcmId", "77")
	sameGame(t, g, want)
}

func TestPickByNameInTwoSets(t *testing.T) {
	g := fixture()
	r := script(t, g, "mcmId", nil, "Booster Box\ns\n")
	if r.err != nil || r.n != 0 || r.saves != 0 {
		t.Fatalf("n %d, saves %d, err %v; output:\n%s", r.n, r.saves, r.err, r.out)
	}
	sameGame(t, g, fixture())
	count(t, r.out, `2 sets have "Booster Box"; pick it by number`+"\n", 1)
}

func TestPickBeyondThePage(t *testing.T) {
	g := &idfile.Game{
		Sets:   sets{"SV1": {"Elite Trainer Box": {Identifiers: ids("tcgplayerProductId", "500")}}},
		Review: []idfile.Review{{Store: "mcmId", ID: "77", Name: "Elite Trainer Box", Reason: refusesIt}},
	}
	r := script(t, g, "mcmId", nil, "3\ns\n")
	if r.n != 0 || r.saves != 0 {
		t.Fatalf("n %d, saves %d; output:\n%s", r.n, r.saves, r.out)
	}
	count(t, r.out, "no candidate 3\n", 1)
}

func TestNoProducts(t *testing.T) {
	g := &idfile.Game{Review: []idfile.Review{{Store: "mcmId", ID: "77", Name: "Box", Reason: refusesIt}}}
	r := script(t, g, "mcmId", nil, "\nq\n")
	if r.n != 0 || r.saves != 0 {
		t.Fatalf("n %d, saves %d; output:\n%s", r.n, r.saves, r.out)
	}
	count(t, r.out, "  no products to offer\n", 1)
	count(t, r.out, "no candidate 0\n", 1)
}

func TestPages(t *testing.T) {
	g := fixture()
	all := Candidates(g, "Elite Trainer Box")
	sixth := all[5]
	r := script(t, g, "mcmId", nil, "m\nm\nb\nb\nm\n0\n")
	if r.err != nil || r.n != 1 || r.saves != 1 {
		t.Fatalf("n %d, saves %d, err %v; output:\n%s", r.n, r.saves, r.err, r.out)
	}
	line := fmt.Sprintf("  0 - [%s] %s", sixth.SetCode, sixth.Name)
	count(t, r.out, line, 2)
	count(t, r.out, "no more candidates\n", 1)
	count(t, r.out, "these are the first candidates\n", 1)
	count(t, r.out, "  0 - [SV1] Elite Trainer Box\n", 2)
	count(t, r.out, header77, 1)
	got := g.Sets[sixth.SetCode][sixth.Name]
	if got.Identifiers["mcmId"] != "77" {
		t.Errorf("the sixth candidate %+v did not take 77: %+v", sixth, got)
	}
}

func TestIgnore(t *testing.T) {
	for _, tc := range []struct {
		name, store, input string
		want               idfile.Ignored
	}{
		{"default reason", "mcmId", "i\n\n", idfile.Ignored{Store: "mcmId", ID: "77", Name: "filed under Elite Trainer Box", Reason: "not ours"}},
		{"given reason", "mcmId", "i\n  accessory \n", idfile.Ignored{Store: "mcmId", ID: "77", Name: "filed under Elite Trainer Box", Reason: "accessory"}},
		{"held entry", "csiId", "i\n\n", idfile.Ignored{Store: "csiId", ID: "c-9", Name: "filed under Booster Box", Reason: "not ours"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := fixture()
			r := script(t, g, tc.store, nil, tc.input)
			if r.err != nil || r.n != 1 || r.saves != 1 {
				t.Fatalf("n %d, saves %d, err %v; output:\n%s", r.n, r.saves, r.err, r.out)
			}
			want := fixture()
			want.Review = without(want.Review, tc.want.Store, tc.want.ID)
			want.Ignore = []idfile.Ignored{tc.want}
			sameGame(t, g, want)
			count(t, r.out, "reason [not ours]: ", 1)
		})
	}
}

func TestIgnoreKeepsTheStoresName(t *testing.T) {
	g := fixture()
	g.Review[0].Name = "ETB Sleeves"
	if r := script(t, g, "mcmId", nil, "i\n\n"); r.err != nil || r.n != 1 {
		t.Fatalf("n %d, err %v; output:\n%s", r.n, r.err, r.out)
	}
	if want := []idfile.Ignored{{Store: "mcmId", ID: "77", Name: "ETB Sleeves", Reason: "not ours"}}; !slices.Equal(g.Ignore, want) {
		t.Errorf("ignore = %+v, want %+v", g.Ignore, want)
	}
}

func TestCreate(t *testing.T) {
	inSV1 := func(code string) bool { return code == "SV1" || code == "NEW" }
	for _, tc := range []struct {
		name     string
		storeAs  string // the store's name for 77, when not the fixture's
		sets     func(string) bool
		input    string
		set, as  string // where the product lands
		newSet   bool   // the set file was asked for
		printed  string
		refusals int  // lines refused, -1 for none to count
		again    bool // the entry is asked again
	}{
		{name: "existing set, default name", input: "c\nSV2\n\n", set: "SV2", as: "Elite Trainer Box",
			printed: "name [Elite Trainer Box]: "},
		{name: "existing set, typed name", input: "c\n SV2 \n Big Tin \n", set: "SV2", as: "Big Tin"},
		{name: "new set confirmed", input: "c\nNEW\ny\nMy Box\n", set: "NEW", as: "My Box", newSet: true},
		{name: "new set under the datastore", sets: inSV1, input: "c\nNEW\ny\n\n", set: "NEW", as: "Elite Trainer Box", newSet: true},
		{name: "default name made plain", storeAs: "Trainer’s “Box”", input: "c\nSV1\n\n", set: "SV1", as: `Trainer's "Box"`,
			printed: `name [Trainer's "Box"]: `},
		{name: "typed name made plain", input: "c\nSV1\nMy ‘Tin’\n", set: "SV1", as: "My 'Tin'"},
		{name: "a slug a catalog product shares is free", input: "c\nSV1\nbooster-pack\n", set: "SV1", as: "booster-pack"},
		{name: "new set declined", input: "c\nNEW\n\nq\n", newSet: true, refusals: -1, again: true},
		{name: "new set declined by end of input", input: "c\nNEW\n", newSet: true, refusals: -1},
		{name: "no set code", input: "c\n\nq\n", printed: "refused: no set code given\n", refusals: 1},
		{name: "set the datastore lacks", sets: inSV1, input: "c\nSV2\nq\n",
			printed: `refused: the datastore has no sealed product in set "SV2"` + "\n", refusals: 1},
		{name: "duplicate name", input: "c\nSV1\nBooster Pack\nq\n",
			printed: `refused: set "SV1" already has "Booster Pack"` + "\n", refusals: 1},
		{name: "empty slug", input: "c\nSV1\n!!!\nq\n",
			printed: `refused: "!!!": its name has an empty slug` + "\n", refusals: 1},
		{name: "all digits slug", input: "c\nSV1\n2024\nq\n",
			printed: `refused: "2024": its name's slug "2024" is all digits` + "\n", refusals: 1},
		{name: "another created product's slug", input: "c\nSV2\nmade-here TIN\nq\n",
			printed: `refused: "made-here TIN" has the slug "made-here-tin", as "Made Here Tin" of set "SV2" does` + "\n", refusals: 1},
		{name: "empty name", storeAs: "", input: "c\nSV1\n\nq\n", printed: "refused: a product needs a name\n", refusals: 1},
		{name: "default name trimmed", storeAs: "  Big Box ", input: "c\nSV1\n\n", set: "SV1", as: "Big Box",
			printed: "name [Big Box]: "},
		{name: "default name cleaned", storeAs: "evil\x1b[2Jname\rX", input: "c\nSV1\n\n", set: "SV1", as: "evil[2JnameX",
			printed: "name [evil[2JnameX]: "},
		{name: "typed control character", input: "c\nSV1\nbad\x1bname\nq\n",
			printed: `refused: "bad\x1bname" has a name that is not valid UTF-8 or holds a control character` + "\n", refusals: 1},
		{name: "typed invalid UTF-8", input: "c\nSV1\nCaf\xe9\nq\n",
			printed: `refused: "Caf\xe9" has a name that is not valid UTF-8`, refusals: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := fixture()
			if tc.storeAs != "" || tc.name == "empty name" {
				g.Review[0].Name = tc.storeAs
			}
			before := fixture()
			before.Review[0].Name = g.Review[0].Name
			r := script(t, g, "mcmId", tc.sets, tc.input)
			if r.err != nil {
				t.Fatal(r.err)
			}
			want := before
			if tc.set != "" {
				if want.Sets[tc.set] == nil {
					want.Sets[tc.set] = map[string]idfile.Product{}
				}
				want.Sets[tc.set][tc.as] = idfile.Product{Identifiers: ids("mcmId", "77")}
				want.Review = without(want.Review, "mcmId", "77")
				if r.n != 1 || r.saves != 1 {
					t.Errorf("n %d, saves %d, want 1 and 1", r.n, r.saves)
				}
			} else if r.n != 0 || r.saves != 0 {
				t.Errorf("n %d, saves %d, want nothing settled", r.n, r.saves)
			}
			sameGame(t, g, want)
			count(t, r.out, "set code: ", strings.Count(tc.input, "c\n"))
			asked := 0
			if tc.newSet {
				asked = 1
			}
			code := tc.set
			if code == "" {
				code = "NEW"
			}
			count(t, r.out, "no "+code+".yaml yet, create a new set? [y/N] ", asked)
			if tc.printed != "" {
				count(t, r.out, tc.printed, 1)
			}
			if tc.refusals >= 0 {
				count(t, r.out, "refused: ", tc.refusals)
			}
			// A refused or declined create asks the entry again.
			shown := 1
			if tc.again || tc.refusals > 0 {
				shown = 2
			}
			count(t, r.out, `mcmId 77 "`, shown)
		})
	}
}

// Store text and the files' names reach the terminal with no control
// character, so a listing cannot clear the screen or fake a line.
func TestPrintsCleanText(t *testing.T) {
	g := fixture()
	g.Review = []idfile.Review{{Store: "mcmId", ID: "77", Name: "evil\x1b[2Jname\rX", Reason: "why\x1b]0;pwn\x07 \nfake line"}}
	g.Sets["S\x1bV"] = map[string]idfile.Product{"bad\x1b[31mred": {Identifiers: ids("tcgplayerProductId", "999")}}
	r := script(t, g, "", nil, "s\n")
	if strings.ContainsFunc(strings.ReplaceAll(r.out, "\n", ""), unicode.IsControl) {
		t.Errorf("output holds a control character: %q", r.out)
	}
	count(t, r.out, `mcmId 77 "evil[2JnameX": why]0;pwn fake line`+"\n", 1)
	count(t, r.out, "[SV] bad[31mred", 1)
}

func TestSkipAndStop(t *testing.T) {
	g := fixture()
	r := script(t, g, "", nil, "s\nq\n")
	if r.err != nil || r.n != 0 || r.saves != 0 {
		t.Fatalf("n %d, saves %d, err %v", r.n, r.saves, r.err)
	}
	sameGame(t, g, fixture())
	count(t, r.out, header77, 1)
	count(t, r.out, `csiId c-9 "Booster Box": taken back (held)`+"\n", 1)

	g = fixture()
	r = script(t, g, "", nil, "q\n\n")
	if r.n != 0 || r.saves != 0 {
		t.Fatalf("n %d, saves %d", r.n, r.saves)
	}
	sameGame(t, g, fixture())
	count(t, r.out, "csiId c-9", 0)
}

func TestHelp(t *testing.T) {
	g := fixture()
	r := script(t, g, "mcmId", nil, "h\nNot A Product\nq\n")
	if r.n != 0 || r.saves != 0 {
		t.Fatalf("n %d, saves %d", r.n, r.saves)
	}
	sameGame(t, g, fixture())
	count(t, r.out, help, 2)
	count(t, r.out, header77, 1)
}

func TestReplace(t *testing.T) {
	ref := idfile.Ref{SetCode: "SV1", Name: "Booster Box"}
	at := index(t, fixture(), "Elite Trainer Box", ref)

	g := fixture()
	r := script(t, g, "mcmId", nil, fmt.Sprintf("%d\ny\n", at))
	if r.err != nil || r.n != 1 || r.saves != 1 {
		t.Fatalf("n %d, saves %d, err %v; output:\n%s", r.n, r.saves, r.err, r.out)
	}
	want := fixture()
	want.Sets["SV1"]["Booster Box"] = idfile.Product{
		Identifiers: ids("tcgplayerProductId", "501", "mcmId", "77", "csiId", "c-1"),
		Proposed:    []string{"csiId"},
	}
	want.Review = append(without(want.Review, "mcmId", "77"),
		idfile.Review{Store: "mcmId", ID: "90", Name: "Booster Box", Reason: "replaced by hand", Hold: true})
	sameGame(t, g, want)
	count(t, r.out, "replace 90? [y/N] ", 1)

	for _, no := range []string{"\ns\n", "n\ns\n", "yes\ns\n", ""} {
		g = fixture()
		r = script(t, g, "mcmId", nil, fmt.Sprintf("%d\n", at)+no)
		if r.err != nil || r.n != 0 || r.saves != 0 {
			t.Fatalf("answer %q: n %d, saves %d, err %v", no, r.n, r.saves, r.err)
		}
		sameGame(t, g, fixture())
		count(t, r.out, "replace 90? [y/N] ", 1)
		if no != "" {
			count(t, r.out, header77, 2)
		}
	}
}

func TestReplaceConfirmedID(t *testing.T) {
	g := fixture()
	p := g.Sets["SV1"]["Booster Box"]
	p.Proposed = []string{"csiId"}
	g.Sets["SV1"]["Booster Box"] = p
	at := index(t, g, "Elite Trainer Box", idfile.Ref{SetCode: "SV1", Name: "Booster Box"})
	r := script(t, g, "mcmId", nil, fmt.Sprintf("%d\ny\n", at))
	if r.err != nil || r.n != 1 {
		t.Fatalf("n %d, err %v", r.n, r.err)
	}
	got := g.Sets["SV1"]["Booster Box"]
	if got.Identifiers["mcmId"] != "77" || !slices.Equal(got.Proposed, []string{"csiId"}) {
		t.Errorf("Booster Box = %+v", got)
	}
}

func TestVerifyProblemUndone(t *testing.T) {
	broken := func() *idfile.Game {
		g := fixture()
		g.Sets["SV2"]["Sleeved Booster"] = idfile.Product{Identifiers: ids("tcgplayerProductId", "602", "mcmId", "90")}
		return g
	}
	g := broken()
	r := script(t, g, "mcmId", nil, "\ns\n")
	if r.err != nil || r.n != 0 || r.saves != 0 {
		t.Fatalf("n %d, saves %d, err %v; output:\n%s", r.n, r.saves, r.err, r.out)
	}
	sameGame(t, g, broken())
	count(t, r.out, `refused: products "Booster Box" (set "SV1"), "Sleeved Booster" (set "SV2") share mcmId "90"`+"\n", 1)
	count(t, r.out, header77, 2)
}

func TestEndOfInputHalfWay(t *testing.T) {
	g := fixture()
	r := script(t, g, "", nil, "i\n\nc\nSV1\n")
	if r.err != nil || r.n != 1 || r.saves != 1 {
		t.Fatalf("n %d, saves %d, err %v", r.n, r.saves, r.err)
	}
	want := fixture()
	want.Review = without(want.Review, "mcmId", "77")
	want.Ignore = []idfile.Ignored{{Store: "mcmId", ID: "77", Name: "filed under Elite Trainer Box", Reason: "not ours"}}
	sameGame(t, g, want)
}

func TestSaveFailure(t *testing.T) {
	g := fixture()
	var out strings.Builder
	n, err := Run(g, "csiId", nil, strings.NewReader("i\n\n"), &out, func() error { return errors.New("disk full") })
	if n != 0 || err == nil {
		t.Fatalf("n %d, err %v", n, err)
	}
	if !strings.Contains(err.Error(), `csiId "c-9"`) || !strings.Contains(err.Error(), "disk full") {
		t.Errorf("error %q does not name the entry and the cause", err)
	}
}

func TestRunStoreFilter(t *testing.T) {
	g := fixture()
	r := script(t, g, "csiId", nil, "s\n")
	count(t, r.out, "mcmId 77", 0)
	count(t, r.out, "csiId c-9", 1)

	r = script(t, fixture(), "scgId", nil, "s\n")
	if r.out != "" || r.n != 0 {
		t.Errorf("a store with no entries printed %q", r.out)
	}
}

func TestRunWalksInFileOrder(t *testing.T) {
	g := fixture()
	g.Review = []idfile.Review{
		{Store: "csiId", ID: "c-9", Name: "Booster Box", Reason: "x"},
		{Store: "mcmId", ID: "100", Name: "Tin", Reason: "x"},
		{Store: "mcmId", ID: "77", Name: "Elite Trainer Box", Reason: "x"},
	}
	r := script(t, g, "", nil, "s\ns\ns\n")
	a, b, c := strings.Index(r.out, "mcmId 77 "), strings.Index(r.out, "mcmId 100 "), strings.Index(r.out, "csiId c-9 ")
	if a < 0 || a > b || b > c {
		t.Errorf("entries not walked by store then id:\n%s", r.out)
	}
}

func TestCloneKeepsName(t *testing.T) {
	g := &idfile.Game{Name: idfile.Magic}
	if got := clone(g).Name; got != idfile.Magic {
		t.Fatalf("clone Name = %q, want %q", got, idfile.Magic)
	}
}
