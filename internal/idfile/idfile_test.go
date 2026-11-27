package idfile

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func sampleGame() *Game {
	return &Game{
		Sets: map[string][]Entry{
			"ROF": {
				{
					TCGplayerProductID: 543210,
					Name:               "Rise of the Floodborn Booster Box",
					Identifiers: map[string][]string{
						"mcmId":        {"731234"},
						"cardtraderId": {"245678"},
						"csiId":        {"390123"},
					},
					Proposed: []string{"mcmId", "csiId"},
				},
				{TCGplayerProductID: 543211, Name: "true: a \"name\" # odd"},
			},
			"SV1": {
				{
					TCGplayerProductID: 100,
					Name:               "Scarlet Box",
					Identifiers:        map[string][]string{"scgId": {"7", "8"}, "miniaturemarketId": {"abc"}},
				},
			},
		},
		Ignore: []Ignored{
			{Store: "mcmId", ID: "5", Name: "Tin", Reason: "not sealed"},
			{Store: "csiId", ID: "12", Name: "Sleeves", Reason: "accessory"},
		},
	}
}

func entryEqual(a, b Entry) bool {
	if a.TCGplayerProductID != b.TCGplayerProductID || a.Name != b.Name {
		return false
	}
	if !slices.Equal(a.Proposed, b.Proposed) {
		return false
	}
	return maps.EqualFunc(a.Identifiers, b.Identifiers, slices.Equal[[]string])
}

func gamesEqual(a, b *Game) bool {
	if !maps.EqualFunc(a.Sets, b.Sets, func(x, y []Entry) bool {
		return slices.EqualFunc(x, y, entryEqual)
	}) {
		return false
	}
	return slices.Equal(a.Ignore, b.Ignore)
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
	// The sample already lists ignore entries in store order.
	want := sampleGame()
	if !gamesEqual(got, want) {
		t.Fatalf("round trip differs:\n got %+v\nwant %+v", got, want)
	}
}

const goldenROF = `# set: ROF
- tcgplayerProductId: 543210
  name: Rise of the Floodborn Booster Box
  identifiers:
    mcmId: [731234]
    cardtraderId: [245678]
    csiId: ["390123"]
  proposed: [mcmId, csiId]
`

