package output

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/mtgban/non-mtg-sealed/internal/datastore"
	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

func mp(set, name, uuid string, kv ...string) datastore.MagicProduct {
	return datastore.MagicProduct{SetCode: set, Name: name, UUID: uuid, Identifiers: idMap(kv)}
}

func idMap(kv []string) map[string]string {
	m := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return m
}

func mg(s sets) *idfile.Game { return &idfile.Game{Name: idfile.Magic, Sets: s} }

func pr(kv ...string) idfile.Product { return idfile.Product{Identifiers: idMap(kv)} }

func TestBuildMagicGolden(t *testing.T) {
	g := mg(sets{
		"DSK": {
			"Duskmourn Booster Box": pr("scgId", "S<1>&", "csiId", "007", "cardKingdomId", "31"),
			"Duskmourn Bundle":      pr("mcmId", "12"),
		},
		"BLB": {"Bloomburrow Draft Booster Box": pr("abuId", "41")},
	})
	products := []datastore.MagicProduct{
		mp("DSK", "Duskmourn Booster Box", "bbbb", "tcgplayerProductId", "1"),
		mp("DSK", "Duskmourn Bundle", "aaaa"),
		mp("BLB", "Bloomburrow Draft Booster Box", "cccc"),
		mp("BLB", "Unlisted", "dddd"),
	}
	got, rep, err := BuildMagic(g, products)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Redundant)+len(rep.Conflicts) != 0 {
		t.Errorf("report %+v", rep)
	}
	want, err := os.ReadFile("testdata/magic_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	want = bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))
	if !bytes.Equal(got, want) {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestBuildMagicEmpty(t *testing.T) {
	got, _, err := BuildMagic(mg(nil), nil)
	if err != nil || string(got) != "{}\n" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestBuildMagicUnknownName(t *testing.T) {
	g := mg(sets{"DSK": {"Booster Box": pr("csiId", "1"), "Elsewhere": pr("csiId", "2")}, "XXX": {"Box": pr("csiId", "3")}})
	g.Sets["DSK"]["Bundle"] = pr("csiId", "4")
	got, rep, err := BuildMagic(g, []datastore.MagicProduct{
		mp("DSK", "Duskmourn Booster Box", "u1"),
		mp("DSK", "Bundle", "u2"),
	})
	if want := "{\n  \"u2\": {\"csiId\": \"4\"}\n}\n"; err != nil || string(got) != want {
		t.Fatalf("got %q, %v, want %q", got, err, want)
	}
	unsettled := strings.Join(rep.Unsettled, "\n")
	for _, want := range []string{
		`product "Booster Box" of set "DSK" is not a sealed product of the datastore`,
		`product "Box" of set "XXX" is not a sealed product of the datastore`,
		`product "Elsewhere" of set "DSK"`,
	} {
		if !strings.Contains(unsettled, want) {
			t.Errorf("unsettled %q lacks %q", unsettled, want)
		}
	}
}

func TestBuildMagicPlainQuotes(t *testing.T) {
	g := mg(sets{"A": {"Urza's Box": pr("csiId", "1")}})
	got, _, err := BuildMagic(g, []datastore.MagicProduct{mp("A", "Urza\u2019s Box", "u1")})
	if err != nil || !strings.Contains(string(got), `"u1"`) {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestBuildMagicDuplicate(t *testing.T) {
	g := mg(sets{"A": {"One": pr("csiId", "9", "scgId", "S")}})
	got, rep, err := BuildMagic(g, []datastore.MagicProduct{mp("A", "One", "u1"), mp("A", "Two", "u2", "csiId", "9")})
	if want := "{\n  \"u1\": {\"scgId\": \"S\"}\n}\n"; err != nil || string(got) != want {
		t.Fatalf("got %q, %v, want %q", got, err, want)
	}
	if want := []string{`product "One" of set "A": csiId "9" is also held by product "Two" of set "A" (u2)`}; !slices.Equal(rep.Unsettled, want) {
		t.Errorf("unsettled %q, want %q", rep.Unsettled, want)
	}
	// MTGJSON's own duplicate is not ours to report.
	g = mg(sets{"A": {"One": pr("csiId", "1")}})
	if _, _, err := BuildMagic(g, []datastore.MagicProduct{
		mp("A", "One", "u1"), mp("A", "Two", "u2", "mcmId", "5"), mp("A", "Three", "u3", "mcmId", "5"),
	}); err != nil {
		t.Errorf("datastore duplicate: %v", err)
	}
	// Two file products sharing an id are a duplicate too.
	g = mg(sets{"A": {"One": pr("csiId", "4"), "Two": pr("csiId", "4")}})
	if _, _, err := BuildMagic(g, []datastore.MagicProduct{mp("A", "One", "u1"), mp("A", "Two", "u2")}); err == nil {
		t.Error("file duplicate: no error")
	}
}

func TestBuildMagicRedundantAndConflict(t *testing.T) {
	g := mg(sets{"A": {
		"One": pr("csiId", "9"),
		"Two": pr("csiId", "8", "scgId", "S"),
	}})
	got, rep, err := BuildMagic(g, []datastore.MagicProduct{
		mp("A", "One", "u1", "csiId", "9"),
		mp("A", "Two", "u2", "csiId", "7"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Redundant) != 1 || !strings.Contains(rep.Redundant[0], `"One"`) {
		t.Errorf("redundant %q", rep.Redundant)
	}
	if len(rep.Conflicts) != 1 || !strings.Contains(rep.Conflicts[0], `"Two"`) || !strings.Contains(rep.Conflicts[0], `"7"`) {
		t.Errorf("conflicts %q", rep.Conflicts)
	}
	want := "{\n  \"u1\": {\"csiId\": \"9\"},\n  \"u2\": {\"csiId\": \"8\", \"scgId\": \"S\"}\n}\n"
	if string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestBuildMagicRedundantOnProductMTGJSONDuplicates(t *testing.T) {
	// MTGJSON itself gives one id to two products; the file repeating it on
	// one of them adds no duplicate.
	g := mg(sets{"DSK": {"Duskmourn Bundle": pr("csiId", "5")}})
	_, rep, err := BuildMagic(g, []datastore.MagicProduct{
		mp("DSK", "Duskmourn Bundle", "u2", "csiId", "5"),
		mp("DSK", "Duskmourn Box", "u3", "csiId", "5"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Redundant) != 1 || len(rep.Conflicts) != 0 {
		t.Errorf("report %+v", rep)
	}
}

func TestBuildMagicGoneProduct(t *testing.T) {
	gone := pr("csiId", "1", "scgId", "2")
	gone.Proposed = []string{"csiId", "scgId"}
	g := mg(sets{"DSK": {"Old Name": gone, "Duskmourn Bundle": pr("csiId", "3")}})
	products := []datastore.MagicProduct{mp("DSK", "Duskmourn Bundle", "aaaa")}
	got, rep, err := BuildMagic(g, products)
	if err != nil {
		t.Fatal(err)
	}
	if want := "{\n  \"aaaa\": {\"csiId\": \"3\"}\n}\n"; string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if len(rep.Gone) != 1 || !strings.Contains(rep.Gone[0], `"Old Name"`) {
		t.Errorf("gone %q", rep.Gone)
	}
	// One id confirmed by hand makes it a person's to move.
	gone.Proposed = []string{"csiId"}
	g.Sets["DSK"]["Old Name"] = gone
	if _, rep, err = BuildMagic(g, products); err != nil || len(rep.Gone) != 0 || len(rep.Unsettled) != 1 {
		t.Errorf("report %+v, %v", rep, err)
	}
}
