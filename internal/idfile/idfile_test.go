package idfile

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// hostile are names YAML would read as something else unless quoted.
var hostile = []string{
	"true",
	"123",
	"- dash",
	"[flow]",
	"a: b",
	"a # b",
	"#lead",
	" padded ",
	"Booster \"Box\" 'quoted'",
	"null",
	"~",
	"Pokémon & Co.",
}

func sampleGame() *Game {
	g := &Game{
		Sets: map[string]map[string]Product{
			"ROF": {
				"Rise of the Floodborn Booster Box": {
					Identifiers: map[string]string{
						"tcgplayerProductId": "543210",
						"mcmId":              "731234",
						"cardtraderId":       "245678",
						"csiId":              "390123",
						"scgId":              "s-1",
						"miniaturemarketId":  "MM 1",
					},
					Proposed: []string{"mcmId", "csiId"},
				},
				"Rise of the Floodborn Booster Box (Japanese)": {
					Identifiers: map[string]string{"mcmId": "799999"},
				},
			},
			"1": {
				"Plain": {Identifiers: map[string]string{"tcgplayerProductId": "100"}},
			},
		},
		Ignore: []Ignored{
			{Store: "mcmId", ID: "5", Name: "Tin", Reason: "not sealed"},
			{Store: "csiId", ID: "12", Name: "Sleeves", Reason: "accessory"},
		},
		Review: []Review{
			{Store: "cardtraderId", ID: "44", Name: "Starter Deck", Reason: "two candidates"},
			{Store: "scgId", ID: "x-1", Name: "Gift Box", Reason: "taken back", Hold: true},
		},
	}
	for i, n := range hostile {
		g.Sets["1"][n] = Product{Identifiers: map[string]string{"tcgplayerProductId": strings.Repeat("9", i+1)}}
	}
	return g
}

func productEqual(a, b Product) bool {
	return slices.Equal(a.Proposed, b.Proposed) && maps.Equal(a.Identifiers, b.Identifiers)
}

func gamesEqual(a, b *Game) bool {
	if !maps.EqualFunc(a.Sets, b.Sets, func(x, y map[string]Product) bool {
		return maps.EqualFunc(x, y, productEqual)
	}) {
		return false
	}
	return slices.Equal(a.Ignore, b.Ignore) && slices.Equal(a.Review, b.Review)
}

// readDir maps every file of dir to its bytes.
func readDir(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = string(b)
	}
	return out
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	g := sampleGame()
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !gamesEqual(got, sampleGame()) {
		t.Fatalf("round trip differs:\n got %+v\nwant %+v", got, sampleGame())
	}
	first := readDir(t, dir)
	if err := got.Save(dir); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(first, readDir(t, dir)) {
		t.Fatal("load and save changed the files")
	}
	if !strings.HasPrefix(first[FileName("1")], "code: \"1\"\n") {
		t.Fatalf("a numeric set code is not quoted:\n%s", first[FileName("1")])
	}
}

const goldenROF = `code: ROF
products:
  Rise of the Floodborn Booster Box:
    identifiers:
      tcgplayerProductId: "543210"
      mcmId: "731234"
      csiId: "390123"
    proposed: [mcmId, csiId]
  Rise of the Floodborn Booster Box (Japanese):
    identifiers:
      mcmId: "799999"
`

func TestSaveIsStable(t *testing.T) {
	dir := t.TempDir()
	g := &Game{Sets: map[string]map[string]Product{"ROF": {
		"Rise of the Floodborn Booster Box (Japanese)": {Identifiers: map[string]string{"mcmId": "799999"}},
		"Rise of the Floodborn Booster Box": {
			Identifiers: map[string]string{"csiId": "390123", "tcgplayerProductId": "543210", "mcmId": "731234"},
			Proposed:    []string{"csiId", "mcmId"},
		},
	}}}
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	first := readDir(t, dir)
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(first, readDir(t, dir)) {
		t.Fatal("second save changed files")
	}
	if first["ROF.yaml"] != goldenROF {
		t.Fatalf("golden mismatch:\n%s\nwant\n%s", first["ROF.yaml"], goldenROF)
	}
	if len(first) != 1 {
		t.Fatalf("unexpected files: %v", first)
	}
}

