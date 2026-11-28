package associate

import (
	"cmp"
	"slices"
	"strings"
	"testing"

	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

func TestScore(t *testing.T) {
	tests := []struct {
		name string
		a, b string
		want int
	}{
		{"identical", "Elite Trainer Box", "Elite Trainer Box", 100},
		{"reordered words", "Booster Box Paldea Evolved", "Paldea Evolved Booster Box", 100},
		{"case and punctuation", "ELITE trainer-box!", "Elite: Trainer Box", 100},
		{"nothing in common", "abc", "xyz", 0},
		{"one empty", "", "Box", 0},
		{"both empty", "", "!!", 0},
		// "booster paldea tin" keeps "booster " and "paldea" of 18 runes.
		{"one word different", "Paldea Booster Box", "Paldea Booster Tin", 78},
		// Sorting puts "booster" before "box" but "box" before "display".
		{"one word different, sorted apart", "Booster Box", "Display Box", 27},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Score(tc.a, tc.b)
			if got != tc.want {
				t.Errorf("Score(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
			}
			back := Score(tc.b, tc.a)
			if back != got {
				t.Errorf("Score is not symmetric: %d one way, %d the other", got, back)
			}
		})
	}
}

func TestScoreRanks(t *testing.T) {
	near := Score("Elite Trainer Box", "Elite Trainer Box Pokemon Center")
	far := Score("Elite Trainer Box", "Booster Pack")
	if near <= far || near >= 100 || far <= 0 {
		t.Errorf("near %d, far %d: want 100 > near > far > 0", near, far)
	}
}

func TestCandidates(t *testing.T) {
	g := &idfile.Game{Sets: map[string]map[string]idfile.Product{
		"B": {"Tin Y": {}, "Tin X": {}, "Booster Box": {}},
		"A": {"Booster Box": {}, "Tin X": {}, "Elite Trainer Box": {}},
	}}
	got := Candidates(g, "Tin Z")
	if len(got) != 6 {
		t.Fatalf("got %d candidates, want every product: %+v", len(got), got)
	}
	want := []Candidate{
		{SetCode: "A", Name: "Tin X", Score: 80},
		{SetCode: "B", Name: "Tin X", Score: 80},
		{SetCode: "B", Name: "Tin Y", Score: 80},
	}
	if !slices.Equal(got[:3], want) {
		t.Errorf("first three = %+v, want %+v", got[:3], want)
	}
	ordered := slices.IsSortedFunc(got, func(a, b Candidate) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), strings.Compare(a.SetCode, b.SetCode), strings.Compare(a.Name, b.Name))
	})
	if !ordered {
		t.Errorf("not best first, then by set and name: %+v", got)
	}
	for _, c := range got {
		if c.Score != Score("Tin Z", c.Name) {
			t.Errorf("%+v does not carry its Score", c)
		}
	}
	if len(Candidates(&idfile.Game{}, "Tin")) != 0 {
		t.Error("an empty game offers candidates")
	}
}
