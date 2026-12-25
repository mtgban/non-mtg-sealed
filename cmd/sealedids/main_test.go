package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/mtgban/non-mtg-sealed/internal/datastore"
	"github.com/mtgban/non-mtg-sealed/internal/idfile"
	"github.com/mtgban/non-mtg-sealed/internal/output"
)

func TestRunUsage(t *testing.T) {
	for name, args := range map[string][]string{
		"no arguments":    nil,
		"unknown command": {"frobnicate"},
	} {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if got := run(args, &stdout, &stderr); got != 2 {
				t.Errorf("exit code = %d, want 2", got)
			}
			if !strings.Contains(stderr.String(), "usage: sealedids") {
				t.Errorf("stderr lacks usage: %q", stderr.String())
			}
			if !strings.Contains(stderr.String(), "validate") || !strings.Contains(stderr.String(), "build") || !strings.Contains(stderr.String(), "propose") {
				t.Errorf("usage does not name every command: %q", stderr.String())
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
		})
	}
}

func TestGames(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if got := run([]string{"games"}, &stdout, &stderr); got != 0 {
		t.Errorf("exit %d, stderr %q", got, stderr.String())
	}
	if want := strings.Join(datastore.Games, "\n") + "\nmagic\n"; stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if got := run([]string{"games", "-game"}, &stdout, &stderr); got != 2 {
		t.Errorf("with an argument: exit %d, want 2", got)
	}
}

const pokemonStore = `{"data":{"game":"pokemon","sealed":[
{"name":"Elite Trainer Box","setCode":"SV1","externalLinks":{"tcgPlayerId":500}},
{"name":"Booster Pack","setCode":"SV1","externalLinks":{"tcgPlayerId":200}}]}}`

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// snapshot maps every file under dir to its bytes.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		out[p] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type sets = map[string]map[string]idfile.Product

// ids builds an identifiers map from name, id pairs.
func ids(pairs ...string) map[string]string {
	m := map[string]string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		m[pairs[i]] = pairs[i+1]
	}
	return m
}

// save writes g as data's pokemon game.
func save(t *testing.T, data string, g *idfile.Game) {
	t.Helper()
	if err := g.Save(filepath.Join(data, "pokemon")); err != nil {
		t.Fatal(err)
	}
}

// seedClash saves a pokemon game where two products share one mcmId.
func seedClash(t *testing.T, data string) {
	t.Helper()
	save(t, data, &idfile.Game{Sets: sets{"SV1": {
		"One": {Identifiers: ids("tcgplayerProductId", "1", "mcmId", "9")},
		"Two": {Identifiers: ids("tcgplayerProductId", "2", "mcmId", "9")},
	}}})
}

func TestValidateSyncs(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, pokemonStore)
	var stdout, stderr bytes.Buffer
	if got := run([]string{"validate", "-game", "pokemon", "-datastore", ds, "-data", data}, &stdout, &stderr); got != 0 {
		t.Fatalf("exit %d, stderr %q", got, stderr.String())
	}
	if !strings.Contains(stdout.String(), "pokemon: 2 added, 0 renamed, 0 moved, 0 adopted, 0 gone") {
		t.Errorf("summary missing: %q", stdout.String())
	}
	g, err := idfile.Load(filepath.Join(data, "pokemon"))
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Sets["SV1"]) != 2 || g.Sets["SV1"]["Elite Trainer Box"].Identifiers["tcgplayerProductId"] != "500" {
		t.Errorf("SV1 = %v, want both products", g.Sets["SV1"])
	}
}

func TestValidateReportsGone(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, pokemonStore)
	save(t, data, &idfile.Game{Sets: sets{"SV1": {"Old": {Identifiers: ids("tcgplayerProductId", "77")}}}})
	var stdout, stderr bytes.Buffer
	if got := run([]string{"validate", "-game", "pokemon", "-datastore", ds, "-data", data}, &stdout, &stderr); got != 0 {
		t.Fatalf("exit %d, stderr %q", got, stderr.String())
	}
	if !strings.Contains(stdout.String(), "1 gone") || !strings.Contains(stdout.String(), "77") {
		t.Errorf("gone product not reported: %q", stdout.String())
	}
}

func TestValidateWrongGame(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, pokemonStore)
	var stdout, stderr bytes.Buffer
	if got := run([]string{"validate", "-game", "yugioh", "-datastore", ds, "-data", data}, &stdout, &stderr); got != 1 {
		t.Errorf("exit %d, want 1", got)
	}
	if stderr.Len() == 0 {
		t.Error("no error printed")
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Errorf("data directory was created: %v", err)
	}
}

func TestValidateProblemSavesNothing(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	seedClash(t, data)
	before := snapshot(t, data)
	var stdout, stderr bytes.Buffer
	if got := run([]string{"validate", "-game", "pokemon", "-data", data}, &stdout, &stderr); got != 1 {
		t.Errorf("exit %d, want 1", got)
	}
	if !strings.Contains(stderr.String(), `products "One" (set "SV1"), "Two" (set "SV1") share mcmId "9"`) {
		t.Errorf("problem does not name both products: %q", stderr.String())
	}
	if !maps.Equal(before, snapshot(t, data)) {
		t.Error("files changed")
	}
}

