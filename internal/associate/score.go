package associate

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

// Score is how alike two product names are, 0 to 100: the similarity of
// their lowercased words, sorted, so word order does not matter.
func Score(a, b string) int {
	x, y := sortedWords(a), sortedWords(b)
	total := len(x) + len(y)
	if len(x) == 0 || len(y) == 0 {
		return 0
	}
	// Twice the common subsequence over both lengths, rounded.
	return (200*commonLen(x, y) + total/2) / total
}

// sortedWords is a name's runs of letters and digits, lowercased, sorted
// and joined by one space.
func sortedWords(s string) []rune {
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	slices.Sort(words)
	return []rune(strings.Join(words, " "))
}

// commonLen is the length of the longest common subsequence of x and y.
func commonLen(x, y []rune) int {
	prev := make([]int, len(y)+1)
	cur := make([]int, len(y)+1)
	for i := range x {
		for j := range y {
			if x[i] == y[j] {
				cur[j+1] = prev[j] + 1
			} else {
				cur[j+1] = max(prev[j+1], cur[j])
			}
		}
		prev, cur = cur, prev
	}
	return prev[len(y)]
}

// Candidate is a product of the files offered for a review entry.
type Candidate struct {
	SetCode, Name string
	Score         int
}

// Candidates are the products closest to name, best first, ties by set
// then name.
func Candidates(g *idfile.Game, name string) []Candidate {
	var out []Candidate
	for code, products := range g.Sets {
		for n := range maps.Keys(products) {
			out = append(out, Candidate{SetCode: code, Name: n, Score: Score(name, n)})
		}
	}
	slices.SortFunc(out, func(a, b Candidate) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), strings.Compare(a.SetCode, b.SetCode), strings.Compare(a.Name, b.Name))
	})
	return out
}
