package output

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

func game() *idfile.Game {
	return &idfile.Game{Sets: map[string][]idfile.Entry{
		"AAA": {
			{TCGplayerProductID: 543210, Name: "Big", Identifiers: map[string][]string{
				"csiId": {"390123"},
				"mcmId": {"731234"},
			}},
			{TCGplayerProductID: 7, Name: "None"},
		},
		"BBB": {
			{TCGplayerProductID: 99, Name: "Small", Proposed: []string{"cardtraderId"}, Identifiers: map[string][]string{
				"cardtraderId":      {"100", "9"},
				"miniaturemarketId": {"b\"x", "a"},
				"scgId":             {"s1"},
			}},
		},
	}}
}

func TestBuildGolden(t *testing.T) {
	got, err := Build(game())
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	want = bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))
	if !bytes.Equal(got, want) {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestBuildEmpty(t *testing.T) {
	for _, g := range []*idfile.Game{
		{Sets: map[string][]idfile.Entry{}},
		{Sets: map[string][]idfile.Entry{"A": {{TCGplayerProductID: 1}}}},
	} {
		got, err := Build(g)
		if err != nil || string(got) != "{}\n" {
			t.Fatalf("got %q, %v", got, err)
		}
	}
}

func TestBuildIsStable(t *testing.T) {
	a, err := Build(game())
	if err != nil {
		t.Fatal(err)
	}
	b, err := Build(game())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatalf("differs:\n%s\n%s", a, b)
	}
}

func TestBuildRefusesBadNumber(t *testing.T) {
	g := &idfile.Game{Sets: map[string][]idfile.Entry{"A": {
		{TCGplayerProductID: 12, Identifiers: map[string][]string{"mcmId": {"abc"}}},
	}}}
	got, err := Build(g)
	if err == nil || got != nil {
		t.Fatalf("got %q, %v", got, err)
	}
	if !strings.Contains(err.Error(), "12") || !strings.Contains(err.Error(), "abc") {
		t.Fatalf("error %q does not name the product and id", err)
	}
}

func TestBuildMergesSets(t *testing.T) {
	g := &idfile.Game{Sets: map[string][]idfile.Entry{
		"A": {{TCGplayerProductID: 5, Identifiers: map[string][]string{"mcmId": {"30", "7"}, "scgId": {"b"}}}},
		"B": {{TCGplayerProductID: 5, Identifiers: map[string][]string{"mcmId": {"007", "4"}, "scgId": {"a", "b"}}}},
	}}
	got, err := Build(g)
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"5\": {\n    \"mcmId\": [4, 7, 30],\n    \"scgId\": [\"a\", \"b\"]\n  }\n}\n"
	if string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestBuildRefusesWhatItCannotWrite(t *testing.T) {
	tests := []struct {
		name string
		ids  map[string][]string
		want string
	}{
		{"zero", map[string][]string{"mcmId": {"0"}}, "product 5: mcmId"},
		{"negative", map[string][]string{"cardtraderId": {"-3"}}, "product 5: cardtraderId"},
		{"text", map[string][]string{"mcmId": {"x"}}, "product 5: mcmId"},
		{"unknown store", map[string][]string{"bogusId": {"1"}}, "product 5: unknown store \"bogusId\""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := &idfile.Game{Sets: map[string][]idfile.Entry{"A": {{TCGplayerProductID: 5, Identifiers: tc.ids}}}}
			_, err := Build(g)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want one containing %q", err, tc.want)
			}
		})
	}
}