func TestValidateNoDatastore(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	save(t, data, &idfile.Game{Sets: sets{"SV1": {"Five": {Identifiers: ids("tcgplayerProductId", "5", "mcmId", "3")}}}})
	before := snapshot(t, data)
	var stdout, stderr bytes.Buffer
	if got := run([]string{"validate", "-game", "pokemon", "-data", data}, &stdout, &stderr); got != 0 {
		t.Fatalf("exit %d, stderr %q", got, stderr.String())
	}
	if !maps.Equal(before, snapshot(t, data)) {
		t.Error("files changed")
	}
}

func TestValidateTwiceIsStable(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, pokemonStore)
	args := []string{"validate", "-game", "pokemon", "-datastore", ds, "-data", data}
	var stdout, stderr bytes.Buffer
	if got := run(args, &stdout, &stderr); got != 0 {
		t.Fatalf("first run exit %d, stderr %q", got, stderr.String())
	}
	first := snapshot(t, data)
	if got := run(args, &stdout, &stderr); got != 0 {
		t.Fatalf("second run exit %d, stderr %q", got, stderr.String())
	}
	if !maps.Equal(first, snapshot(t, data)) {
		t.Error("second run changed files")
	}
}

func TestBuildWrites(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	out := filepath.Join(root, "outputs")
	save(t, data, &idfile.Game{Sets: sets{"SV1": {"Five": {Identifiers: ids("tcgplayerProductId", "5", "mcmId", "3")}}}})
	loaded, err := idfile.Load(filepath.Join(data, "pokemon"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := output.Build(loaded)
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if got := run([]string{"build", "-game", "pokemon", "-data", data, "-out", out}, &stdout, &stderr); got != 0 {
		t.Fatalf("exit %d, stderr %q", got, stderr.String())
	}
	got, err := os.ReadFile(filepath.Join(out, "pokemon.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("file = %q, want %q", got, want)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(filepath.Join(out, "pokemon.json"))
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o644 {
			t.Errorf("mode = %v, want 0644", fi.Mode().Perm())
		}
	}
	if bytes.Contains(got, []byte("\r")) {
		t.Error("file has CR")
	}
}

func TestBuildProblemWritesNothing(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	out := filepath.Join(root, "outputs")
	seedClash(t, data)
	var stdout, stderr bytes.Buffer
	if got := run([]string{"build", "-game", "pokemon", "-data", data, "-out", out}, &stdout, &stderr); got != 1 {
		t.Errorf("exit %d, want 1", got)
	}
	if _, err := os.Stat(filepath.Join(out, "pokemon.json")); !os.IsNotExist(err) {
		t.Errorf("output file exists: %v", err)
	}
}

func TestUnknownGame(t *testing.T) {
	for _, args := range [][]string{
		{"validate", "-game", "chess"},
		{"validate"},
		{"build", "-game", "chess"},
		{"build"},
		{"build", "-bogus"},
		{"validate", "-game", "pokemon", "extra"},
		{"build", "-game", "pokemon", "extra"},
	} {
		var stdout, stderr bytes.Buffer
		if got := run(args, &stdout, &stderr); got != 2 {
			t.Errorf("%v: exit %d, want 2", args, got)
		}
	}
}

func TestMissingGameDirectory(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "dta")
	out := filepath.Join(root, "outputs")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(out, "pokemon.json")
	writeFile(t, good, "{\"5\":{}}\n")
	for _, args := range [][]string{
		{"build", "-game", "pokemon", "-data", data, "-out", out},
		{"validate", "-game", "pokemon", "-data", data},
	} {
		var stdout, stderr bytes.Buffer
		if got := run(args, &stdout, &stderr); got != 1 {
			t.Errorf("%v: exit %d, want 1", args, got)
		}
		if !strings.Contains(stderr.String(), "does not exist") {
			t.Errorf("%v: stderr %q", args, stderr.String())
		}
	}
	if b, err := os.ReadFile(good); err != nil || string(b) != "{\"5\":{}}\n" {
		t.Errorf("output changed: %q %v", b, err)
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Errorf("data directory was created: %v", err)
	}
}

func TestValidateEmptyDatastore(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, `{"data":{"game":"pokemon","sealed":[]}}`)
	save(t, data, &idfile.Game{Sets: sets{"SV1": {"Old": {Identifiers: ids("tcgplayerProductId", "77")}}}})
	before := snapshot(t, data)
	var stdout, stderr bytes.Buffer
	if got := run([]string{"validate", "-game", "pokemon", "-datastore", ds, "-data", data}, &stdout, &stderr); got != 1 {
		t.Errorf("exit %d, want 1", got)
	}
	if !strings.Contains(stderr.String(), "the datastore lists no sealed products") {
		t.Errorf("stderr %q", stderr.String())
	}
	if !maps.Equal(before, snapshot(t, data)) {
		t.Error("files changed")
	}
}

// pokemonFull is pokemonStore as published, with each product's own id.
const pokemonFull = `{"meta":{"version":"1"},"data":{"game":"pokemon",
"sets":{"SV1":{"name":"Scarlet & Violet"},"SV2":{"name":"Paldea Evolved"}},
"cards":[{"id":"sv1-1-holofoil","name":"Sprigatito","setCode":"SV1","number":"1","rarity":"Common","finish":"Holofoil","externalLinks":{"tcgPlayerId":1}}],
"sealed":[
{"id":"sv1-500","name":"Elite Trainer Box","setCode":"SV1","image":"x","externalLinks":{"tcgPlayerId":500},"identifiers":{"tcgplayerProductId":"500","mcmId":"88"}},
{"id":"sv1-200","name":"Booster Pack","setCode":"SV1","image":"x","externalLinks":{"tcgPlayerId":200}}` + morePokemon + `]}}`

// morePokemon is a second set's product, appended to pokemonFull's.
const morePokemon = `,
{"id":"sv2-600","name":"Paldea Evolved Booster Box","setCode":"SV2","image":"x","externalLinks":{"tcgPlayerId":600}}`

// proposeArgs runs propose for pokemon on root's ds.json, data and prices.
func proposeArgs(root string) []string {
	return []string{"propose", "-game", "pokemon", "-datastore", filepath.Join(root, "ds.json"),
		"-data", filepath.Join(root, "data"), "-prices", filepath.Join(root, "prices")}
}

// writePrices writes a scraper's retail file from product, store id pairs.
func writePrices(t *testing.T, root, scraper string, pairs ...string) {
	t.Helper()
	inventory := map[string][]map[string]string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		inventory[pairs[i]] = append(inventory[pairs[i]], map[string]string{"original_id": pairs[i+1]})
	}
	data, err := json.Marshal(map[string]any{"inventory": inventory})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "prices", scraper, "retail")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "X.json"), string(data))
}

