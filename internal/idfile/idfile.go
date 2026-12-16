// Package idfile reads and writes the YAML id files under data/<game>.
// It is the only code that touches them.
package idfile

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mtgban/non-mtg-sealed/internal/atomicfile"

	"go.yaml.in/yaml/v3"
)

// Stores are the store id names a product may carry, in file order.
var Stores = []string{"mcmId", "cardtraderId", "csiId", "scgId", "miniaturemarketId"}

// TCGplayerID is the identifier name of a product's TCGplayer product id.
const TCGplayerID = "tcgplayerProductId"

// IDNames are the identifier names a product can hold, in file order:
// tcgplayerProductId, then Stores.
var IDNames = append([]string{TCGplayerID}, Stores...)

// Magic is the name of the Magic game, whose id names differ from the
// other games'.
const Magic = "magic"

var (
	magicStores  = []string{"cardKingdomId", "abuId", "hareruyaId", "mcmId", "cardtraderId", "csiId", "scgId", "miniaturemarketId"}
	magicIDNames = append([]string{TCGplayerID}, magicStores...)
)

// StoresFor are the store id names a product of game may carry, in file order.
func StoresFor(game string) []string {
	if game == Magic {
		return magicStores
	}
	return Stores
}

// IDNamesFor are the identifier names a product of game can hold, in file order.
func IDNamesFor(game string) []string {
	if game == Magic {
		return magicIDNames
	}
	return IDNames
}

// Product is one sealed product of a set, keyed in its set by name.
type Product struct {
	Identifiers map[string]string // IDNames -> id
	Proposed    []string          // stores whose id nobody has confirmed
}

// Ref names one product of a game: its set and its name.
type Ref struct{ SetCode, Name string }

// String names the product for a message: "<name>" (set "<code>").
func (r Ref) String() string {
	return fmt.Sprintf("%q (set %q)", r.Name, r.SetCode)
}

// QuoteAll quotes each string and joins them with commas.
func QuoteAll(list []string) string {
	q := make([]string, len(list))
	for i, s := range list {
		q[i] = strconv.Quote(s)
	}
	return strings.Join(q, ", ")
}

// CleanText makes store text safe to save and print: invalid UTF-8
// becomes U+FFFD and control characters are dropped.
func CleanText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "�"))
}

// IsCleanText reports whether s is valid UTF-8 with no control character.
func IsCleanText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// Ignored is a store product that is deliberately not matched.
type Ignored struct {
	Store  string
	ID     string
	Name   string
	Reason string
}

// Review is a store product the tool could not place, left for a person.
type Review struct {
	Store  string // one of StoresFor the game
	ID     string
	Name   string // the store's name for it
	Reason string
	Hold   bool // taken back from a product; only a person clears it
}

// Game is everything under one data/<game> directory.
type Game struct {
	Name   string                        // the game, from its directory's name
	Sets   map[string]map[string]Product // set code -> product name -> product
	Ignore []Ignored
	Review []Review
}

// Clone copies g deep enough that replacing a product, an entry or a list in
// the copy leaves g as it is.
func (g *Game) Clone() *Game {
	out := *g
	out.Sets = make(map[string]map[string]Product, len(g.Sets))
	for code, products := range g.Sets {
		out.Sets[code] = maps.Clone(products)
	}
	out.Ignore = slices.Clone(g.Ignore)
	out.Review = slices.Clone(g.Review)
	return &out
}

// Find answers the product holding id under idName, anywhere in the game.
// Should several hold it, the first by set code then name answers.
func (g *Game) Find(idName, id string) (setCode, name string, ok bool) {
	for _, code := range slices.Sorted(maps.Keys(g.Sets)) {
		for _, n := range slices.Sorted(maps.Keys(g.Sets[code])) {
			if v, has := g.Sets[code][n].Identifiers[idName]; has && v == id {
				return code, n, true
			}
		}
	}
	return "", "", false
}

// Slug is the form datastore-gen mints a created product's id from:
// lowercased, each run of characters outside a-z0-9 one "-", trimmed.
func Slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				_ = b.WriteByte('-')
			}
			dash = false
			_, _ = b.WriteRune(r)
			continue
		}
		dash = true
	}
	return b.String()
}

