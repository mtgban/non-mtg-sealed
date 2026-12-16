package datastore

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

func readFixture(t *testing.T, name, game string) ([]Product, error) {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	return Read(f, game)
}

func TestReadPlain(t *testing.T) {
	got, err := readFixture(t, "plain.json", "pokemon")
	if err != nil {
		t.Fatal(err)
	}
	want := []Product{
		{"sv1-200", 200, "Scarlet & Violet Booster Pack", "SV1"},
		{"sv1-500", 500, "Scarlet & Violet Elite Trainer Box", "SV1"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestReadRiftbound(t *testing.T) {
	got, err := readFixture(t, "riftbound.json", "riftbound")
	if err != nil {
		t.Fatal(err)
	}
	want := []Product{
		{"unl-678149", 678149, "Unleashed - Booster Pack", "UNL"},
		{"unl-678150", 678150, "Unleashed - Booster Box", "UNL"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestReadLorcana(t *testing.T) {
	got, err := readFixture(t, "lorcana.json", "lorcana")
	if err != nil {
		t.Fatal(err)
	}
	want := []Product{
		{"1-482406", 482406, "Disney Lorcana: The First Chapter Booster Pack", "1"},
		{"1-482407", 482407, "Disney Lorcana: The First Chapter Booster Box", "1"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestReadWrongGame(t *testing.T) {
	_, err := readFixture(t, "plain.json", "yugioh")
	if err == nil {
		t.Fatal("a pokemon document read as yugioh returned no error")
	}
	for _, name := range []string{"pokemon", "yugioh"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not name %s", err, name)
		}
	}
}

func TestReadUnknownGame(t *testing.T) {
	_, err := readFixture(t, "plain.json", "magic")
	if err == nil || !strings.Contains(err.Error(), "magic") {
		t.Errorf("got %v, want an error naming magic", err)
	}
}

func TestReadZeroID(t *testing.T) {
	doc := `{"meta":{},"data":{"game":"gundam","sealed":[
		{"name":"Starter Deck","setCode":"ST01","externalLinks":{},"identifiers":{"mcmId":"5"}},
		{"name":"Booster Box","setCode":"ST01","externalLinks":{"tcgPlayerId":9}},
		{"name":"Another","setCode":"AA","externalLinks":{}},
		{"name":"Also","setCode":"ST01"}]}}`
	got, err := Read(strings.NewReader(doc), "gundam")
	if err != nil {
		t.Fatal(err)
	}
	want := []Product{{"", 9, "Booster Box", "ST01"}, {"", 0, "Another", "AA"}, {"", 0, "Also", "ST01"}, {"", 0, "Starter Deck", "ST01"}}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestReadCreated reads a product our list created, with no TCGplayer id,
// in each of the three shapes.
func TestReadCreated(t *testing.T) {
	created := `{"id":"x-created","name":"Made Here","setCode":"%s","externalLinks":{},"identifiers":{"mcmId":"7"}},`
	for _, c := range []struct{ fixture, game, set, marker string }{
		{"plain.json", "pokemon", "SV1", `"sealed":[`},
		{"riftbound.json", "riftbound", "UNL", `"sealed":{"items":[`},
		{"lorcana.json", "lorcana", "1", `"sealed":[`},
	} {
		t.Run(c.game, func(t *testing.T) {
			raw, err := os.ReadFile("testdata/" + c.fixture)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), c.marker) {
				t.Fatalf("%s lacks %s", c.fixture, c.marker)
			}
			doc := strings.Replace(string(raw), c.marker, c.marker+fmt.Sprintf(created, c.set), 1)
			got, err := Read(strings.NewReader(doc), c.game)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 3 {
				t.Fatalf("got %v, want 3 products", got)
			}
			if last := got[2]; last != (Product{"x-created", 0, "Made Here", c.set}) {
				t.Errorf("created product = %v, want it last with no TCGplayer id", last)
			}
		})
	}
}

func TestReadDuplicateCreatedAllowed(t *testing.T) {
	doc := `{"meta":{},"data":{"game":"gundam","sealed":[
		{"name":"A","setCode":"S","externalLinks":{}},
		{"name":"B","setCode":"S","externalLinks":{}}]}}`
	got, err := Read(strings.NewReader(doc), "gundam")
	if err != nil || len(got) != 2 {
		t.Fatalf("got %v, %v: two created products share no TCGplayer id", got, err)
	}
}

func TestReadDuplicateID(t *testing.T) {
	doc := `{"meta":{},"data":{"game":"gundam","sealed":[
		{"name":"A","setCode":"S","externalLinks":{"tcgPlayerId":7}},
		{"name":"B","setCode":"S","externalLinks":{"tcgPlayerId":7}}]}}`
	_, err := Read(strings.NewReader(doc), "gundam")
	if err == nil || !strings.Contains(err.Error(), "7") {
		t.Errorf("got %v, want an error naming id 7", err)
	}
}

// The matcher reads identifiers.tcgplayerProductId before
// externalLinks.tcgPlayerId, so Read takes either and refuses a clash.
func TestReadIdentifiersTCGplayerID(t *testing.T) {
	doc := `{"meta":{},"data":{"game":"gundam","sealed":[
		{"name":"Links","setCode":"S","externalLinks":{"tcgPlayerId":7}},
		{"name":"Ids","setCode":"S","externalLinks":{},"identifiers":{"tcgplayerProductId":"8","mcmId":"1"}},
		{"name":"Both","setCode":"S","externalLinks":{"tcgPlayerId":9},"identifiers":{"tcgplayerProductId":"09"}},
		{"name":"Empty","setCode":"S","externalLinks":{"tcgPlayerId":10},"identifiers":{"tcgplayerProductId":""}}]}}`
	got, err := Read(strings.NewReader(doc), "gundam")
	if err != nil {
		t.Fatal(err)
	}
	want := []Product{{"", 7, "Links", "S"}, {"", 8, "Ids", "S"}, {"", 9, "Both", "S"}, {"", 10, "Empty", "S"}}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	for name, entry := range map[string]string{
		"disagree":  `{"name":"Disagree","setCode":"S","externalLinks":{"tcgPlayerId":900},"identifiers":{"tcgplayerProductId":"200"}}`,
		"not an id": `{"name":"Disagree","setCode":"S","externalLinks":{},"identifiers":{"tcgplayerProductId":"abc"}}`,
		"shared":    `{"name":"Disagree","setCode":"S","externalLinks":{},"identifiers":{"tcgplayerProductId":"7"}},{"name":"Links","setCode":"S","externalLinks":{"tcgPlayerId":7}}`,
		"zero":      `{"name":"Disagree","setCode":"S","externalLinks":{},"identifiers":{"tcgplayerProductId":"0"}}`,
	} {
		doc := `{"meta":{},"data":{"game":"gundam","sealed":[` + entry + `]}}`
		_, err := Read(strings.NewReader(doc), "gundam")
		if err == nil || !strings.Contains(err.Error(), "Disagree") {
			t.Errorf("%s: got %v, want an error naming the entry", name, err)
		}
	}
}

func TestReadIdentifiersRiftbound(t *testing.T) {
	raw, err := os.ReadFile("testdata/riftbound.json")
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.Replace(string(raw), `"sealed":{"items":[`,
		`"sealed":{"items":[{"name":"Clash","setCode":"UNL","externalLinks":{"tcgPlayerId":5},"identifiers":{"tcgplayerProductId":"6"}},`, 1)
	if doc == string(raw) {
		t.Fatal("fixture shape changed")
	}
	_, err = Read(strings.NewReader(doc), "riftbound")
	if err == nil || !strings.Contains(err.Error(), "Clash") {
		t.Errorf("got %v, want an error naming the entry", err)
	}
}

func TestReadNoEnvelope(t *testing.T) {
	for _, doc := range []string{`{"meta":{}}`, `{"sealed":[]}`, `[]`} {
		if _, err := Read(strings.NewReader(doc), "gundam"); err == nil {
			t.Errorf("%s: no error", doc)
		}
	}
}

func TestReadShapeMismatch(t *testing.T) {
	cases := []struct{ fixture, game string }{
		{"plain.json", "lorcana"},
		{"plain.json", "riftbound"},
		{"lorcana.json", "riftbound"},
	}
	for _, c := range cases {
		if _, err := readFixture(t, c.fixture, c.game); err == nil {
			t.Errorf("%s read as %s: want an error", c.fixture, c.game)
		}
	}
}

func TestReadRiftboundAsLorcana(t *testing.T) {
	_, err := readFixture(t, "riftbound.json", "lorcana")
	if err == nil {
		t.Fatal("a riftbound document read as lorcana returned no error")
	}
	if !strings.Contains(err.Error(), "pageProps") {
		t.Errorf("error %q does not name pageProps", err)
	}
}