func TestSaveSortsNames(t *testing.T) {
	dir := t.TempDir()
	g := &Game{Sets: map[string]map[string]Product{"AA": {
		"b":  {Identifiers: map[string]string{"tcgplayerProductId": "2"}},
		"B":  {Identifiers: map[string]string{"tcgplayerProductId": "3"}},
		"a":  {Identifiers: map[string]string{"tcgplayerProductId": "1"}},
		"a2": {Identifiers: map[string]string{"scgId": "x"}},
	}}}
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "AA.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	want := `code: AA
products:
  B:
    identifiers:
      tcgplayerProductId: "3"
  a:
    identifiers:
      tcgplayerProductId: "1"
  a2:
    identifiers:
      scgId: "x"
  b:
    identifiers:
      tcgplayerProductId: "2"
`
	if string(b) != want {
		t.Fatalf("got\n%s\nwant\n%s", b, want)
	}
}

func TestSaveSortsLists(t *testing.T) {
	dir := t.TempDir()
	g := &Game{
		Sets: map[string]map[string]Product{"AA": {"a": {Identifiers: map[string]string{"tcgplayerProductId": "1"}}}},
		Ignore: []Ignored{
			{Store: "csiId", ID: "b", Name: "n", Reason: "r"},
			{Store: "mcmId", ID: "10", Name: "n", Reason: "r"},
			{Store: "mcmId", ID: "9", Name: "n", Reason: "r"},
			{Store: "csiId", ID: "a", Name: "n", Reason: "r"},
		},
	}
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	wantIgnore := []Ignored{
		{Store: "mcmId", ID: "9", Name: "n", Reason: "r"},
		{Store: "mcmId", ID: "10", Name: "n", Reason: "r"},
		{Store: "csiId", ID: "a", Name: "n", Reason: "r"},
		{Store: "csiId", ID: "b", Name: "n", Reason: "r"},
	}
	if !slices.Equal(got.Ignore, wantIgnore) {
		t.Fatalf("ignore order: %+v", got.Ignore)
	}
}

func TestLoadMissingDir(t *testing.T) {
	g, err := Load(filepath.Join(t.TempDir(), "nope"))
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Sets) != 0 || len(g.Ignore) != 0 {
		t.Fatalf("want empty game, got %+v", g)
	}
}

func writeSet(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadRejects(t *testing.T) {
	head := "code: X\nproducts:\n  a:\n"
	cases := map[string]struct{ file, body string }{
		"unknown key":          {"X.yaml", head + "    bogus: 1\n"},
		"unknown top key":      {"X.yaml", "code: X\nset: X\nproducts: {}\n"},
		"no code":              {"X.yaml", "products:\n  a:\n    identifiers:\n      mcmId: \"1\"\n"},
		"empty code":           {"X~.yaml", "code: \"\"\nproducts: {}\n"},
		"names disagree":       {"Y.yaml", head + "    identifiers:\n      mcmId: \"1\"\n"},
		"duplicate name":       {"X.yaml", head + "    identifiers:\n      mcmId: \"1\"\n  a:\n    identifiers:\n      mcmId: \"2\"\n"},
		"unknown id name":      {"X.yaml", head + "    identifiers:\n      nope: \"1\"\n"},
		"tcgplayer proposed":   {"X.yaml", head + "    identifiers:\n      tcgplayerProductId: \"1\"\n    proposed: [tcgplayerProductId]\n"},
		"unknown proposed":     {"X.yaml", head + "    identifiers:\n      mcmId: \"1\"\n    proposed: [nope]\n"},
		"list for id":          {"X.yaml", head + "    identifiers:\n      mcmId: [\"1\"]\n"},
		"list for name":        {"X.yaml", "code: X\nproducts:\n  - a\n"},
		"list for code":        {"X.yaml", "code: [X]\nproducts: {}\n"},
		"string for proposed":  {"X.yaml", head + "    identifiers:\n      mcmId: \"1\"\n    proposed: mcmId\n"},
		"bad mcm":              {"X.yaml", head + "    identifiers:\n      mcmId: \"abc\"\n"},
		"bad tcgplayer":        {"X.yaml", head + "    identifiers:\n      tcgplayerProductId: \"x1\"\n"},
		"zero tcgplayer":       {"X.yaml", head + "    identifiers:\n      tcgplayerProductId: \"0\"\n"},
		"zero id":              {"X.yaml", head + "    identifiers:\n      mcmId: \"0\"\n"},
		"negative id":          {"X.yaml", head + "    identifiers:\n      cardtraderId: \"-3\"\n"},
		"leading space":        {"X.yaml", head + "    identifiers:\n      csiId: \" 390123\"\n"},
		"trailing space":       {"X.yaml", head + "    identifiers:\n      scgId: \"390123 \"\n"},
		"empty":                {"X.yaml", head + "    identifiers:\n      miniaturemarketId: \"\"\n"},
		"tab":                  {"X.yaml", head + "    identifiers:\n      csiId: \"a\t\"\n"},
		"empty name":           {"X.yaml", "code: X\nproducts:\n  \"\":\n    identifiers:\n      mcmId: \"1\"\n"},
		"null name":            {"X.yaml", "code: X\nproducts:\n  null:\n    identifiers:\n      mcmId: \"1\"\n"},
		"null id name":         {"X.yaml", head + "    identifiers:\n      mcmId: \"1\"\n      ~: \"2\"\n"},
		"second document":      {"X.yaml", head + "    identifiers:\n      mcmId: \"1\"\n---\ncode: X\n"},
		"old list format":      {"X.yaml", "- tcgplayerProductId: 1\n  name: a\n"},
		"ignore padded":        {"ignore.yaml", "- store: csiId\n  id: \"a \"\n  name: n\n  reason: r\n"},
		"ignore empty":         {"ignore.yaml", "- store: scgId\n  id: \"\"\n  name: n\n  reason: r\n"},
		"ignore tcgplayer row": {"ignore.yaml", "- store: tcgplayerProductId\n  id: \"5\"\n  name: n\n  reason: r\n"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeSet(t, dir, tc.file, tc.body)
			_, err := Load(dir)
			if err == nil || !strings.Contains(err.Error(), tc.file) {
				t.Fatalf("want error naming %s, got %v", tc.file, err)
			}
		})
	}
}

func TestLoadNamesDisagreeSaysWhy(t *testing.T) {
	dir := t.TempDir()
	writeSet(t, dir, "one.yaml", "code: X\nproducts:\n  a:\n    identifiers:\n      mcmId: \"1\"\n")
	_, err := Load(dir)
	if err == nil || !strings.Contains(err.Error(), "X.yaml") || !strings.Contains(err.Error(), `"X"`) {
		t.Fatalf("want error naming the code and the file it belongs in, got %v", err)
	}
}

func TestLoadDuplicateSet(t *testing.T) {
	dir := t.TempDir()
	body := "code: X\nproducts:\n  a:\n    identifiers:\n      mcmId: \"1\"\n"
	writeSet(t, dir, "X.yaml", body)
	writeSet(t, dir, "x.yaml", body)
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) < 2 {
		t.Skip("case-insensitive disk: the two names are one file")
	}
	_, err = Load(dir)
	if err == nil || !strings.Contains(err.Error(), "X.yaml") || !strings.Contains(err.Error(), "x.yaml") {
		t.Fatalf("want error naming both files, got %v", err)
	}
}

func TestLoadNormalizes(t *testing.T) {
	dir := t.TempDir()
	writeSet(t, dir, "X.yaml", "code: X\nproducts:\n  a:\n    identifiers:\n      tcgplayerProductId: 0042\n      mcmId: \"007\"\n      cardtraderId: +9\n      csiId: 12\n    proposed: [csiId, mcmId, csiId]\n")
	g, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	p := g.Sets["X"]["a"]
	want := map[string]string{"tcgplayerProductId": "42", "mcmId": "7", "cardtraderId": "9", "csiId": "12"}
	if !maps.Equal(p.Identifiers, want) {
		t.Fatalf("load: %v", p.Identifiers)
	}
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "X.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	wantFile := "code: X\nproducts:\n  a:\n    identifiers:\n      tcgplayerProductId: \"42\"\n      mcmId: \"7\"\n      cardtraderId: \"9\"\n      csiId: \"12\"\n    proposed: [mcmId, csiId]\n"
	if string(b) != wantFile {
		t.Fatalf("got\n%s\nwant\n%s", b, wantFile)
	}
}

func TestSaveRefusesWhatItCannotWrite(t *testing.T) {
	cases := map[string]Product{
		"zero id":          {Identifiers: map[string]string{"mcmId": "0"}},
		"padded id":        {Identifiers: map[string]string{"csiId": "7 "}},
		"empty id":         {Identifiers: map[string]string{"scgId": ""}},
		"bad tcgplayer":    {Identifiers: map[string]string{"tcgplayerProductId": "x"}},
		"unknown id name":  {Identifiers: map[string]string{"bogusId": "1"}},
		"unknown proposed": {Identifiers: map[string]string{"mcmId": "1"}, Proposed: []string{"bogusId"}},
		"tcgplayer proposed": {Identifiers: map[string]string{"tcgplayerProductId": "1"},
			Proposed: []string{"tcgplayerProductId"}},
	}
	for name, p := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			g := &Game{Sets: map[string]map[string]Product{"X": {"a": p}}}
			if err := g.Save(dir); err == nil {
				t.Fatal("Save wrote it")
			}
			ents, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(ents) != 0 {
				t.Fatalf("files written: %v", ents)
			}
		})
	}
	g := &Game{Sets: map[string]map[string]Product{"X": {"": {Identifiers: map[string]string{"mcmId": "1"}}}}}
	if err := g.Save(t.TempDir()); err == nil {
		t.Fatal("Save wrote an empty name")
	}
	g = &Game{Sets: map[string]map[string]Product{"": {"a": {Identifiers: map[string]string{"mcmId": "1"}}}}}
	if err := g.Save(t.TempDir()); err == nil {
		t.Fatal("Save wrote an empty set code")
	}
}

func TestLoadIgnoresOtherFiles(t *testing.T) {
	dir := t.TempDir()
	review := "- store: csiId\n  id: \"a\"\n  name: n\n  reason: r\n"
	for n, b := range map[string]string{".gitkeep": "", "README.md": "hi", "review.yaml": review} {
		writeSet(t, dir, n, b)
	}
	g, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Sets) != 0 {
		t.Fatalf("got %+v", g)
	}
	if !slices.Equal(g.Review, []Review{{Store: "csiId", ID: "a", Name: "n", Reason: "r"}}) {
		t.Fatalf("review: %+v", g.Review)
	}
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	for n, want := range map[string]string{".gitkeep": "", "README.md": "hi", "review.yaml": review} {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil || string(b) != want {
			t.Fatalf("%s changed: %q %v", n, b, err)
		}
	}
}

func TestFileName(t *testing.T) {
	if got := FileName("SV1"); got != "SV1.yaml" {
		t.Fatalf("SV1 -> %q", got)
	}
	codes := []string{"SV1", "A/B", "A:B", "A\\B", "CON", "con", "Con", "NUL", "com1", "LPT9", "AUX.", "x ", "ignore", "IGNORE", "review", "a", "A", ".", "~", ""}
	seen := map[string]string{}
	for _, c := range codes {
		n := FileName(c)
		if n != FileName(c) {
			t.Fatalf("%q not stable", c)
		}
		if strings.ContainsAny(n, "/\\:*?\"<>|") {
			t.Fatalf("%q -> %q has unsafe char", c, n)
		}
		base, ok := strings.CutSuffix(n, ".yaml")
		if !ok || base == "" {
			t.Fatalf("%q -> %q lacks .yaml base", c, n)
		}
		if strings.HasSuffix(base, ".") || strings.HasSuffix(base, " ") {
			t.Fatalf("%q -> %q trailing dot or space", c, n)
		}
		switch strings.ToUpper(base) {
		case "CON", "PRN", "AUX", "NUL", "IGNORE", "REVIEW",
			"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
			"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
			t.Fatalf("%q -> %q is reserved", c, n)
		}
		key := strings.ToLower(n)
		if prev, dup := seen[key]; dup {
			t.Fatalf("%q and %q share %q", prev, c, n)
		}
		seen[key] = c
	}
}

func TestSaveLoadOddSetCodes(t *testing.T) {
	dir := t.TempDir()
	g := &Game{Sets: map[string]map[string]Product{}}
	for i, code := range []string{"ST #2", " ST", "A/B", "1", "true", "con"} {
		g.Sets[code] = map[string]Product{"a": {Identifiers: map[string]string{"tcgplayerProductId": strings.Repeat("1", i+1)}}}
	}
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !gamesEqual(got, g) {
		t.Fatalf("got %+v\nwant %+v", got.Sets, g.Sets)
	}
}

func TestSaveFileNameCollision(t *testing.T) {
	// FileName cannot collide, so stub it to exercise Save's guard.
	old := fileName
	fileName = func(string) string { return "same.yaml" }
	t.Cleanup(func() { fileName = old })
	g := &Game{Sets: map[string]map[string]Product{
		"A": {"a": {Identifiers: map[string]string{"tcgplayerProductId": "1"}}},
		"B": {"b": {Identifiers: map[string]string{"tcgplayerProductId": "2"}}},
	}}
	err := g.Save(t.TempDir())
	if err == nil || !strings.Contains(err.Error(), `"A"`) || !strings.Contains(err.Error(), `"B"`) {
		t.Fatalf("want collision error naming both, got %v", err)
	}
}

func TestSaveDropsEmptySet(t *testing.T) {
	dir := t.TempDir()
	g := sampleGame()
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	review := filepath.Join(dir, "review.yaml")
	before, err := os.ReadFile(review)
	if err != nil {
		t.Fatal(err)
	}
	g.Sets["1"] = nil
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, FileName("1"))); err == nil {
		t.Fatal("empty set file still present")
	}
	if _, err := os.Stat(filepath.Join(dir, "ROF.yaml")); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(review)
	if err != nil || string(after) != string(before) {
		t.Fatalf("review.yaml changed: %q %v", after, err)
	}
}

func TestSaveRemovesCaseVariant(t *testing.T) {
	dir := t.TempDir()
	writeSet(t, dir, "rof.yaml", "code: ROF\nproducts:\n  a:\n    identifiers:\n      tcgplayerProductId: \"1\"\n")
	g, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	g, err = Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Sets["ROF"]) != 1 {
		t.Fatalf("got %+v", g.Sets)
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 1 || ents[0].Name() != "ROF.yaml" {
		t.Fatalf("want ROF.yaml alone, got %v", ents)
	}
}

func TestSaveKeepsForeignYAML(t *testing.T) {
	dir := t.TempDir()
	g := sampleGame()
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	// A set file Save no longer writes is removed; one that is not ours
	// would fail Load, so Save never meets it, but it must not delete it.
	if err := removeStale(dir, []string{"ROF.yaml"}); err != nil {
		t.Fatal(err)
	}
	writeSet(t, dir, "notes.yaml", "a: b\n")
	if err := removeStale(dir, []string{"ROF.yaml"}); err != nil {
		t.Fatal(err)
	}
	files := readDir(t, dir)
	if _, ok := files[FileName("1")]; ok {
		t.Fatal("stale set file kept")
	}
	if files["notes.yaml"] != "a: b\n" {
		t.Fatalf("foreign file removed: %v", files)
	}
}

func TestLoadRejectsComments(t *testing.T) {
	body := "code: X\nproducts:\n  a:\n    identifiers:\n      mcmId: \"1\"\n"
	cases := map[string]struct {
		file, body, line string
	}{
		"head comment":   {"X.yaml", "# set: X\n" + body, "line 1:"},
		"line comment":   {"X.yaml", "code: X # note\nproducts:\n  a:\n    identifiers:\n      mcmId: \"1\"\n", "line 1:"},
		"inner comment":  {"X.yaml", "code: X\nproducts:\n  # note\n  a:\n    identifiers:\n      mcmId: \"1\"\n", "line 3:"},
		"foot comment":   {"X.yaml", body + "\n# note\n", "line 7:"},
		"only a comment": {"X.yaml", "# note\n", "line 1:"},
		"ignore comment": {"ignore.yaml", "- store: csiId\n  id: \"a\" # note\n  name: n\n  reason: r\n", "line 2:"},
		"ignore only":    {"ignore.yaml", "\n# nothing ignored yet\n", "line 2:"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeSet(t, dir, tc.file, tc.body)
			_, err := Load(dir)
			if err == nil {
				t.Fatal("want an error, got none")
			}
			for _, w := range []string{tc.file, tc.line, "comment", "reason"} {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q lacks %q", err, w)
				}
			}
		})
	}
}

func TestLoadKeepsHashInValues(t *testing.T) {
	dir := t.TempDir()
	writeSet(t, dir, "X.yaml", "code: X\nproducts:\n  \"a # b\":\n    identifiers:\n      scgId: \"#1\"\n")
	writeSet(t, dir, "ignore.yaml", "- store: csiId\n  id: \"#1\"\n  name: 'n # m'\n  reason: r\n")
	g, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := g.Sets["X"]["a # b"]; !ok || p.Identifiers["scgId"] != "#1" {
		t.Fatalf("set: %+v", g.Sets)
	}
	if len(g.Ignore) != 1 || g.Ignore[0].ID != "#1" || g.Ignore[0].Name != "n # m" {
		t.Fatalf("ignore: %+v", g.Ignore)
	}
}

func TestLoadRejectsYml(t *testing.T) {
	for _, name := range []string{"X.yml", "X.YML", "X.YAML"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeSet(t, dir, name, "code: X\nproducts: {}\n")
			_, err := Load(dir)
			if err == nil || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), ".yaml") {
				t.Fatalf("want error naming %s and .yaml, got %v", name, err)
			}
		})
	}
}

func TestSaveRemovesEmptyIgnore(t *testing.T) {
	dir := t.TempDir()
	g := sampleGame()
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ignore.yaml")); err != nil {
		t.Fatal(err)
	}
	g.Ignore = nil
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ignore.yaml")); !os.IsNotExist(err) {
		t.Fatalf("ignore.yaml still present: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ROF.yaml")); err != nil {
		t.Fatal(err)
	}
}

func TestFind(t *testing.T) {
	g := sampleGame()
	for _, c := range []struct {
		idName, id, set, name string
		ok                    bool
	}{
		{"tcgplayerProductId", "543210", "ROF", "Rise of the Floodborn Booster Box", true},
		{"mcmId", "799999", "ROF", "Rise of the Floodborn Booster Box (Japanese)", true},
		{"tcgplayerProductId", "100", "1", "Plain", true},
		{"miniaturemarketId", "MM 1", "ROF", "Rise of the Floodborn Booster Box", true},
		{"mcmId", "543210", "", "", false},
		{"csiId", "nope", "", "", false},
		{"bogusId", "1", "", "", false},
	} {
		set, name, ok := g.Find(c.idName, c.id)
		if set != c.set || name != c.name || ok != c.ok {
			t.Errorf("Find(%s, %s) = %q %q %v, want %q %q %v", c.idName, c.id, set, name, ok, c.set, c.name, c.ok)
		}
	}
}

func TestFindIsStableOnDuplicates(t *testing.T) {
	g := &Game{Sets: map[string]map[string]Product{
		"B": {"x": {Identifiers: map[string]string{"mcmId": "1"}}},
		"A": {"z": {Identifiers: map[string]string{"mcmId": "1"}}, "y": {Identifiers: map[string]string{"mcmId": "1"}}},
	}}
	for range 20 {
		set, name, ok := g.Find("mcmId", "1")
		if set != "A" || name != "y" || !ok {
			t.Fatalf("Find = %q %q %v, want the first by set then name", set, name, ok)
		}
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Rise of the Floodborn Booster Box":     "rise-of-the-floodborn-booster-box",
		"  Booster -- Box (Japanese)!  ":        "booster-box-japanese",
		"Pokémon":                               "pok-mon",
		"Box \"Special\" 'Edition'":             "box-special-edition",
		"2024":                                  "2024",
		"***":                                   "",
		"":                                      "",
		"ABC123def":                             "abc123def",
		"a_b":                                   "a-b",
		"Booster Box [543210]":                  "booster-box-543210",
		"Trainer\u2019s Toolkit":                "trainer-s-toolkit",
		"-lead":                                 "lead",
		"Rise of the Floodborn - Booster Box  ": "rise-of-the-floodborn-booster-box",
	} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIDNames(t *testing.T) {
	want := []string{"tcgplayerProductId", "mcmId", "cardtraderId", "csiId", "scgId", "miniaturemarketId", "gamenerdzId"}
	if !slices.Equal(IDNames, want) {
		t.Fatalf("IDNames = %v", IDNames)
	}
}

func TestNormIdentifier(t *testing.T) {
	for _, c := range []struct {
		name, id, want string
		ok             bool
	}{
		{"tcgplayerProductId", "0042", "42", true},
		{"tcgplayerProductId", "0", "", false},
		{"tcgplayerProductId", "a", "", false},
		{"mcmId", "+7", "7", true},
		{"csiId", "007", "007", true},
		{"csiId", " a", "", false},
		{"bogusId", "1", "", false},
	} {
		got, err := NormIdentifier("", c.name, c.id)
		if got != c.want || (err == nil) != c.ok {
			t.Errorf("NormIdentifier(%s, %q) = %q, %v", c.name, c.id, got, err)
		}
	}
	if _, err := NormID("", "tcgplayerProductId", "1"); err == nil {
		t.Error("NormID took tcgplayerProductId as a store")
	}
}

const goldenReview = `- store: mcmId
  id: "9"
  name: Tin
  reason: no product matches
- store: mcmId
  id: "10"
  name: a
  reason: two candidates
  hold: true
- store: mcmId
  id: "10"
  name: b
  reason: two candidates
- store: csiId
  id: "a"
  name: Box
  reason: not sealed
- store: miniaturemarketId
  id: "10"
  name: Deck
  reason: r
- store: miniaturemarketId
  id: "9"
  name: Deck
  reason: r
`

func TestSaveReviewSortsAndIsStable(t *testing.T) {
	dir := t.TempDir()
	g := &Game{Review: []Review{
		{Store: "miniaturemarketId", ID: "9", Name: "Deck", Reason: "r"},
		{Store: "csiId", ID: "a", Name: "Box", Reason: "not sealed"},
		{Store: "mcmId", ID: "10", Name: "b", Reason: "two candidates"},
		{Store: "miniaturemarketId", ID: "10", Name: "Deck", Reason: "r"},
		{Store: "mcmId", ID: "010", Name: "a", Reason: "two candidates", Hold: true},
		{Store: "mcmId", ID: "9", Name: "Tin", Reason: "no product matches"},
	}}
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "review.yaml")
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != goldenReview {
		t.Fatalf("got\n%s\nwant\n%s", first, goldenReview)
	}
	loaded, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Review[1].ID != "10" || !loaded.Review[1].Hold || loaded.Review[2].Hold {
		t.Fatalf("review: %+v", loaded.Review)
	}
	if err := loaded.Save(dir); err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(second) != string(first) {
		t.Fatalf("load and save changed review.yaml:\n%s", second)
	}
}

func TestCompareReview(t *testing.T) {
	want := []Review{
		{Store: "mcmId", ID: "9", Name: "b"},
		{Store: "mcmId", ID: "10", Name: "a"},
		{Store: "mcmId", ID: "10", Name: "b"},
		{Store: "csiId", ID: "10", Name: "a"},
		{Store: "csiId", ID: "9", Name: "a"},
		{Store: "miniaturemarketId", ID: "1", Name: "a"},
	}
	got := slices.Clone(want)
	slices.Reverse(got)
	slices.SortStableFunc(got, CompareReview)
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestSaveRemovesEmptyReview(t *testing.T) {
	dir := t.TempDir()
	g := sampleGame()
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "review.yaml")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	g.Review = nil
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("review.yaml still present: %v", err)
	}
	// Saving again with the file already gone is not an error.
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ignore.yaml")); err != nil {
		t.Fatal(err)
	}
}

func TestLoadRejectsBadReview(t *testing.T) {
	cases := map[string]string{
		"comment":       "- store: csiId\n  id: \"a\" # note\n  name: n\n  reason: r\n",
		"only comment":  "\n# nothing to review\n",
		"unknown store": "- store: bogusId\n  id: \"a\"\n  name: n\n  reason: r\n",
		"tcgplayer":     "- store: tcgplayerProductId\n  id: \"5\"\n  name: n\n  reason: r\n",
		"unknown key":   "- store: csiId\n  id: \"a\"\n  name: n\n  reason: r\n  bogus: 1\n",
		"padded":        "- store: csiId\n  id: \"a \"\n  name: n\n  reason: r\n",
		"empty":         "- store: scgId\n  id: \"\"\n  name: n\n  reason: r\n",
		"zero":          "- store: mcmId\n  id: 0\n  name: n\n  reason: r\n",
		"not a number":  "- store: cardtraderId\n  id: abc\n  name: n\n  reason: r\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeSet(t, dir, "review.yaml", body)
			_, err := Load(dir)
			if err == nil || !strings.Contains(err.Error(), "review.yaml") {
				t.Fatalf("want error naming review.yaml, got %v", err)
			}
		})
	}
}

func TestLoadRejectsHoldInIgnore(t *testing.T) {
	dir := t.TempDir()
	writeSet(t, dir, "ignore.yaml", "- store: csiId\n  id: \"a\"\n  name: n\n  reason: r\n  hold: true\n")
	_, err := Load(dir)
	if err == nil || !strings.Contains(err.Error(), "ignore.yaml") {
		t.Fatalf("want error naming ignore.yaml, got %v", err)
	}
}

func TestLoadNormalizesReviewID(t *testing.T) {
	dir := t.TempDir()
	writeSet(t, dir, "review.yaml", "- store: mcmId\n  id: 007\n  name: n\n  reason: r\n")
	g, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Review) != 1 || g.Review[0].ID != "7" {
		t.Fatalf("review: %+v", g.Review)
	}
	g.Review[0].ID = "-1"
	if err := g.Save(dir); err == nil {
		t.Fatal("Save wrote a negative id")
	}
}

func TestSaveQuotesIgnoredIDs(t *testing.T) {
	dir := t.TempDir()
	g := &Game{Ignore: []Ignored{{Store: "cardtraderId", ID: "12", Name: "Sleeves", Reason: "accessory"}}}
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "ignore.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	want := "- store: cardtraderId\n  id: \"12\"\n  name: Sleeves\n  reason: accessory\n"
	if string(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestCleanText(t *testing.T) {
	for in, want := range map[string]string{
		"Booster Box":                "Booster Box",
		"Caf\xe9 Box":                "Caf� Box",
		"evil\x1b[2Jname\rX":         "evil[2JnameX",
		"line\nbreak\ttab\x7f\u0085": "linebreaktab",
		"Pokémon “Box”":              "Pokémon “Box”",
	} {
		got := CleanText(in)
		if got != want {
			t.Errorf("CleanText(%q) = %q, want %q", in, got, want)
		}
		if !IsCleanText(got) {
			t.Errorf("IsCleanText(%q) = false", got)
		}
	}
	for _, s := range []string{"Caf\xe9", "a\x00b", "a\nb", "a\u009bb"} {
		if IsCleanText(s) {
			t.Errorf("IsCleanText(%q) = true", s)
		}
	}
}

func TestRefString(t *testing.T) {
	got := Ref{SetCode: "S\"1", Name: "Box\x1b"}.String()
	if want := `"Box\x1b" (set "S\"1")`; got != want {
		t.Errorf("String() = %s, want %s", got, want)
	}
	if got := QuoteAll([]string{"a", `b"c`}); got != `"a", "b\"c"` {
		t.Errorf("QuoteAll = %s", got)
	}
}

func TestMagicSetFileRoundTrips(t *testing.T) {
	dir := filepath.Join(t.TempDir(), Magic)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSet(t, dir, "DSK.yaml", `code: DSK
products:
  Duskmourn Booster Box:
    identifiers:
      miniaturemarketId: "0190f59c6a527129ae699ea1102c503c"
      scgId: SGL-MTG-DSK-1
      csiId: "390123"
      cardtraderId: "5"
      mcmId: "4"
      hareruyaId: "3"
      abuId: "2"
      cardKingdomId: "1"
      tcgplayerProductId: "9"
`)
	g, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if g.Name != Magic {
		t.Fatalf("Name = %q", g.Name)
	}
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "DSK.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	want := `code: DSK
products:
  Duskmourn Booster Box:
    identifiers:
      tcgplayerProductId: "9"
      cardKingdomId: "1"
      abuId: "2"
      hareruyaId: "3"
      mcmId: "4"
      cardtraderId: "5"
      csiId: "390123"
      scgId: "SGL-MTG-DSK-1"
      miniaturemarketId: "0190f59c6a527129ae699ea1102c503c"
`
	if got := strings.ReplaceAll(string(b), "\r\n", "\n"); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestMagicNumericIDs(t *testing.T) {
	load := func(line string) error {
		dir := filepath.Join(t.TempDir(), Magic)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeSet(t, dir, "DSK.yaml", "code: DSK\nproducts:\n  a:\n    identifiers:\n      "+line+"\n")
		_, err := Load(dir)
		return err
	}
	for _, line := range []string{`cardKingdomId: "12a"`, `abuId: "0"`, `hareruyaId: "x"`} {
		if load(line) == nil {
			t.Errorf("%s loaded", line)
		}
	}
	for _, line := range []string{`miniaturemarketId: "0190f59c6a527129ae699ea1102c503c"`, `csiId: "007"`, `cardKingdomId: "12"`} {
		if err := load(line); err != nil {
			t.Errorf("%s: %v", line, err)
		}
	}
}

func TestOtherGamesRefuseMagicNames(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "lorcana")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSet(t, dir, "X.yaml", "code: X\nproducts:\n  a:\n    identifiers:\n      cardKingdomId: \"1\"\n")
	if _, err := Load(dir); err == nil {
		t.Fatal("lorcana took cardKingdomId")
	}
}

func TestStoresFor(t *testing.T) {
	if !slices.Equal(StoresFor("lorcana"), Stores) || !slices.Equal(IDNamesFor("lorcana"), IDNames) {
		t.Error("another game's names changed")
	}
	want := []string{"tcgplayerProductId", "cardKingdomId", "abuId", "hareruyaId", "mcmId", "cardtraderId", "csiId", "scgId", "miniaturemarketId", "gamenerdzId"}
	if !slices.Equal(IDNamesFor(Magic), want) || !slices.Equal(StoresFor(Magic), want[1:]) {
		t.Errorf("magic names = %v", IDNamesFor(Magic))
	}
}