const (
	ignoreFile = "ignore.yaml"
	reviewFile = "review.yaml"
	codeKey    = "code:"
	fileSuffix = ".yaml"
)

// numericStore reports whether a store's ids are positive whole numbers.
func numericStore(store string) bool {
	switch store {
	case "mcmId", "cardtraderId", "cardKingdomId", "abuId", "hareruyaId":
		return true
	}
	return false
}

// FileName is the file a set code is kept in, without directory.
func FileName(setCode string) string { return fileName(setCode) }

// fileName is a variable so a test can force a collision.
var fileName = encodeFileName

// encodeFileName keeps A-Z, 0-9, _ and - and writes every other byte as ~XX
// (uppercase hex), so the name is injective even compared case-insensitively.
// A reserved Windows device name, or one of our own files, gets a trailing ~.
func encodeFileName(code string) string {
	var b strings.Builder
	for i := 0; i < len(code); i++ {
		c := code[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_', c == '-':
			_ = b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "~%02X", c)
		}
	}
	base := b.String()
	if base == "" || reserved(base) {
		base += "~"
	}
	return base + fileSuffix
}

func reserved(base string) bool {
	switch base {
	case "CON", "PRN", "AUX", "NUL", "IGNORE", "REVIEW":
		return true
	}
	if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) {
		return base[3] >= '1' && base[3] <= '9'
	}
	return false
}

// CompareIDs orders ids numerically for the number stores, as strings otherwise.
func CompareIDs(store, a, b string) int {
	if numericStore(store) {
		x, errX := strconv.Atoi(a)
		y, errY := strconv.Atoi(b)
		if errX == nil && errY == nil {
			return cmp.Compare(x, y)
		}
	}
	return strings.Compare(a, b)
}

// StoreIndex is a store's place in StoresFor(game), the order files list
// stores in; an unknown store sorts last.
func StoreIndex(game, store string) int {
	list := StoresFor(game)
	if i := slices.Index(list, store); i >= 0 {
		return i
	}
	return len(list)
}

// setDoc, productDoc, ignoreDoc and reviewDoc are the decoded shapes of the
// file kinds.
type setDoc struct {
	Code     *string               `yaml:"code"`
	Products map[string]productDoc `yaml:"products"`
}

type productDoc struct {
	Identifiers map[string]string `yaml:"identifiers"`
	Proposed    []string          `yaml:"proposed"`
}

type ignoreDoc struct {
	Store  string `yaml:"store"`
	ID     string `yaml:"id"`
	Name   string `yaml:"name"`
	Reason string `yaml:"reason"`
}

type reviewDoc struct {
	Store  string `yaml:"store"`
	ID     string `yaml:"id"`
	Name   string `yaml:"name"`
	Reason string `yaml:"reason"`
	Hold   bool   `yaml:"hold"`
}

func decodeStrict(data []byte, out any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(out); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("more than one YAML document")
		}
		return err
	}
	return nil
}

// NormID checks the store and returns the id in canonical form: a number
// store's id must be a positive integer and loses any padding or sign; a
// string store's id must be non-empty with no surrounding space.
func NormID(game, store, id string) (string, error) {
	if !slices.Contains(StoresFor(game), store) {
		return "", fmt.Errorf("unknown store %q", store)
	}
	if numericStore(store) {
		return normNumber(store, id)
	}
	if id == "" || strings.TrimSpace(id) != id {
		return "", fmt.Errorf("%s %q is empty or has surrounding space", store, id)
	}
	return id, nil
}

// NormIdentifier is NormID for every name of IDNamesFor(game): a TCGplayer
// product id is a positive integer, as a number store's id is.
func NormIdentifier(game, idName, id string) (string, error) {
	if idName == TCGplayerID {
		return normNumber(idName, id)
	}
	if !slices.Contains(StoresFor(game), idName) {
		return "", fmt.Errorf("unknown identifier %q", idName)
	}
	return NormID(game, idName, id)
}

func normNumber(idName, id string) (string, error) {
	n, err := strconv.Atoi(id)
	if err != nil || n <= 0 {
		return "", fmt.Errorf("%s %q is not a positive number", idName, id)
	}
	return strconv.Itoa(n), nil
}