// A store whose file does not read fails the run and changes nothing of its
// own; the other stores are saved, and a second run changes nothing.
func TestProposeCommand(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "data", "pokemon")
	writeFile(t, filepath.Join(root, "ds.json"), pokemonFull)
	writePrices(t, root, "cardmarket_sealed", "sv1-500", "77", "sv9-gone", "78")
	writePrices(t, root, "coolstuffinc_sealed")
	broken := filepath.Join(root, "prices", "coolstuffinc_sealed", "retail", "X.json")
	writeFile(t, broken, `{"inventory":{`)
	seeded := &idfile.Game{
		Sets:   sets{"SV2": {"Paldea Evolved Booster Box": {Identifiers: ids("tcgplayerProductId", "600", "csiId", "c-6"), Proposed: []string{"csiId"}}}},
		Review: []idfile.Review{{Store: "csiId", ID: "c-8", Name: "Tin", Reason: "two candidates"}},
	}
	if err := seeded.Save(dir); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, dir)

	var stdout, stderr bytes.Buffer
	if got := run(proposeArgs(root), &stdout, &stderr); got != 1 {
		t.Errorf("exit %d, want 1; stderr %q", got, stderr.String())
	}
	if !strings.Contains(stderr.String(), "csiId failed") {
		t.Errorf("failed store not named: %q", stderr.String())
	}
	if !strings.Contains(stdout.String(), "pokemon: 2 added, 0 renamed, 0 moved, 0 adopted, 0 gone") ||
		!strings.Contains(stdout.String(), "mcmId: 1 proposed, 0 known, 0 new in review, 1 not placed\n") {
		t.Errorf("stdout %q", stdout.String())
	}
	after := snapshot(t, dir)
	for path, body := range before {
		if after[path] != body {
			t.Errorf("the failed store's %s changed:\n%s\nwas\n%s", path, after[path], body)
		}
	}
	p := load(t, dir).Sets["SV1"]["Elite Trainer Box"]
	if !maps.Equal(p.Identifiers, ids("tcgplayerProductId", "500", "mcmId", "77")) || !slices.Equal(p.Proposed, []string{"mcmId"}) {
		t.Errorf("Elite Trainer Box = %+v, want mcmId 77 proposed", p)
	}

	if err := os.Remove(broken); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if got := run(proposeArgs(root), &stdout, &stderr); got != 0 {
		t.Errorf("second run exit %d, stderr %q", got, stderr.String())
	}
	if !strings.Contains(stdout.String(), "mcmId: 0 proposed, 1 known") {
		t.Errorf("second run stdout %q", stdout.String())
	}
	if !maps.Equal(after, snapshot(t, dir)) {
		t.Error("second run changed files")
	}
}

// A store that goes quiet, comes back short or prices an ignored id is named,
// and the run still passes.
func TestProposeWarns(t *testing.T) {
	root := t.TempDir()
	products := map[string]idfile.Product{}
	for i := range 20 {
		n := strconv.Itoa(1000 + i)
		products["Tin "+n] = idfile.Product{Identifiers: ids("tcgplayerProductId", n, "mcmId", n)}
	}
	products["Tin 1000"].Identifiers["csiId"] = "c-1"
	seeded := &idfile.Game{
		Sets:   sets{"SV3": products},
		Ignore: []idfile.Ignored{{Store: "cardtraderId", ID: "9", Name: "Sleeves", Reason: "accessory"}},
	}
	if err := seeded.Save(filepath.Join(root, "data", "pokemon")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "ds.json"), pokemonFull)
	writePrices(t, root, "cardmarket_sealed", "sv1-500", "77")
	writePrices(t, root, "cardtrader_sealed", "sv1-500", "9")

	var stdout, stderr bytes.Buffer
	if got := run(proposeArgs(root), &stdout, &stderr); got != 0 {
		t.Errorf("exit %d, want 0", got)
	}
	if want := "sealedids: warning: pokemon mcmId: its prices mention 0 of the 20 ids products hold, so they look short\n" +
		"sealedids: warning: pokemon cardtraderId: 1 ignored ids are still priced; the log names them\n" +
		"sealedids: warning: pokemon csiId: no prices, though products hold 1 of its ids\n"; stderr.String() != want {
		t.Errorf("stderr %q, want %q", stderr.String(), want)
	}
	for _, want := range []string{
		`cardtraderId "9" is ignored, yet priced as "Elite Trainer Box" (set "SV1")`,
		"no prices from cardKingdomId, abuId, hareruyaId, csiId, scgId, ",
	} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout %q lacks %q", stdout.String(), want)
		}
	}
}

