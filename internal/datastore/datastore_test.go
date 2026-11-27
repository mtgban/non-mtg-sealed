package datastore

import (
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
		{200, "Scarlet & Violet Booster Pack", "SV1"},
		{500, "Scarlet & Violet Elite Trainer Box", "SV1"},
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
		{678149, "Unleashed - Booster Pack", "UNL"},
		{678150, "Unleashed - Booster Box", "UNL"},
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
		{482406, "Disney Lorcana: The First Chapter Booster Pack", "1"},
		{482407, "Disney Lorcana: The First Chapter Booster Box", "1"},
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
	doc := `{"meta":{},"data":{"game":"gundam","sealed":[{"name":"Starter Deck","setCode":"ST01","externalLinks":{}}]}}`
	_, err := Read(strings.NewReader(doc), "gundam")
	if err == nil || !strings.Contains(err.Error(), "Starter Deck") {
		t.Errorf("got %v, want an error naming Starter Deck", err)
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