// Load reads data/<game>; a directory that does not exist is an empty Game.
func Load(dir string) (*Game, error) {
	g := &Game{Name: filepath.Base(dir), Sets: map[string]map[string]Product{}}
	ents, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return g, nil
	}
	if err != nil {
		return nil, err
	}
	from := map[string]string{} // set code -> file it came from
	for _, de := range ents {
		name := de.Name()
		if de.IsDir() {
			continue
		}
		path := filepath.Join(dir, name)
		if lower := strings.ToLower(name); !strings.HasSuffix(name, fileSuffix) &&
			(strings.HasSuffix(lower, ".yml") || strings.HasSuffix(lower, fileSuffix)) {
			return nil, fmt.Errorf("%s: only .yaml files are read; rename it to end in .yaml", path)
		}
		if !strings.HasSuffix(name, fileSuffix) {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if err := checkComments(data); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if name == ignoreFile || name == reviewFile {
			if name == ignoreFile {
				g.Ignore, err = parseIgnore(g.Name, data)
			} else {
				g.Review, err = parseReview(g.Name, data)
			}
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			continue
		}
		code, products, err := parseSet(g.Name, data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		// A file named in another case is the same set; Save renames it.
		if want := FileName(code); !strings.EqualFold(name, want) {
			return nil, fmt.Errorf("%s: holds set %q, which belongs in %s", path, code, want)
		}
		if prev, dup := from[code]; dup {
			return nil, fmt.Errorf("set %q is in both %s and %s", code, prev, path)
		}
		from[code] = path
		if len(products) > 0 {
			g.Sets[code] = products
		}
	}
	return g, nil
}

func parseSet(game string, data []byte) (string, map[string]Product, error) {
	var doc setDoc
	if err := decodeStrict(data, &doc); err != nil {
		return "", nil, err
	}
	if doc.Code == nil || *doc.Code == "" {
		return "", nil, errors.New("a set file needs its set code under \"code\"")
	}
	if err := nullKeys(data); err != nil {
		return "", nil, err
	}
	out := map[string]Product{}
	for name, d := range doc.Products {
		if name == "" {
			return "", nil, errors.New("a product has an empty name")
		}
		p := Product{}
		for idName, id := range d.Identifiers {
			n, err := NormIdentifier(game, idName, id)
			if err != nil {
				return "", nil, fmt.Errorf("product %q: %w", name, err)
			}
			if p.Identifiers == nil {
				p.Identifiers = map[string]string{}
			}
			p.Identifiers[idName] = n
		}
		for _, s := range d.Proposed {
			if !slices.Contains(StoresFor(game), s) {
				return "", nil, fmt.Errorf("product %q: proposed names unknown store %q", name, s)
			}
		}
		p.Proposed = d.Proposed
		out[name] = p
	}
	return *doc.Code, out, nil
}

// nullKeys refuses a mapping key YAML reads as null, which the decoder
// would drop without a word.
func nullKeys(data []byte) error {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return err
	}
	var walk func(n *yaml.Node) error
	walk = func(n *yaml.Node) error {
		for i, c := range n.Content {
			if n.Kind == yaml.MappingNode && i%2 == 0 && c.ShortTag() == "!!null" {
				return fmt.Errorf("line %d: a key reads as null; quote it", c.Line)
			}
			if err := walk(c); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(&doc)
}

// commentError says why a comment is refused: Save rewrites every file
// from its fields, so a comment would be silently dropped.
func commentError(line int) error {
	return fmt.Errorf("line %d: comments are not kept, as validate rewrites the file; "+
		"a file may hold no comment, and the reason a store product is ignored "+
		"goes in ignore.yaml's reason field", line)
}

// checkComments refuses any comment, naming the line of the first one.
func checkComments(data []byte) error {
	lines := strings.Split(string(data), "\n")
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return err
	}
	if doc.Kind == 0 {
		// No document: every line left is blank or a comment.
		for i := range lines {
			if strings.TrimSpace(lines[i]) != "" {
				return commentError(i + 1)
			}
		}
		return nil
	}
	var found []string
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		for _, c := range []string{n.HeadComment, n.LineComment, n.FootComment} {
			for l := range strings.SplitSeq(c, "\n") {
				if l = strings.TrimSpace(l); l != "" {
					found = append(found, l)
				}
			}
		}
		for _, k := range n.Content {
			walk(k)
		}
	}
	walk(&doc)
	if len(found) == 0 {
		return nil
	}
	for i := range lines {
		l := strings.TrimSpace(lines[i])
		for _, c := range found {
			if l == c || strings.HasSuffix(l, " "+c) || strings.HasSuffix(l, "\t"+c) {
				return commentError(i + 1)
			}
		}
	}
	return commentError(doc.Line)
}