func TestSaveIsStable(t *testing.T) {
	dir := t.TempDir()
	g := &Game{Sets: map[string][]Entry{"ROF": sampleGame().Sets["ROF"][:1]}}
	read := func() map[string]string {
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
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	first := read()
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	second := read()
	if !maps.Equal(first, second) {
		t.Fatalf("second save changed files:\n%v\n%v", first, second)
	}
	if first["ROF.yaml"] != goldenROF {
		t.Fatalf("golden mismatch:\n%q\nwant\n%q", first["ROF.yaml"], goldenROF)
	}
	if len(first) != 1 {
		t.Fatalf("unexpected files: %v", first)
	}
}

func TestSaveSorts(t *testing.T) {
	dir := t.TempDir()
	g := &Game{
		Sets: map[string][]Entry{"AA": {
			{TCGplayerProductID: 9, Name: "b", Identifiers: map[string][]string{
				"mcmId": {"100", "20", "3"}, "csiId": {"b", "a"}}},
			{TCGplayerProductID: 2, Name: "a"},
		}},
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
	b, err := os.ReadFile(filepath.Join(dir, "AA.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	want := `# set: AA
- tcgplayerProductId: 2
  name: a
- tcgplayerProductId: 9
  name: b
  identifiers:
    mcmId: [3, 20, 100]
    csiId: ["a", "b"]
`
	if string(b) != want {
		t.Fatalf("got\n%s\nwant\n%s", b, want)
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

func TestLoadRejects(t *testing.T) {
	cases := map[string]string{
		"unknown key": "# set: X\n- tcgplayerProductId: 1\n  name: a\n  bogus: 1\n",
		"no set line": "- tcgplayerProductId: 1\n  name: a\n",
		"bad mcm":     "# set: X\n- tcgplayerProductId: 1\n  name: a\n  identifiers:\n    mcmId: [abc]\n",
		"bad store":   "# set: X\n- tcgplayerProductId: 1\n  name: a\n  identifiers:\n    nope: [1]\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "BAD.yaml"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := Load(dir)
			if err == nil || !strings.Contains(err.Error(), "BAD.yaml") {
				t.Fatalf("want error naming BAD.yaml, got %v", err)
			}
		})
	}
}

func TestLoadDuplicateSetAndRename(t *testing.T) {
	dir := t.TempDir()
	body := "# set: X\n- tcgplayerProductId: 1\n  name: a\n"
	for _, n := range []string{"one.yaml", "two.yaml"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, err := Load(dir)
	if err == nil || !strings.Contains(err.Error(), "one.yaml") || !strings.Contains(err.Error(), "two.yaml") {
		t.Fatalf("want error naming both files, got %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "two.yaml")); err != nil {
		t.Fatal(err)
	}
	g, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, FileName("X"))); err != nil {
		t.Fatal("renamed file not written:", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "one.yaml")); err == nil {
		t.Fatal("old file not removed")
	}
}

func TestLoadIgnoresOtherFiles(t *testing.T) {
	dir := t.TempDir()
	for n, b := range map[string]string{".gitkeep": "", "README.md": "hi", "review.yaml": "not: a set\n"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	g, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Sets) != 0 {
		t.Fatalf("got %+v", g)
	}
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{".gitkeep", "README.md", "review.yaml"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Fatalf("%s touched: %v", n, err)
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

func TestSaveFileNameCollision(t *testing.T) {
	// FileName cannot collide, so stub it to exercise Save's guard.
	old := fileName
	fileName = func(string) string { return "same.yaml" }
	t.Cleanup(func() { fileName = old })
	g := &Game{Sets: map[string][]Entry{
		"A": {{TCGplayerProductID: 1, Name: "a"}},
		"B": {{TCGplayerProductID: 2, Name: "b"}},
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
	if err := os.WriteFile(review, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g.Sets["SV1"] = nil
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "SV1.yaml")); err == nil {
		t.Fatal("empty set file still present")
	}
	if _, err := os.Stat(filepath.Join(dir, "ROF.yaml")); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(review); err != nil || string(b) != "keep\n" {
		t.Fatalf("review.yaml changed: %q %v", b, err)
	}
}

func writeSet(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSaveRemovesCaseVariant(t *testing.T) {
	dir := t.TempDir()
	writeSet(t, dir, "rof.yaml", "# set: ROF\n- tcgplayerProductId: 1\n  name: a\n")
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
	if len(ents) != 1 {
		t.Fatalf("want one file, got %v", ents)
	}
}

func TestLoadRejectsMore(t *testing.T) {
	head := "# set: X\n- tcgplayerProductId: 1\n  name: a\n"
	cases := map[string]string{
		"empty unknown store": head + "  identifiers:\n    nope: []\n",
		"second document":     head + "---\n- tcgplayerProductId: 2\n  name: b\n",
		"zero id":             head + "  identifiers:\n    mcmId: [0]\n",
		"negative id":         head + "  identifiers:\n    mcmId: [-3]\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeSet(t, dir, "BAD.yaml", body)
			if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "BAD.yaml") {
				t.Fatalf("want error naming BAD.yaml, got %v", err)
			}
		})
	}
}

func TestNormalizeAndDedupe(t *testing.T) {
	dir := t.TempDir()
	writeSet(t, dir, "X.yaml", "# set: X\n- tcgplayerProductId: 1\n  name: a\n  identifiers:\n    mcmId: [007, 7, +9]\n    csiId: [\"a\", \"a\"]\n  proposed: [csiId, mcmId, csiId]\n")
	g, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	e := g.Sets["X"][0]
	if !slices.Equal(e.Identifiers["mcmId"], []string{"7", "9"}) || !slices.Equal(e.Identifiers["csiId"], []string{"a"}) {
		t.Fatalf("load: %v", e.Identifiers)
	}
	// Save normalizes what was built in memory too.
	g.Sets["X"] = []Entry{{TCGplayerProductID: 1, Name: "a",
		Identifiers: map[string][]string{"mcmId": {"007", "7", "12"}},
		Proposed:    []string{"csiId", "mcmId", "csiId"}}}
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "X.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	want := "# set: X\n- tcgplayerProductId: 1\n  name: a\n  identifiers:\n    mcmId: [7, 12]\n  proposed: [mcmId, csiId]\n"
	if string(b) != want {
		t.Fatalf("got\n%s\nwant\n%s", b, want)
	}
	g.Sets["X"][0].Identifiers["mcmId"] = []string{"0"}
	if err := g.Save(dir); err == nil {
		t.Fatal("want error for id 0")
	}
}

func TestLoadRejectsComments(t *testing.T) {
	cases := map[string]struct {
		file, body, line string
	}{
		"head comment":       {"BAD.yaml", "# set: X\n# note\n- tcgplayerProductId: 1\n  name: a\n", "line 2:"},
		"line comment":       {"BAD.yaml", "# set: X\n- tcgplayerProductId: 1 # note\n  name: a\n", "line 2:"},
		"inner comment":      {"BAD.yaml", "# set: X\n- tcgplayerProductId: 1\n  # note\n  name: a\n", "line 3:"},
		"foot comment":       {"BAD.yaml", "# set: X\n- tcgplayerProductId: 1\n  name: a\n\n# note\n", "line 5:"},
		"after blank header": {"BAD.yaml", "# set: X\n\n# note\n- tcgplayerProductId: 1\n  name: a\n", "line 3:"},
		"only a comment":     {"BAD.yaml", "# set: X\n# note\n", "line 2:"},
		"header comment":     {"BAD.yaml", "# set: X # note\n- tcgplayerProductId: 1\n  name: a\n", "line 1:"},
		"ignore comment":     {"ignore.yaml", "- store: csiId\n  id: \"a\" # note\n  name: n\n  reason: r\n", "line 2:"},
		"ignore only":        {"ignore.yaml", "\n# nothing ignored yet\n", "line 2:"},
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
	writeSet(t, dir, "X.yaml", "# set: X\n- tcgplayerProductId: 1\n  name: \"a # b\"\n- tcgplayerProductId: 2\n  name: |-\n    # not a comment\n")
	writeSet(t, dir, "ignore.yaml", "- store: csiId\n  id: \"#1\"\n  name: 'n # m'\n  reason: r\n")
	g, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := g.Sets["X"]; len(got) != 2 || got[0].Name != "a # b" || got[1].Name != "# not a comment" {
		t.Fatalf("names: %+v", got)
	}
	if len(g.Ignore) != 1 || g.Ignore[0].ID != "#1" || g.Ignore[0].Name != "n # m" {
		t.Fatalf("ignore: %+v", g.Ignore)
	}
}

func TestLoadRejectsPaddedIDs(t *testing.T) {
	head := "# set: X\n- tcgplayerProductId: 1\n  name: a\n  identifiers:\n"
	cases := map[string]struct{ file, body string }{
		"leading space":  {"BAD.yaml", head + "    csiId: [\" 390123\"]\n"},
		"trailing space": {"BAD.yaml", head + "    scgId: [\"390123 \", \"390123\"]\n"},
		"empty":          {"BAD.yaml", head + "    miniaturemarketId: [\"\"]\n"},
		"blank":          {"BAD.yaml", head + "    csiId: [\" \"]\n"},
		"tab":            {"BAD.yaml", head + "    csiId: [\"a\t\"]\n"},
		"ignore padded":  {"ignore.yaml", "- store: csiId\n  id: \"a \"\n  name: n\n  reason: r\n"},
		"ignore empty":   {"ignore.yaml", "- store: scgId\n  id: \"\"\n  name: n\n  reason: r\n"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeSet(t, dir, tc.file, tc.body)
			if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), tc.file) {
				t.Fatalf("want error naming %s, got %v", tc.file, err)
			}
		})
	}
	g := &Game{Sets: map[string][]Entry{"X": {{TCGplayerProductID: 1, Name: "a", Identifiers: map[string][]string{"csiId": {"7 "}}}}}}
	if err := g.Save(t.TempDir()); err == nil {
		t.Fatal("Save wrote a padded id")
	}
}

func TestLoadRejectsYml(t *testing.T) {
	for _, name := range []string{"X.yml", "X.YML", "X.YAML"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeSet(t, dir, name, "# set: X\n- tcgplayerProductId: 1\n  name: a\n")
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

func TestSaveRefusesUnreadableSetCode(t *testing.T) {
	for _, code := range []string{"ST #2", "ST\t#2", " ST", "ST ", "S\nT", "S\rT"} {
		t.Run(code, func(t *testing.T) {
			dir := t.TempDir()
			g := &Game{Sets: map[string][]Entry{
				"AAA": {{TCGplayerProductID: 1, Name: "a"}},
				code:  {{TCGplayerProductID: 2, Name: "b"}},
			}}
			err := g.Save(dir)
			if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%q", code)) || !strings.Contains(err.Error(), "header") {
				t.Fatalf("want error naming %q and the header, got %v", code, err)
			}
			if ents, _ := os.ReadDir(dir); len(ents) != 0 {
				t.Fatalf("files written: %v", ents)
			}
		})
	}
}