// Nothing is saved when the files have a problem, the datastore is empty or
// the prices are missing.
func TestProposeSavesNothing(t *testing.T) {
	for name, c := range map[string]struct {
		datastore string
		prices    bool
		clash     bool
		want      string
	}{
		"problem":         {pokemonFull, true, true, `share mcmId "9"`},
		"empty datastore": {`{"data":{"game":"pokemon","sealed":[]}}`, true, false, "the datastore lists no sealed products"},
		"no prices":       {pokemonFull, false, false, "does not exist"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			data := filepath.Join(root, "data")
			if err := os.Mkdir(data, 0o755); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(root, "ds.json"), c.datastore)
			if c.prices {
				writePrices(t, root, "cardmarket_sealed", "sv1-500", "77")
			}
			if c.clash {
				seedClash(t, data)
			}
			before := snapshot(t, data)
			var stdout, stderr bytes.Buffer
			if got := run(proposeArgs(root), &stdout, &stderr); got != 1 {
				t.Errorf("exit %d, want 1", got)
			}
			if !strings.Contains(stderr.String(), c.want) {
				t.Errorf("stderr %q lacks %q", stderr.String(), c.want)
			}
			if !maps.Equal(before, snapshot(t, data)) {
				t.Error("files changed")
			}
		})
	}
}

func TestProposeUsage(t *testing.T) {
	root := t.TempDir()
	for _, args := range [][]string{
		{"propose", "-game", "pokemon"},
		{"propose", "-game", "pokemon", "-datastore", "ds.json"},
		{"propose", "-game", "pokemon", "-prices", root},
		{"propose", "-game", "chess", "-datastore", "ds.json", "-prices", root},
	} {
		var stdout, stderr bytes.Buffer
		if got := run(args, &stdout, &stderr); got != 2 || stderr.Len() == 0 {
			t.Errorf("%v: exit %d, stderr %q, want 2 and a message", args, got, stderr.String())
		}
	}
}

func TestProposeSaveFailure(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "ds.json"), pokemonFull)
	// Two ids on one product go to review, and a directory where review.yaml
	// goes makes Save fail after the set files.
	writePrices(t, root, "cardmarket_sealed", "sv1-500", "77", "sv1-500", "78")
	if err := os.MkdirAll(filepath.Join(root, "data", "pokemon", "review.yaml"), 0o755); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if got := run(proposeArgs(root), &stdout, &stderr); got != 3 {
		t.Errorf("exit %d, want 3; stderr %q", got, stderr.String())
	}
}

// smallStore has a product a created one adopts, one whose name another
// product holds, and a created product the datastore publishes.
const smallStore = `{"data":{"game":"pokemon","sealed":[
{"name":"Elite Trainer Box","setCode":"SV1","externalLinks":{"tcgPlayerId":500}},
{"name":"Booster Pack","setCode":"SV1","externalLinks":{"tcgPlayerId":200}},
{"name":"Booster Pack","setCode":"SV1","externalLinks":{"tcgPlayerId":201}},
{"name":"Odd \"Set\" Box","setCode":"ST #2","externalLinks":{"tcgPlayerId":9}},
{"name":"Japanese Box","setCode":"SV1","externalLinks":{},"identifiers":{"mcmId":"70"}}]}}`