func parseIgnore(game string, data []byte) ([]Ignored, error) {
	var docs []ignoreDoc
	if err := decodeStrict(data, &docs); err != nil {
		return nil, err
	}
	var out []Ignored
	for _, d := range docs {
		id, err := NormID(game, d.Store, d.ID)
		if err != nil {
			return nil, err
		}
		d.ID = id
		out = append(out, Ignored(d))
	}
	return out, nil
}

func parseReview(game string, data []byte) ([]Review, error) {
	var docs []reviewDoc
	if err := decodeStrict(data, &docs); err != nil {
		return nil, err
	}
	var out []Review
	for _, d := range docs {
		id, err := NormID(game, d.Store, d.ID)
		if err != nil {
			return nil, err
		}
		d.ID = id
		out = append(out, Review(d))
	}
	return out, nil
}

// Save writes every set file, ignore.yaml and review.yaml, and deletes a
// file whose list holds no entry any more.
func (g *Game) Save(dir string) error {
	type file struct {
		name string
		data []byte
	}
	var files []file
	taken := map[string]string{} // lowercased file name -> set code
	for _, code := range slices.Sorted(maps.Keys(g.Sets)) {
		if len(g.Sets[code]) == 0 {
			continue
		}
		name := FileName(code)
		key := strings.ToLower(name)
		if prev, dup := taken[key]; dup {
			return fmt.Errorf("sets %q and %q both map to %s", prev, code, name)
		}
		taken[key] = code
		data, err := encodeSet(g.Name, code, g.Sets[code])
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Join(dir, name), err)
		}
		files = append(files, file{name, data})
	}
	ignoreData, err := encodeIgnore(g.Name, g.Ignore)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Join(dir, ignoreFile), err)
	}
	if ignoreData != nil {
		files = append(files, file{ignoreFile, ignoreData})
	}
	reviewData, err := encodeReview(g.Name, g.Review)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Join(dir, reviewFile), err)
	}
	if reviewData != nil {
		files = append(files, file{reviewFile, reviewData})
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, f := range files {
		if err := atomicfile.Write(filepath.Join(dir, f.name), f.data); err != nil {
			return err
		}
	}
	written := make([]string, 0, len(files))
	for _, f := range files {
		written = append(written, f.name)
	}
	return removeStale(dir, written)
}

// removeStale deletes set files, ignore.yaml and review.yaml that Save no
// longer writes. A yaml file that does not start with "code:" is not ours and stays.
func removeStale(dir string, written []string) error {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, de := range ents {
		name := de.Name()
		if de.IsDir() || !strings.HasSuffix(name, fileSuffix) {
			continue
		}
		path := filepath.Join(dir, name)
		if name == ignoreFile || name == reviewFile {
			if slices.Contains(written, name) {
				continue
			}
		} else {
			if sameAsWritten(dir, name, written) {
				continue
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if !bytes.HasPrefix(data, []byte(codeKey)) {
				continue
			}
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}

// sameAsWritten reports whether name is a file Save just wrote: the exact
// name, or a case variant that is the same file (a case-insensitive disk).
func sameAsWritten(dir, name string, written []string) bool {
	if slices.Contains(written, name) {
		return true
	}
	info, err := os.Stat(filepath.Join(dir, name))
	if err != nil {
		return false
	}
	for _, w := range written {
		if !strings.EqualFold(w, name) {
			continue
		}
		if wi, err := os.Stat(filepath.Join(dir, w)); err == nil && os.SameFile(info, wi) {
			return true
		}
	}
	return false
}

func str(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
}

func quoted(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v, Style: yaml.DoubleQuotedStyle}
}

// idNode is a store id in canonical form, quoted as in a set file.
func idNode(game, store, id string) (*yaml.Node, error) {
	id, err := NormID(game, store, id)
	if err != nil {
		return nil, err
	}
	return quoted(id), nil
}

func mapping(kv ...*yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: kv}
}

func flowSeq(items ...*yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle, Content: items}
}

