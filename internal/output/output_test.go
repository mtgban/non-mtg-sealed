package output

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

type sets = map[string]map[string]idfile.Product

// game is the README's output example, plus what the output leaves out: a
// product with only its TCGplayer id, a set with nothing to publish, proposed.
func game() *idfile.Game {
	return &idfile.Game{Sets: sets{
		"ROF": {
			"Rise of the Floodborn Booster Box": {
				Identifiers: map[string]string{"csiId": "390123", "mcmId": "731234", "tcgplayerProductId": "543210"},
				Proposed:    []string{"mcmId"},
			},
			"Rise of the Floodborn Booster Box (Japanese)": {Identifiers: map[string]string{"mcmId": "799999"}},
			"Rise of the Floodborn Booster Pack":           {Identifiers: map[string]string{"tcgplayerProductId": "543211"}},
		},
		"SV1": {"Booster Pack": {Identifiers: map[string]string{"tcgplayerProductId": "7"}}},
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
		{},
		{Sets: sets{}},
		{Sets: sets{"A": {"x": {Identifiers: map[string]string{"tcgplayerProductId": "1"}}}}},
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

func TestBuildSortsAndEscapes(t *testing.T) {
	g := &idfile.Game{Sets: sets{
		"b": {"z": {Identifiers: map[string]string{"scgId": "1"}}},
		"a": {
			"y \"q\" <&>": {Identifiers: map[string]string{"miniaturemarketId": "m\\1", "cardtraderId": "4"}},
			"x":           {Identifiers: map[string]string{"scgId": "2"}},
		},
	}}
	got, err := Build(g)
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "a": {
    "x": {"scgId": "2"},
    "y \"q\" <&>": {"cardtraderId": "4", "miniaturemarketId": "m\\1"}
  },
  "b": {
    "z": {"scgId": "1"}
  }
}
`
	if string(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	var decoded map[string]map[string]map[string]string
	if err := json.Unmarshal(got, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["a"]["y \"q\" <&>"]["miniaturemarketId"] != "m\\1" {
		t.Fatalf("decoded %v", decoded)
	}
}

func TestBuildRefusesWhatItCannotWrite(t *testing.T) {
	tests := []struct {
		name string
		ids  map[string]string
		want string
	}{
		{"zero", map[string]string{"mcmId": "0"}, `product "p" of set "A": mcmId`},
		{"negative", map[string]string{"cardtraderId": "-3"}, `product "p" of set "A": cardtraderId`},
		{"text", map[string]string{"mcmId": "x"}, `product "p" of set "A": mcmId`},
		{"bad tcgplayer", map[string]string{"mcmId": "1", "tcgplayerProductId": "x"}, "tcgplayerProductId"},
		{"padded", map[string]string{"csiId": " c"}, "csiId"},
		{"unknown identifier", map[string]string{"bogusId": "1"}, `unknown identifier "bogusId"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := &idfile.Game{Sets: sets{"A": {"p": {Identifiers: tc.ids}}}}
			got, err := Build(g)
			if err == nil || got != nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got %q, err = %v, want one containing %q", got, err, tc.want)
			}
		})
	}
}

// TestOtherGamesUnchanged holds the eight non-Magic games to what they
// were: Load then Save rewrites every file as it is, and Build gives the
// published output.
func TestOtherGamesUnchanged(t *testing.T) {
	for _, game := range []string{"fleshandblood", "gundam", "lorcana", "onepiece", "palworld", "pokemon", "riftbound", "yugioh"} {
		t.Run(game, func(t *testing.T) {
			src := filepath.Join("..", "..", "data", game)
			g, err := idfile.Load(src)
			if err != nil {
				t.Fatal(err)
			}
			dst := filepath.Join(t.TempDir(), game)
			if err := g.Save(dst); err != nil {
				t.Fatal(err)
			}
			ents, err := os.ReadDir(src)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range ents {
				if !strings.HasSuffix(e.Name(), ".yaml") {
					continue
				}
				want, err := os.ReadFile(filepath.Join(src, e.Name()))
				if err != nil {
					t.Fatal(err)
				}
				got, err := os.ReadFile(filepath.Join(dst, e.Name()))
				if err != nil {
					t.Fatalf("%s: %v", e.Name(), err)
				}
				if !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))) {
					t.Errorf("%s changed by Load and Save", e.Name())
				}
			}
			out, err := Build(g)
			if err != nil {
				t.Fatal(err)
			}
			want, err := os.ReadFile(filepath.Join("..", "..", "outputs", game+".json"))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(out, bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))) {
				t.Errorf("Build differs from outputs/%s.json", game)
			}
		})
	}
}