func TestValidateThenBuild(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	out := filepath.Join(root, "outputs")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, smallStore)
	save(t, data, &idfile.Game{Sets: sets{"SV1": {
		"Elite Trainer Box": {Identifiers: ids("mcmId", "71", "csiId", "c-1"), Proposed: []string{"csiId"}},
		"Japanese Box":      {Identifiers: ids("mcmId", "70")},
		"Gone Tin":          {Identifiers: ids("tcgplayerProductId", "300", "scgId", "s-3")},
	}}})
	var stdout, stderr bytes.Buffer
	if got := run([]string{"validate", "-game", "pokemon", "-datastore", ds, "-data", data}, &stdout, &stderr); got != 0 {
		t.Fatalf("validate exit %d, stderr %q", got, stderr.String())
	}
	for _, want := range []string{
		"pokemon: 3 added, 0 renamed, 0 moved, 1 adopted, 1 gone",
		`adopted its TCGplayer id: "Elite Trainer Box" (set "SV1")`,
		`another product holds the name: "Booster Pack [201]" (set "SV1")`,
		"gone: 300",
	} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout lacks %q: %q", want, stdout.String())
		}
	}
	stdout.Reset()
	if got := run([]string{"build", "-game", "pokemon", "-data", data, "-out", out}, &stdout, &stderr); got != 0 {
		t.Fatalf("build exit %d, stderr %q", got, stderr.String())
	}
	got, err := os.ReadFile(filepath.Join(out, "pokemon.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "SV1": {
    "Elite Trainer Box": {"tcgplayerProductId": "500", "mcmId": "71", "csiId": "c-1"},
    "Gone Tin": {"tcgplayerProductId": "300", "scgId": "s-3"},
    "Japanese Box": {"mcmId": "70"}
  }
}
`
	if string(got) != want {
		t.Errorf("output\n%s\nwant\n%s", got, want)
	}
	files := snapshot(t, data)
	if got := run([]string{"validate", "-game", "pokemon", "-datastore", ds, "-data", data}, &stdout, &stderr); got != 0 {
		t.Fatalf("second validate exit %d, stderr %q", got, stderr.String())
	}
	if !maps.Equal(files, snapshot(t, data)) {
		t.Error("second validate changed the files")
	}
	g, err := idfile.Load(filepath.Join(data, "pokemon"))
	if err != nil {
		t.Fatal(err)
	}
	if g.Sets["ST #2"]["Odd \"Set\" Box"].Identifiers["tcgplayerProductId"] != "9" {
		t.Errorf("odd set code not kept: %v", g.Sets)
	}
}

func TestValidateRefusesTypographicName(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	save(t, data, &idfile.Game{Sets: sets{"SV1": {"Trainer’s Box": {Identifiers: ids("mcmId", "3")}}}})
	before := snapshot(t, data)
	var stdout, stderr bytes.Buffer
	if got := run([]string{"validate", "-game", "pokemon", "-data", data}, &stdout, &stderr); got != 1 {
		t.Errorf("exit %d, want 1", got)
	}
	if !strings.Contains(stderr.String(), "typographic") {
		t.Errorf("stderr %q", stderr.String())
	}
	if !maps.Equal(before, snapshot(t, data)) {
		t.Error("files changed")
	}
}

// associateRun runs associate for pokemon on data, with input as the keystrokes.
func associateRun(data, input string, more ...string) (code int, stdout, stderr string) {
	var out, errs bytes.Buffer
	args := append([]string{"associate", "-game", "pokemon", "-data", data}, more...)
	code = runIn(args, strings.NewReader(input), &out, &errs)
	return code, out.String(), errs.String()
}

func load(t *testing.T, dir string) *idfile.Game {
	t.Helper()
	g, err := idfile.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestAssociateCommand(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	dir := filepath.Join(data, "pokemon")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, pokemonFull)
	var stdout, stderr bytes.Buffer
	got := run([]string{"validate", "-game", "pokemon", "-datastore", ds, "-data", data}, &stdout, &stderr)
	if got != 0 {
		t.Fatalf("validate exit %d, stderr %q", got, stderr.String())
	}
	g := load(t, dir)
	p := g.Sets["SV2"]["Paldea Evolved Booster Box"]
	p.Identifiers = ids("tcgplayerProductId", "600", "mcmId", "60")
	p.Proposed = []string{"mcmId"}
	g.Sets["SV2"]["Paldea Evolved Booster Box"] = p
	g.Review = []idfile.Review{
		{Store: "mcmId", ID: "77", Name: "ETB", Reason: "no product matches"},
		{Store: "mcmId", ID: "78", Name: "Sleeves", Reason: "no product matches"},
		{Store: "mcmId", ID: "79", Name: "Japanese Box", Reason: "no product matches"},
		{Store: "mcmId", ID: "80", Name: "Paldea Box", Reason: "no product matches"},
	}
	save(t, data, g)

	input := "Elite Trainer Box\ni\naccessory\nc\nSV1\n\nPaldea Evolved Booster Box\ny\n"
	code, out, errs := associateRun(data, input, "-store", "mcmId")
	if code != 0 {
		t.Fatalf("associate exit %d, stderr %q", code, errs)
	}
	if !strings.HasSuffix(out, "4 settled, 1 left in review\n") {
		t.Errorf("no summary at the end of:\n%s", out)
	}
	if !strings.Contains(out, `mcmId 77 "ETB": no product matches`+"\n") || !strings.Contains(out, "replace 60? [y/N] ") {
		t.Errorf("output:\n%s", out)
	}
	g = load(t, dir)
	if !maps.Equal(g.Sets["SV1"]["Elite Trainer Box"].Identifiers, ids("tcgplayerProductId", "500", "mcmId", "77")) {
		t.Errorf("Elite Trainer Box = %+v", g.Sets["SV1"]["Elite Trainer Box"])
	}
	if !maps.Equal(g.Sets["SV1"]["Japanese Box"].Identifiers, ids("mcmId", "79")) {
		t.Errorf("Japanese Box = %+v", g.Sets["SV1"]["Japanese Box"])
	}
	paldea := g.Sets["SV2"]["Paldea Evolved Booster Box"]
	if !maps.Equal(paldea.Identifiers, ids("tcgplayerProductId", "600", "mcmId", "80")) || paldea.Proposed != nil {
		t.Errorf("Paldea Evolved Booster Box = %+v", paldea)
	}
	if !slices.Equal(g.Ignore, []idfile.Ignored{{Store: "mcmId", ID: "78", Name: "Sleeves", Reason: "accessory"}}) {
		t.Errorf("ignore = %+v", g.Ignore)
	}
	held := []idfile.Review{{Store: "mcmId", ID: "60", Name: "Paldea Evolved Booster Box", Reason: "replaced by hand", Hold: true}}
	if !slices.Equal(g.Review, held) {
		t.Errorf("review = %+v", g.Review)
	}

	// The store disagreeing with every settled id changes nothing.
	writePrices(t, root, "cardmarket_sealed", "sv1-200", "77", "sv1-500", "78", "sv1-200", "79", "sv2-600", "80", "sv2-600", "60")
	before := snapshot(t, data)
	stdout.Reset()
	stderr.Reset()
	got = run(proposeArgs(root), &stdout, &stderr)
	if got != 0 {
		t.Fatalf("propose exit %d, stderr %q", got, stderr.String())
	}
	if !strings.Contains(stdout.String(), "mcmId: 0 proposed, 4 known, 0 new in review") {
		t.Errorf("propose stdout %q", stdout.String())
	}
	if !maps.Equal(before, snapshot(t, data)) {
		t.Error("propose changed what associate settled")
	}
}

func TestAssociateUsage(t *testing.T) {
	data := t.TempDir()
	for name, args := range map[string][]string{
		"unknown store":       {"-store", "bogus"},
		"tcgplayer not store": {"-store", "tcgplayerProductId"},
		"two stores":          {"-store", "mcmId,csiId"},
		"argument":            {"extra"},
	} {
		t.Run(name, func(t *testing.T) {
			code, out, errs := associateRun(data, "", args...)
			if code != 2 || out != "" || errs == "" {
				t.Errorf("exit %d, stdout %q, stderr %q", code, out, errs)
			}
		})
	}
	var out, errs bytes.Buffer
	got := runIn([]string{"associate", "-data", data}, strings.NewReader(""), &out, &errs)
	if got != 2 {
		t.Errorf("no -game: exit %d", got)
	}
	errs.Reset()
	got = run(nil, &out, &errs)
	if got != 2 || !strings.Contains(errs.String(), "associate") {
		t.Errorf("usage does not name associate: exit %d, %q", got, errs.String())
	}
}

func TestAssociateNothingToReview(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	save(t, data, &idfile.Game{
		Sets:   sets{"SV1": {"Box": {Identifiers: ids("tcgplayerProductId", "5")}}},
		Review: []idfile.Review{{Store: "mcmId", ID: "7", Name: "Box", Reason: "x"}},
	})
	before := snapshot(t, data)
	code, out, errs := associateRun(data, "", "-store", "csiId")
	if code != 0 || out != "nothing in review.yaml for csiId\n" || errs != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errs)
	}
	if !maps.Equal(before, snapshot(t, data)) {
		t.Error("files changed")
	}
	save(t, data, &idfile.Game{Sets: sets{"SV1": {"Box": {Identifiers: ids("tcgplayerProductId", "5")}}}})
	code, out, _ = associateRun(data, "")
	if code != 0 || out != "nothing in review.yaml\n" {
		t.Errorf("exit %d, stdout %q", code, out)
	}
}

func TestAssociateEndOfInput(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	save(t, data, &idfile.Game{
		Sets: sets{"SV1": {"Box": {Identifiers: ids("tcgplayerProductId", "5")}}},
		Review: []idfile.Review{
			{Store: "mcmId", ID: "7", Name: "Box", Reason: "x"},
			{Store: "csiId", ID: "c-7", Name: "Box", Reason: "x"},
		},
	})
	code, out, errs := associateRun(data, "\n")
	if code != 0 || errs != "" || !strings.HasSuffix(out, "1 settled, 1 left in review\n") {
		t.Errorf("exit %d, stderr %q, stdout:\n%s", code, errs, out)
	}
	g := load(t, filepath.Join(data, "pokemon"))
	if g.Sets["SV1"]["Box"].Identifiers["mcmId"] != "7" || len(g.Review) != 1 {
		t.Errorf("game = %+v", g)
	}
}

func TestAssociateMissingDirectory(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	code, _, errs := associateRun(data, "")
	if code != 1 || !strings.Contains(errs, "does not exist") {
		t.Errorf("exit %d, stderr %q", code, errs)
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Errorf("data directory was created: %v", err)
	}
}

func TestAssociateRefusesBrokenFiles(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	save(t, data, &idfile.Game{
		Sets: sets{"SV1": {
			"One": {Identifiers: ids("tcgplayerProductId", "1", "mcmId", "9")},
			"Two": {Identifiers: ids("tcgplayerProductId", "2", "mcmId", "9")},
		}},
		Review: []idfile.Review{{Store: "mcmId", ID: "7", Name: "One", Reason: "x"}},
	})
	before := snapshot(t, data)
	code, out, errs := associateRun(data, "\n")
	if code != 1 || !strings.Contains(errs, `share mcmId "9"`) || out != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errs)
	}
	if !maps.Equal(before, snapshot(t, data)) {
		t.Error("files changed")
	}
}

func TestAssociateDatastoreSets(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, pokemonFull)
	save(t, data, &idfile.Game{
		Sets:   sets{"SV1": {"Elite Trainer Box": {Identifiers: ids("tcgplayerProductId", "500")}}},
		Review: []idfile.Review{{Store: "mcmId", ID: "7", Name: "Japanese Box", Reason: "x"}},
	})
	code, out, errs := associateRun(data, "c\nSV9\nc\nSV2\ny\n\n", "-datastore", ds)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errs)
	}
	if !strings.Contains(out, `refused: the datastore has no sealed product in set "SV9"`+"\n") ||
		!strings.Contains(out, "no SV2.yaml yet, create a new set? [y/N] ") {
		t.Errorf("output:\n%s", out)
	}
	g := load(t, filepath.Join(data, "pokemon"))
	want := sets{
		"SV1": {"Elite Trainer Box": {Identifiers: ids("tcgplayerProductId", "500")}},
		"SV2": {"Japanese Box": {Identifiers: ids("mcmId", "7")}},
	}
	same := maps.EqualFunc(g.Sets, want, func(x, y map[string]idfile.Product) bool {
		return maps.EqualFunc(x, y, func(a, b idfile.Product) bool {
			return maps.Equal(a.Identifiers, b.Identifiers) && slices.Equal(a.Proposed, b.Proposed)
		})
	})
	if !same {
		t.Errorf("sets = %+v, want the new product and no sync", g.Sets)
	}

	writeFile(t, ds, `{"data":{"game":"pokemon","sealed":[]}}`)
	code, _, errs = associateRun(data, "", "-datastore", ds)
	if code != 1 || !strings.Contains(errs, "lists no sealed products") {
		t.Errorf("empty datastore: exit %d, stderr %q", code, errs)
	}
}

func TestAssociateSaveFailure(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	dir := filepath.Join(data, "pokemon")
	save(t, data, &idfile.Game{
		Sets:   sets{"SV1": {"Box": {Identifiers: ids("tcgplayerProductId", "5")}}},
		Review: []idfile.Review{{Store: "mcmId", ID: "7", Name: "Tin", Reason: "x"}},
	})
	// A directory where the new set's file goes makes Save fail.
	err := os.MkdirAll(filepath.Join(dir, "NEW.yaml"), 0o755)
	if err != nil {
		t.Fatal(err)
	}
	code, _, errs := associateRun(data, "c\nNEW\ny\n\n")
	if code != 3 {
		t.Errorf("exit %d, want 3; stderr %q", code, errs)
	}
	if !strings.Contains(errs, `settling mcmId "7"`) {
		t.Errorf("stderr %q does not name the entry", errs)
	}
}

const magicSet = "code: DSK\nproducts:\n  Zed Box:\n    identifiers:\n      csiId: \"2\"\n  Alpha Box:\n    identifiers:\n      csiId: \"1\"\n"

func TestValidateMagic(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	dir := filepath.Join(data, "magic")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "DSK.yaml"), magicSet)
	var stdout, stderr bytes.Buffer
	if got := run([]string{"validate", "-game", "magic", "-data", data}, &stdout, &stderr); got != 0 {
		t.Fatalf("exit %d, stderr %q", got, stderr.String())
	}
	b, err := os.ReadFile(filepath.Join(dir, "DSK.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); strings.Index(got, "Alpha Box") > strings.Index(got, "Zed Box") || got == magicSet {
		t.Errorf("file not rewritten sorted: %q", got)
	}
}

func TestValidateMagicRefusesADatastore(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	var stdout, stderr bytes.Buffer
	if got := run([]string{"validate", "-game", "magic", "-datastore", "x", "-data", data}, &stdout, &stderr); got != 2 {
		t.Errorf("exit %d, want 2", got)
	}
	if !strings.Contains(stderr.String(), "magic is not synced from a datastore") {
		t.Errorf("stderr %q", stderr.String())
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Errorf("data directory was created: %v", err)
	}
}

func TestMagicNeedsADatastore(t *testing.T) {
	for _, args := range [][]string{
		{"propose", "-game", "magic", "-prices", "x"},
		{"associate", "-game", "magic"},
	} {
		var stdout, stderr bytes.Buffer
		if got := run(args, &stdout, &stderr); got != 2 || !strings.Contains(stderr.String(), "-datastore") {
			t.Errorf("%v: exit %d, stderr %q", args, got, stderr.String())
		}
	}
}

// TestMagicProposeBuildAssociate takes Magic's ids from prices to output: one
// is proposed, one MTGJSON has is left out, and two on one product are settled
// by hand.
func TestMagicProposeBuildAssociate(t *testing.T) {
	root := t.TempDir()
	data, store := filepath.Join(root, "data"), filepath.Join(root, "AllPrintings.json")
	writeFile(t, store, `{"data":{"DSK":{"sealedProduct":[`+
		`{"name":"Duskmourn Booster Box","uuid":"u1","identifiers":{"csiId":"5"}},`+
		`{"name":"Duskmourn Bundle","uuid":"u2"},{"name":"Duskmourn Gift Bundle","uuid":"u3"}]}}}`)
	for scraper, body := range map[string]string{
		"coolstuffinc_sealed": `{"inventory":{"u1":[{"original_id":"5"}]}}`,
		"gamenerdz_sealed":    `{"inventory":{"u1":[{"original_id":"70"}],"u2":[{"original_id":"71"},{"original_id":"72"}]}}`,
	} {
		dir := filepath.Join(root, "prices", scraper, "retail")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, "X.json"), body)
	}
	step := func(stdin string, args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		args = append(args, "-game", "magic", "-data", data, "-datastore", store)
		if code := runIn(args, strings.NewReader(stdin), &stdout, &stderr); code != 0 {
			t.Fatalf("%v: exit %d, stderr %q", args, code, stderr.String())
		}
		return stdout.String()
	}
	out := step("", "propose", "-prices", filepath.Join(root, "prices"))
	for _, want := range []string{"csiId: 0 proposed, 0 known, 0 new", "gamenerdzId: 1 proposed, 0 known, 2 new"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout %q lacks %q", out, want)
		}
	}
	// Both entries are settled: a product made here is refused, then one id
	// goes on a product no file listed, and the other is ignored.
	out = step("c\nDuskmourn Gift Bundle\ni\n\n", "associate")
	if !strings.Contains(out, "refused: every magic product is MTGJSON's") || !strings.Contains(out, "2 settled, 0 left") {
		t.Errorf("stdout %q", out)
	}
	step("", "build", "-out", filepath.Join(root, "outputs"))
	b, err := os.ReadFile(filepath.Join(root, "outputs", "magic.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "u1": {"gamenerdzId": "70"},
  "u3": {"gamenerdzId": "71"},
  "ignored": {
    "gamenerdzId": {
      "72": "filed under Duskmourn Bundle"
    }
  }
}
`
	if string(b) != want {
		t.Errorf("output %q, want %q", b, want)
	}
}

func TestBuildMagicCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if got := run([]string{"build", "-game", "magic"}, &stdout, &stderr); got != 2 {
		t.Errorf("without -datastore: exit %d, want 2", got)
	}
	if !strings.Contains(stderr.String(), "-datastore") {
		t.Errorf("stderr %q", stderr.String())
	}
}

const magicAllPrintings = `{"meta":{},"data":{"DSK":{"sealedProduct":[` +
	`{"name":"Duskmourn Booster Box","uuid":"u1","identifiers":{"csiId":"5"}},` +
	`{"name":"Duskmourn Bundle","uuid":"u2"}]}}}`

func buildMagicRun(t *testing.T, setFile string) (code int, outFile, stdout, stderr string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "data", "magic")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "DSK.yaml"), setFile)
	store := filepath.Join(root, "AllPrintings.json")
	writeFile(t, store, magicAllPrintings)
	var o, e bytes.Buffer
	code = run([]string{"build", "-game", "magic", "-datastore", store,
		"-data", filepath.Join(root, "data"), "-out", filepath.Join(root, "outputs")}, &o, &e)
	b, _ := os.ReadFile(filepath.Join(root, "outputs", "magic.json"))
	return code, string(b), o.String(), e.String()
}

func TestBuildMagicWrites(t *testing.T) {
	code, out, stdout, stderr := buildMagicRun(t,
		"code: DSK\nproducts:\n  Duskmourn Booster Box:\n    identifiers:\n      csiId: \"5\"\n  Duskmourn Bundle:\n    identifiers:\n      csiId: \"6\"\n")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if want := "{\n  \"u1\": {\"csiId\": \"5\"},\n  \"u2\": {\"csiId\": \"6\"}\n}\n"; out != want {
		t.Errorf("out %q", out)
	}
	if !strings.Contains(stdout, `"Duskmourn Booster Box"`) {
		t.Errorf("stdout %q lacks the redundant line", stdout)
	}
}