func render(n *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(n); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func encodeSet(game, code string, products map[string]Product) ([]byte, error) {
	if code == "" {
		return nil, errors.New("a set has an empty code")
	}
	list := mapping()
	for _, name := range slices.Sorted(maps.Keys(products)) {
		if name == "" {
			return nil, errors.New("a product has an empty name")
		}
		p := products[name]
		for idName := range p.Identifiers {
			if !slices.Contains(IDNamesFor(game), idName) {
				return nil, fmt.Errorf("product %q: unknown identifier %q", name, idName)
			}
		}
		m := mapping()
		var ids []*yaml.Node
		for _, idName := range IDNamesFor(game) {
			id, ok := p.Identifiers[idName]
			if !ok {
				continue
			}
			n, err := NormIdentifier(game, idName, id)
			if err != nil {
				return nil, fmt.Errorf("product %q: %w", name, err)
			}
			ids = append(ids, str(idName), quoted(n))
		}
		if len(ids) > 0 {
			m.Content = append(m.Content, str("identifiers"), mapping(ids...))
		}
		if len(p.Proposed) > 0 {
			prop := slices.Clone(p.Proposed)
			for _, s := range prop {
				if !slices.Contains(StoresFor(game), s) {
					return nil, fmt.Errorf("product %q: proposed names unknown store %q", name, s)
				}
			}
			slices.SortFunc(prop, func(a, b string) int { return cmp.Compare(StoreIndex(game, a), StoreIndex(game, b)) })
			prop = slices.Compact(prop)
			items := make([]*yaml.Node, len(prop))
			for i, s := range prop {
				items[i] = str(s)
			}
			m.Content = append(m.Content, str("proposed"), flowSeq(items...))
		}
		list.Content = append(list.Content, str(name), m)
	}
	return render(mapping(str("code"), str(code), str("products"), list))
}

// encodeIgnore returns nil when there is nothing to write.
func encodeIgnore(game string, list []Ignored) ([]byte, error) {
	rows := make([]Review, len(list))
	for i, ig := range list {
		rows[i] = Review{Store: ig.Store, ID: ig.ID, Name: ig.Name, Reason: ig.Reason}
	}
	return encodeRows(game, rows, false)
}

// encodeReview returns nil when there is nothing to write.
func encodeReview(game string, list []Review) ([]byte, error) {
	return encodeRows(game, list, true)
}

// CompareReview orders review.yaml rows of the eight non-Magic games as Save
// writes them: by store, id, then name.
func CompareReview(a, b Review) int { return CompareReviewFor("", a, b) }

// CompareReviewFor is CompareReview for the rows of game.
func CompareReviewFor(game string, a, b Review) int {
	return cmp.Or(compareStoreID(game, a, b), strings.Compare(a.Name, b.Name))
}

// compareStoreID orders rows by store, then id; ignore.yaml stops there.
func compareStoreID(game string, a, b Review) int {
	return cmp.Or(cmp.Compare(StoreIndex(game, a.Store), StoreIndex(game, b.Store)), CompareIDs(a.Store, a.ID, b.ID))
}

// encodeRows writes ignore.yaml or review.yaml, sorted by store, id and,
// for review.yaml, name. Hold is written only when true.
func encodeRows(game string, list []Review, byName bool) ([]byte, error) {
	if len(list) == 0 {
		return nil, nil
	}
	sorted := slices.Clone(list)
	if byName {
		slices.SortStableFunc(sorted, func(a, b Review) int { return CompareReviewFor(game, a, b) })
	} else {
		slices.SortStableFunc(sorted, func(a, b Review) int { return compareStoreID(game, a, b) })
	}
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, r := range sorted {
		id, err := idNode(game, r.Store, r.ID)
		if err != nil {
			return nil, err
		}
		m := mapping(
			str("store"), str(r.Store),
			str("id"), id,
			str("name"), str(r.Name),
			str("reason"), str(r.Reason),
		)
		if r.Hold {
			m.Content = append(m.Content, str("hold"), &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"})
		}
		seq.Content = append(seq.Content, m)
	}
	return render(seq)
}
