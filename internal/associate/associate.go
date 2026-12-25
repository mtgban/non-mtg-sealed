// Package associate settles review.yaml entries by hand: a person picks
// the product a store product is, ignores it, or creates a product for it.
package associate

import (
	"bufio"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/mtgban/non-mtg-sealed/internal/check"
	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

const (
	pageSize      = 5
	defaultReason = "not ours"
	replaced      = "replaced by hand"
	prompt        = "pick 0-4 or a name, m, b, i, c, s, q, h: "
	help          = `  empty or 0-4  pick that product for the store id
  a name        pick the product of that exact name
  m, b          the next or previous five products
  i             ignore the store product, with a reason
  c             create a product for it
  s             skip it
  q             stop
`
)

// result is what one action did to the entry.
type result int

const (
	again   result = iota // the entry is asked again
	settled               // the entry left review.yaml
	skipped               // the entry stays, go to the next
	stopped               // stop the walk
)

type session struct {
	g     *idfile.Game
	sets  func(string) bool
	lines *bufio.Scanner
	out   io.Writer
	save  func() error
}

// Run walks g's review entries of store, or of every store, reading actions
// from in, prompting on out and calling save after each change; it returns
// how many it settled. A non-nil sets limits a created product's set codes.
func Run(g *idfile.Game, store string, sets func(code string) bool, in io.Reader, out io.Writer, save func() error) (int, error) {
	s := &session{g: g, sets: sets, lines: bufio.NewScanner(in), out: out, save: save}
	var todo []idfile.Review
	for _, r := range g.Review {
		if store == "" || r.Store == store {
			todo = append(todo, r)
		}
	}
	slices.SortStableFunc(todo, idfile.CompareReview)
	n := 0
	for _, r := range todo {
		res, err := s.entry(r)
		if err != nil {
			return n, err
		}
		switch res {
		case settled:
			n++
		case stopped:
			return n, s.lines.Err()
		}
	}
	return n, nil
}

// read returns the next line, trimmed, and false at the end of input.
func (s *session) read() (string, bool) {
	if !s.lines.Scan() {
		return "", false
	}
	return strings.TrimSpace(s.lines.Text()), true
}

// ask prints question and reads the answer.
func (s *session) ask(question string) (string, bool) {
	fmt.Fprint(s.out, question)
	return s.read()
}

// entry asks for one review entry until an action settles, skips or stops.
func (s *session) entry(r idfile.Review) (result, error) {
	page := 0
	var cands []Candidate
	show := func() {
		held := ""
		if r.Hold {
			held = " (held)"
		}
		fmt.Fprintf(s.out, "%s %s %q: %s%s\n", r.Store, idfile.CleanText(r.ID), idfile.CleanText(r.Name), idfile.CleanText(r.Reason), held)
		cands = Candidates(s.g, r.Name)
		s.page(r.Store, cands, page)
	}
	show()
	for {
		line, ok := s.ask(prompt)
		if !ok {
			return stopped, nil
		}
		var res result
		var err error
		switch {
		case line == "" || (len(line) == 1 && line[0] >= '0' && line[0] < '0'+pageSize):
			n, _ := strconv.Atoi(line)
			i := page*pageSize + n
			if i >= len(cands) {
				fmt.Fprintf(s.out, "no candidate %d\n", n)
				continue
			}
			res, err = s.pick(r, idfile.Ref{SetCode: cands[i].SetCode, Name: cands[i].Name})
		case line == "m":
			if (page+1)*pageSize >= len(cands) {
				fmt.Fprintln(s.out, "no more candidates")
				continue
			}
			page++
			s.page(r.Store, cands, page)
			continue
		case line == "b":
			if page == 0 {
				fmt.Fprintln(s.out, "these are the first candidates")
				continue
			}
			page--
			s.page(r.Store, cands, page)
			continue
		case line == "i":
			res, err = s.ignore(r)
		case line == "c":
			res, err = s.create(r)
		case line == "s":
			return skipped, nil
		case line == "q":
			return stopped, nil
		default:
			refs := s.named(line)
			switch {
			case len(refs) == 1:
				res, err = s.pick(r, refs[0])
			case len(refs) > 1:
				fmt.Fprintf(s.out, "%d sets have %q; pick it by number\n", len(refs), line)
				continue
			default:
				fmt.Fprint(s.out, help)
				continue
			}
		}
		if err != nil || res != again {
			return res, err
		}
		show()
	}
}

// page prints one page of candidates, each with its id of store if any,
// cleaned as store text is.
func (s *session) page(store string, cands []Candidate, page int) {
	if len(cands) == 0 {
		fmt.Fprintln(s.out, "  no products to offer")
		return
	}
	for n, c := range cands[page*pageSize : min(len(cands), (page+1)*pageSize)] {
		has := ""
		if id := s.g.Sets[c.SetCode][c.Name].Identifiers[store]; id != "" {
			has = fmt.Sprintf(" (%s %s)", store, idfile.CleanText(id))
		}
		fmt.Fprintf(s.out, "  %d - [%s] %s%s\n", n, idfile.CleanText(c.SetCode), idfile.CleanText(c.Name), has)
	}
}

// named are the products called name, by set code.
func (s *session) named(name string) []idfile.Ref {
	var refs []idfile.Ref
	for _, code := range slices.Sorted(maps.Keys(s.g.Sets)) {
		if _, ok := s.g.Sets[code][name]; ok {
			refs = append(refs, idfile.Ref{SetCode: code, Name: name})
		}
	}
	return refs
}

// pick makes the entry's id the product's confirmed id of its store. An id
// the product already holds of that store is replaced only on "y", and is
// then held in review.
func (s *session) pick(r idfile.Review, ref idfile.Ref) (result, error) {
	old := s.g.Sets[ref.SetCode][ref.Name].Identifiers[r.Store]
	if old != "" {
		yes, ok := s.ask(fmt.Sprintf("replace %s? [y/N] ", idfile.CleanText(old)))
		if !ok {
			return stopped, nil
		}
		if yes != "y" && yes != "Y" {
			return again, nil
		}
	}
	return s.apply(r, func() {
		p := s.g.Sets[ref.SetCode][ref.Name]
		p.Identifiers = maps.Clone(p.Identifiers)
		if p.Identifiers == nil {
			p.Identifiers = map[string]string{}
		}
		p.Identifiers[r.Store] = r.ID
		p.Proposed = slices.DeleteFunc(slices.Clone(p.Proposed), func(st string) bool { return st == r.Store })
		if len(p.Proposed) == 0 {
			p.Proposed = nil
		}
		s.g.Sets[ref.SetCode][ref.Name] = p
		if old != "" {
			s.g.Review = append(s.g.Review, idfile.Review{Store: r.Store, ID: old, Name: ref.Name, Reason: replaced, Hold: true})
		}
	})
}

// ignore moves the entry to ignore.yaml with the reason given. An entry named
// as a product of the files is written as filed under it: the id is not that
// product, and propose.NowListed asks about an ignored id with its exact name.
func (s *session) ignore(r idfile.Review) (result, error) {
	reason, ok := s.ask("reason [" + defaultReason + "]: ")
	if !ok {
		return stopped, nil
	}
	if reason == "" {
		reason = defaultReason
	}
	name := r.Name
	if len(s.named(name)) > 0 {
		name = "filed under " + name
	}
	return s.apply(r, func() {
		s.g.Ignore = append(s.g.Ignore, idfile.Ignored{Store: r.Store, ID: r.ID, Name: name, Reason: reason})
	})
}

// create makes a product holding the entry's id, confirmed, in the set
// and under the name given.
func (s *session) create(r idfile.Review) (result, error) {
	if s.g.Name == idfile.Magic {
		return s.refuse("every magic product is MTGJSON's; pick one by its name")
	}
	code, ok := s.ask("set code: ")
	if !ok {
		return stopped, nil
	}
	if code == "" {
		return s.refuse("no set code given")
	}
	if s.sets != nil && !s.sets(code) {
		return s.refuse(fmt.Sprintf("the datastore has no sealed product in set %q", code))
	}
	if _, ok := s.g.Sets[code]; !ok {
		yes, ok := s.ask(fmt.Sprintf("no %s yet, create a new set? [y/N] ", idfile.FileName(code)))
		if !ok {
			return stopped, nil
		}
		if yes != "y" && yes != "Y" {
			return again, nil
		}
	}
	name := strings.TrimSpace(check.PlainQuotes(idfile.CleanText(r.Name)))
	typed, ok := s.ask(fmt.Sprintf("name [%s]: ", name))
	if !ok {
		return stopped, nil
	}
	if typed != "" {
		name = check.PlainQuotes(typed)
	}
	if name == "" {
		return s.refuse("a product needs a name")
	}
	if err := check.NameError(name, true); err != nil {
		return s.refuse(fmt.Sprintf("%q %v", name, err))
	}
	if _, taken := s.g.Sets[code][name]; taken {
		return s.refuse(fmt.Sprintf("set %q already has %q", code, name))
	}
	slug, err := check.CreatedSlug(name)
	if err != nil {
		return s.refuse(fmt.Sprintf("%q: %v", name, err))
	}
	for _, other := range slices.Sorted(maps.Keys(s.g.Sets[code])) {
		if _, catalog := s.g.Sets[code][other].Identifiers[idfile.TCGplayerID]; !catalog && idfile.Slug(other) == slug {
			return s.refuse(fmt.Sprintf("%q has the slug %q, as %q of set %q does", name, slug, other, code))
		}
	}
	return s.apply(r, func() {
		if s.g.Sets == nil {
			s.g.Sets = map[string]map[string]idfile.Product{}
		}
		if s.g.Sets[code] == nil {
			s.g.Sets[code] = map[string]idfile.Product{}
		}
		s.g.Sets[code][name] = idfile.Product{Identifiers: map[string]string{r.Store: r.ID}}
	})
}

func (s *session) refuse(why string) (result, error) {
	fmt.Fprintf(s.out, "refused: %s\n", why)
	return again, nil
}

// apply makes change, takes the entry out of review, and saves; a change
// Verify finds a problem with is undone instead.
func (s *session) apply(r idfile.Review, change func()) (result, error) {
	backup := clone(s.g)
	change()
	s.g.Review = slices.DeleteFunc(s.g.Review, func(x idfile.Review) bool { return x.Store == r.Store && x.ID == r.ID })
	if problems := check.Verify(s.g); len(problems) > 0 {
		*s.g = *backup
		for _, p := range problems {
			fmt.Fprintf(s.out, "refused: %s\n", p)
		}
		return again, nil
	}
	if err := s.save(); err != nil {
		return stopped, fmt.Errorf("settling %s %q: %w", r.Store, r.ID, err)
	}
	return settled, nil
}

// clone copies g deep enough to undo a change: a change replaces a
// product's maps and lists, never writing into them.
func clone(g *idfile.Game) *idfile.Game {
	c := &idfile.Game{Name: g.Name, Ignore: slices.Clone(g.Ignore), Review: slices.Clone(g.Review)}
	if g.Sets != nil {
		c.Sets = make(map[string]map[string]idfile.Product, len(g.Sets))
		for code, products := range g.Sets {
			c.Sets[code] = maps.Clone(products)
		}
	}
	return c
}
