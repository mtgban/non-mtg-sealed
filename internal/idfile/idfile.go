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

	"github.com/mtgban/non-mtg-sealed/internal/atomicfile"

	"go.yaml.in/yaml/v3"
)

// Stores are the id names a set file may carry, in file order.
var Stores = []string{"mcmId", "cardtraderId", "csiId", "scgId", "miniaturemarketId"}

// Entry is one sealed product, keyed by its TCGplayer product id.
type Entry struct {
	TCGplayerProductID int
	Name               string
	Identifiers        map[string][]string // store -> ids, always strings in memory
	Proposed           []string            // stores whose ids nobody has confirmed
}

// Ignored is a store product that is deliberately not matched.
type Ignored struct {
	Store  string
	ID     string
	Name   string
	Reason string
}

// Game is everything under one data/<game> directory.
type Game struct {
	Sets   map[string][]Entry // set code -> entries
	Ignore []Ignored
}

const (
	ignoreFile = "ignore.yaml"
	reviewFile = "review.yaml"
	setPrefix  = "# set: "
	fileSuffix = ".yaml"
)

// numericStore reports whether a store's ids are written as YAML numbers.
func numericStore(store string) bool {
	return store == "mcmId" || store == "cardtraderId"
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

// cmpID orders ids numerically for the number stores, as strings otherwise.
func cmpID(store, a, b string) int {
	if numericStore(store) {
		x, errX := strconv.Atoi(a)
		y, errY := strconv.Atoi(b)
		if errX == nil && errY == nil {
			return cmp.Compare(x, y)
		}
	}
	return strings.Compare(a, b)
}

func storeIndex(store string) int {
	if i := slices.Index(Stores, store); i >= 0 {
		return i
	}
	return len(Stores)
}

// entryDoc and ignoreDoc are the decoded shapes of the two file kinds.
type entryDoc struct {
	TCGplayerProductID int                 `yaml:"tcgplayerProductId"`
	Name               string              `yaml:"name"`
	Identifiers        map[string][]string `yaml:"identifiers"`
	Proposed           []string            `yaml:"proposed"`
}

type ignoreDoc struct {
	Store  string `yaml:"store"`
	ID     string `yaml:"id"`
	Name   string `yaml:"name"`
	Reason string `yaml:"reason"`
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

// normID checks the store and returns the id in canonical form: a number
// store's id must be a positive integer and loses any padding or sign; a
// string store's id must be non-empty with no surrounding space.
func normID(store, id string) (string, error) {
	if !slices.Contains(Stores, store) {
		return "", fmt.Errorf("unknown store %q", store)
	}
	if numericStore(store) {
		n, err := strconv.Atoi(id)
		if err != nil || n <= 0 {
			return "", fmt.Errorf("%s %q is not a positive number", store, id)
		}
		return strconv.Itoa(n), nil
	}
	if id == "" || strings.TrimSpace(id) != id {
		return "", fmt.Errorf("%s %q is empty or has surrounding space", store, id)
	}
	return id, nil
}

// normList normalizes every id of one store and drops repeats.
func normList(store string, ids []string) ([]string, error) {
	var out []string
	if !slices.Contains(Stores, store) {
		return nil, fmt.Errorf("unknown store %q", store)
	}
	for _, id := range ids {
		n, err := normID(store, id)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out, nil
}

// Load reads data/<game>; a directory that does not exist is an empty Game.
func Load(dir string) (*Game, error) {
	g := &Game{Sets: map[string][]Entry{}}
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
		if !strings.HasSuffix(name, fileSuffix) || name == reviewFile {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if name == ignoreFile {
			if err := checkComments(data, false); err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			if g.Ignore, err = parseIgnore(data); err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			continue
		}
		code, entries, err := parseSet(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if prev, dup := from[code]; dup {
			return nil, fmt.Errorf("set %q is in both %s and %s", code, prev, path)
		}
		from[code] = path
		if len(entries) > 0 {
			g.Sets[code] = entries
		}
	}
	return g, nil
}

func parseSet(data []byte) (string, []Entry, error) {
	first, _, _ := strings.Cut(string(data), "\n")
	code, ok := strings.CutPrefix(strings.TrimRight(first, "\r"), setPrefix)
	code = strings.TrimSpace(code)
	if !ok || code == "" {
		return "", nil, errors.New("first line must be \"# set: <code>\"")
	}
	if trailingComment(code) {
		return "", nil, commentError(1)
	}
	if err := checkComments(data, true); err != nil {
		return "", nil, err
	}
	var docs []entryDoc
	if err := decodeStrict(data, &docs); err != nil {
		return "", nil, err
	}
	var out []Entry
	for _, d := range docs {
		e := Entry{TCGplayerProductID: d.TCGplayerProductID, Name: d.Name}
		for store, ids := range d.Identifiers {
			list, err := normList(store, ids)
			if err != nil {
				return "", nil, fmt.Errorf("product %d: %w", d.TCGplayerProductID, err)
			}
			if len(list) > 0 {
				if e.Identifiers == nil {
					e.Identifiers = map[string][]string{}
				}
				e.Identifiers[store] = list
			}
		}
		for _, s := range d.Proposed {
			if !slices.Contains(Stores, s) {
				return "", nil, fmt.Errorf("product %d: proposed names unknown store %q", d.TCGplayerProductID, s)
			}
		}
		e.Proposed = d.Proposed
		out = append(out, e)
	}
	return code, out, nil
}

// trailingComment reports a header code holding what YAML reads as a
// comment; Load refuses it, so Save never writes one.
func trailingComment(code string) bool {
	return strings.Contains(code, " #") || strings.Contains(code, "\t#")
}

// commentError says why a comment is refused: Save rewrites every file
// from its fields, so a comment would be silently dropped.
func commentError(line int) error {
	return fmt.Errorf("line %d: comments are not kept, as validate rewrites the file; "+
		"the only comment a file may hold is a set file's \"# set: <code>\" header, "+
		"and the reason a store product is ignored goes in ignore.yaml's reason field", line)
}

// checkComments refuses any comment but a set file's header (its first
// line), naming the line of the first one.
func checkComments(data []byte, header bool) error {
	lines := strings.Split(string(data), "\n")
	start := 0
	if header {
		start = 1
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return err
	}
	if doc.Kind == 0 {
		// No document: every line left is blank or a comment.
		for i := start; i < len(lines); i++ {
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
	if header {
		if i := slices.Index(found, strings.TrimSpace(lines[0])); i >= 0 {
			found = slices.Delete(found, i, i+1)
		}
	}
	if len(found) == 0 {
		return nil
	}
	for i := start; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		for _, c := range found {
			if l == c || strings.HasSuffix(l, " "+c) || strings.HasSuffix(l, "\t"+c) {
				return commentError(i + 1)
			}
		}
	}
	return commentError(doc.Line)
}

func parseIgnore(data []byte) ([]Ignored, error) {
	var docs []ignoreDoc
	if err := decodeStrict(data, &docs); err != nil {
		return nil, err
	}
	var out []Ignored
	for _, d := range docs {
		id, err := normID(d.Store, d.ID)
		if err != nil {
			return nil, err
		}
		d.ID = id
		out = append(out, Ignored(d))
	}
	return out, nil
}

// Save writes every set file and ignore.yaml, and deletes a set file
// whose set holds no entry any more. It never touches review.yaml.
func (g *Game) Save(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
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
		data, err := encodeSet(code, g.Sets[code])
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Join(dir, name), err)
		}
		files = append(files, file{name, data})
	}
	ignoreData, err := encodeIgnore(g.Ignore)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Join(dir, ignoreFile), err)
	}
	if ignoreData != nil {
		files = append(files, file{ignoreFile, ignoreData})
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
	return removeStale(dir, written, ignoreData != nil)
}

// removeStale deletes set files and ignore.yaml that Save no longer writes.
// A yaml file without a "# set:" first line is not ours and stays.
func removeStale(dir string, written []string, keepIgnore bool) error {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, de := range ents {
		name := de.Name()
		if de.IsDir() || !strings.HasSuffix(name, fileSuffix) || name == reviewFile {
			continue
		}
		path := filepath.Join(dir, name)
		if name == ignoreFile {
			if keepIgnore {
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
			if !bytes.HasPrefix(data, []byte(setPrefix)) {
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

// idNode is a number for the number stores and a quoted string otherwise.
func idNode(store, id string) (*yaml.Node, error) {
	id, err := normID(store, id)
	if err != nil {
		return nil, err
	}
	if numericStore(store) {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: id}, nil
	}
	return quoted(id), nil
}

func mapping(kv ...*yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: kv}
}

func flowSeq(items ...*yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle, Content: items}
}

func render(header string, seq *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	_, _ = buf.WriteString(header)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(seq); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func encodeSet(code string, entries []Entry) ([]byte, error) {
	if strings.ContainsAny(code, "\r\n") || strings.TrimSpace(code) != code || code == "" || trailingComment(code) {
		return nil, fmt.Errorf("set code %q cannot be written as a %q header that reads back", code, setPrefix+"<code>")
	}
	sorted := slices.Clone(entries)
	slices.SortStableFunc(sorted, func(a, b Entry) int {
		return cmp.Compare(a.TCGplayerProductID, b.TCGplayerProductID)
	})
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, e := range sorted {
		m := mapping(
			str("tcgplayerProductId"), &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(e.TCGplayerProductID)},
			str("name"), str(e.Name),
		)
		var ids []*yaml.Node
		for _, store := range Stores {
			list, err := normList(store, e.Identifiers[store])
			if err != nil {
				return nil, fmt.Errorf("product %d: %w", e.TCGplayerProductID, err)
			}
			if len(list) == 0 {
				continue
			}
			slices.SortFunc(list, func(a, b string) int { return cmpID(store, a, b) })
			items := make([]*yaml.Node, 0, len(list))
			for _, id := range list {
				n, err := idNode(store, id)
				if err != nil {
					return nil, fmt.Errorf("product %d: %w", e.TCGplayerProductID, err)
				}
				items = append(items, n)
			}
			ids = append(ids, str(store), flowSeq(items...))
		}
		for store := range e.Identifiers {
			if !slices.Contains(Stores, store) {
				return nil, fmt.Errorf("product %d: unknown store %q", e.TCGplayerProductID, store)
			}
		}
		if len(ids) > 0 {
			m.Content = append(m.Content, str("identifiers"), mapping(ids...))
		}
		if len(e.Proposed) > 0 {
			prop := slices.Clone(e.Proposed)
			for _, s := range prop {
				if !slices.Contains(Stores, s) {
					return nil, fmt.Errorf("product %d: proposed names unknown store %q", e.TCGplayerProductID, s)
				}
			}
			slices.SortFunc(prop, func(a, b string) int { return cmp.Compare(storeIndex(a), storeIndex(b)) })
			prop = slices.Compact(prop)
			items := make([]*yaml.Node, len(prop))
			for i, s := range prop {
				items[i] = str(s)
			}
			m.Content = append(m.Content, str("proposed"), flowSeq(items...))
		}
		seq.Content = append(seq.Content, m)
	}
	return render(setPrefix+code+"\n", seq)
}

// encodeIgnore returns nil when there is nothing to write.
func encodeIgnore(list []Ignored) ([]byte, error) {
	if len(list) == 0 {
		return nil, nil
	}
	sorted := slices.Clone(list)
	slices.SortStableFunc(sorted, func(a, b Ignored) int {
		if c := cmp.Compare(storeIndex(a.Store), storeIndex(b.Store)); c != 0 {
			return c
		}
		return cmpID(a.Store, a.ID, b.ID)
	})
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, ig := range sorted {
		id, err := idNode(ig.Store, ig.ID)
		if err != nil {
			return nil, err
		}
		seq.Content = append(seq.Content, mapping(
			str("store"), str(ig.Store),
			str("id"), id,
			str("name"), str(ig.Name),
			str("reason"), str(ig.Reason),
		))
	}
	return render("", seq)
}