// A product MTGJSON renamed is left out and named; the others are written.
func TestBuildMagicUnknownProduct(t *testing.T) {
	code, out, _, stderr := buildMagicRun(t, "code: DSK\nproducts:\n  Booster Box:\n    identifiers:\n      csiId: \"7\"\n"+
		"  Duskmourn Bundle:\n    identifiers:\n      csiId: \"6\"\n")
	if code != 4 || out != "{\n  \"u2\": {\"csiId\": \"6\"}\n}\n" {
		t.Errorf("exit %d, out %q", code, out)
	}
	if !strings.Contains(stderr, `product "Booster Box" of set "DSK" is not a sealed product of the datastore`) {
		t.Errorf("stderr %q", stderr)
	}
}

// A product with only proposed ids that MTGJSON no longer lists is a warning.
func TestBuildMagicGoneWarns(t *testing.T) {
	code, out, stdout, stderr := buildMagicRun(t, "code: DSK\nproducts:\n  Booster Box:\n    identifiers:\n      csiId: \"7\"\n    proposed: [csiId]\n"+
		"  Duskmourn Bundle:\n    identifiers:\n      csiId: \"6\"\n")
	if code != 0 || out != "{\n  \"u2\": {\"csiId\": \"6\"}\n}\n" {
		t.Errorf("exit %d, out %q", code, out)
	}
	if !strings.Contains(stdout, `gone: product "Booster Box"`) || !strings.HasPrefix(stderr, "sealedids: warning: magic: 1 products left out") {
		t.Errorf("stdout %q, stderr %q", stdout, stderr)
	}
}
