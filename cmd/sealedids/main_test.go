package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/mtgban/go-mtgban/matcher"
	"github.com/mtgban/go-mtgban/mtgban"

	"github.com/mtgban/non-mtg-sealed/internal/idfile"
	"github.com/mtgban/non-mtg-sealed/internal/output"
	"github.com/mtgban/non-mtg-sealed/internal/stores"
)

const realStoreMessage = "a test asked a real store"

// TestMain guards every real store's Match before any test runs: a test
// must swap in fakes, and one that does not fails here instead of asking.
func TestMain(m *testing.M) {
	for i := range stores.All {
		id := stores.All[i].IDName
		stores.All[i].Match = func(context.Context, *matcher.Backend, func(string) string) ([]mtgban.SealedMatch, error) {
			panic(realStoreMessage + ": " + id)
		}
	}
	os.Exit(m.Run())
}

// Every real store's Match is guarded, so a test that reaches one fails
// rather than asking the store.
func TestRealStoresGuarded(t *testing.T) {
	if len(stores.All) == 0 || len(storeList) != len(stores.All) {
		t.Fatalf("store lists: %d real, %d walked", len(stores.All), len(storeList))
	}
	for _, list := range [][]stores.Store{stores.All, storeList} {
		for _, s := range list {
			got := func() (msg any) {
				defer func() { msg = recover() }()
				_, _ = s.Match(context.Background(), nil, func(string) string { return "x" })
				return nil
			}()
			if text, ok := got.(string); !ok || !strings.Contains(text, realStoreMessage) {
				t.Errorf("%s: Match did not stop the test: %v", s.IDName, got)
			}
		}
	}
}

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

// pokemonFull is pokemonStore with what matcher.Open also needs: a set
// and a card. Product 500 already carries an mcmId, which propose drops.
const pokemonFull = `{"meta":{"version":"1"},"data":{"game":"pokemon",
"sets":{"SV1":{"name":"Scarlet & Violet"},"SV2":{"name":"Paldea Evolved"}},
"cards":[{"id":"sv1-1-holofoil","name":"Sprigatito","setCode":"SV1","number":"1","rarity":"Common","finish":"Holofoil","externalLinks":{"tcgPlayerId":1}}],
"sealed":[
{"id":"sv1-500","name":"Elite Trainer Box","setCode":"SV1","image":"x","externalLinks":{"tcgPlayerId":500},"identifiers":{"tcgplayerProductId":"500","mcmId":"88"}},
{"id":"sv1-200","name":"Booster Pack","setCode":"SV1","image":"x","externalLinks":{"tcgPlayerId":200}}` + morePokemon + `]}}`

// morePokemon is a second set's product, appended to pokemonFull's.
const morePokemon = `,
{"id":"sv2-600","name":"Paldea Evolved Booster Box","setCode":"SV2","image":"x","externalLinks":{"tcgPlayerId":600}}`

// pokemonWithout500 is pokemonFull on a day the datastore lacks product 500.
var pokemonWithout500 = strings.Replace(pokemonFull,
	`{"id":"sv1-500","name":"Elite Trainer Box","setCode":"SV1","image":"x","externalLinks":{"tcgPlayerId":500},"identifiers":{"tcgplayerProductId":"500","mcmId":"88"}},`, "", 1)

// fakeStore answers with whatever answer returns at the time it is asked.
func fakeStore(id string, complete bool, answer func() []mtgban.SealedMatch) stores.Store {
	return stores.Store{IDName: id, Games: []string{"pokemon"}, Complete: complete,
		Match: func(context.Context, *matcher.Backend, func(string) string) ([]mtgban.SealedMatch, error) {
			return answer(), nil
		}}
}

// proposeArgs runs propose for pokemon on ds and data.
func proposeArgs(ds, data string, more ...string) []string {
	return append([]string{"propose", "-game", "pokemon", "-datastore", ds, "-data", data}, more...)
}

// withStores swaps the stores propose walks for the length of a test.
func withStores(t *testing.T, list []stores.Store) {
	t.Helper()
	old := storeList
	storeList = list
	t.Cleanup(func() { storeList = old })
}

// fakeStores answers mcmId by name and fails csiId. seen records the
// identifiers the backend held for product 500 when mcmId was asked.
func fakeStores(seen *map[string]string) []stores.Store {
	return []stores.Store{
		{IDName: "mcmId", Games: []string{"pokemon"}, Match: func(_ context.Context, b *matcher.Backend, _ func(string) string) ([]mtgban.SealedMatch, error) {
			co, err := b.GetUUID("sv1-500")
			if err != nil {
				return nil, err
			}
			*seen = co.Identifiers
			return []mtgban.SealedMatch{{StoreID: "77", Name: "ETB", UUID: "sv1-500", Via: mtgban.SealedByName}}, nil
		}},
		{IDName: "csiId", Games: []string{"pokemon"}, Complete: true, Match: func(context.Context, *matcher.Backend, func(string) string) ([]mtgban.SealedMatch, error) {
			return nil, errors.New("catalog down")
		}},
	}
}

// seedFailing saves csiId data the failing store must not touch: a
// proposed id on product 600, review rows (one held) and an ignore row.
func seedFailing(t *testing.T, dir string) {
	t.Helper()
	g := &idfile.Game{
		Sets:   sets{"SV2": {"Paldea Evolved Booster Box": {Identifiers: ids("tcgplayerProductId", "600", "csiId", "c-6"), Proposed: []string{"csiId"}}}},
		Ignore: []idfile.Ignored{{Store: "csiId", ID: "c-10", Name: "Sleeves", Reason: "accessory"}},
		Review: []idfile.Review{
			{Store: "csiId", ID: "c-8", Name: "Tin", Reason: "two candidates"},
			{Store: "csiId", ID: "c-9", Name: "Box", Reason: "taken back", Hold: true},
		},
	}
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
}

func TestProposeCommand(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	dir := filepath.Join(data, "pokemon")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, pokemonFull)
	var seen map[string]string
	withStores(t, fakeStores(&seen))
	seedFailing(t, dir)
	failing := snapshot(t, dir)

	var stdout, stderr bytes.Buffer
	got := run(proposeArgs(ds, data), &stdout, &stderr)
	if got != 1 {
		t.Errorf("exit %d, want 1; stderr %q", got, stderr.String())
	}
	after := snapshot(t, dir)
	for path, body := range failing {
		if after[path] != body {
			t.Errorf("the failed store's %s changed:\n%s\nwas\n%s", path, after[path], body)
		}
	}
	if !maps.Equal(seen, map[string]string{"tcgplayerProductId": "500"}) {
		t.Errorf("backend kept the datastore's store ids: %v", seen)
	}
	if !strings.Contains(stderr.String(), "csiId") || !strings.Contains(stderr.String(), "catalog down") {
		t.Errorf("failed store not named: %q", stderr.String())
	}
	if !strings.Contains(stdout.String(), "pokemon: 2 added, 0 renamed, 0 moved, 0 adopted, 0 gone") {
		t.Errorf("sync summary missing: %q", stdout.String())
	}
	if !strings.Contains(stdout.String(), "mcmId: 1 answers, 1 proposed, 0 known, 0 in review, 0 withdrawn, 0 unwritable") {
		t.Errorf("stats missing: %q", stdout.String())
	}
	g, err := idfile.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	p := g.Sets["SV1"]["Elite Trainer Box"]
	if !maps.Equal(p.Identifiers, ids("tcgplayerProductId", "500", "mcmId", "77")) || !slices.Equal(p.Proposed, []string{"mcmId"}) {
		t.Errorf("Elite Trainer Box = %+v, want mcmId 77 proposed", p)
	}
	before := snapshot(t, data)

	stdout.Reset()
	stderr.Reset()
	got = run(proposeArgs(ds, data, "-stores", "mcmId"), &stdout, &stderr)
	if got != 0 {
		t.Errorf("second run exit %d, stderr %q", got, stderr.String())
	}
	if strings.Contains(stderr.String(), "csiId") {
		t.Errorf("csiId ran: %q", stderr.String())
	}
	if !maps.Equal(before, snapshot(t, data)) {
		t.Error("second run changed files")
	}
}

func TestProposeProblemSavesNothing(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, pokemonFull)
	seedClash(t, data)
	before := snapshot(t, data)
	var seen map[string]string
	withStores(t, fakeStores(&seen)[:1])
	var stdout, stderr bytes.Buffer
	got := run(proposeArgs(ds, data), &stdout, &stderr)
	if got != 1 {
		t.Errorf("exit %d, want 1", got)
	}
	if !strings.Contains(stderr.String(), `share mcmId "9"`) {
		t.Errorf("problem not printed: %q", stderr.String())
	}
	if !maps.Equal(before, snapshot(t, data)) {
		t.Error("files changed")
	}
}

func TestProposeUnloadableDatastore(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, pokemonStore) // no cards, which the matcher refuses
	var seen map[string]string
	withStores(t, fakeStores(&seen))
	var stdout, stderr bytes.Buffer
	got := run(proposeArgs(ds, data), &stdout, &stderr)
	if got != 1 {
		t.Errorf("exit %d, want 1", got)
	}
	if !strings.Contains(stderr.String(), "loading the pokemon datastore") {
		t.Errorf("stderr %q", stderr.String())
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Errorf("data directory was created: %v", err)
	}
}

func TestProposeSkipsStoresWithoutTheGame(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, `{"data":{"game":"palworld","sealed":[{"name":"Box","setCode":"P1","externalLinks":{"tcgPlayerId":9}}]}}`)
	withStores(t, []stores.Store{fakeStore("mcmId", true, func() []mtgban.SealedMatch {
		t.Error("a store without palworld was asked")
		return nil
	})})
	var stdout, stderr bytes.Buffer
	got := run([]string{"propose", "-game", "palworld", "-datastore", ds, "-data", data}, &stdout, &stderr)
	if got != 0 {
		t.Fatalf("exit %d, stderr %q", got, stderr.String())
	}
	for _, s := range idfile.Stores {
		if strings.Contains(stdout.String()+stderr.String(), s) {
			t.Errorf("%s ran: %q %q", s, stdout.String(), stderr.String())
		}
	}
	g, err := idfile.Load(filepath.Join(data, "palworld"))
	if err != nil {
		t.Fatal(err)
	}
	if g.Sets["P1"]["Box"].Identifiers["tcgplayerProductId"] != "9" {
		t.Errorf("sets = %v, want product 9 synced", g.Sets)
	}
}

func TestProposeEmptyDatastore(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, `{"data":{"game":"pokemon","sealed":[]}}`)
	withStores(t, []stores.Store{fakeStore("mcmId", true, func() []mtgban.SealedMatch { return nil })})
	var stdout, stderr bytes.Buffer
	got := run(proposeArgs(ds, data), &stdout, &stderr)
	if got != 1 {
		t.Errorf("exit %d, want 1", got)
	}
	if !strings.Contains(stderr.String(), "the datastore lists no sealed products") {
		t.Errorf("stderr %q", stderr.String())
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Errorf("data directory was created: %v", err)
	}
}

func TestProposeUsage(t *testing.T) {
	root := t.TempDir()
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, pokemonFull)
	scg := fakeStore("scgId", true, func() []mtgban.SealedMatch { return nil })
	scg.Games = []string{"lorcana"}
	withStores(t, []stores.Store{fakeStore("mcmId", true, func() []mtgban.SealedMatch { return nil }), scg})
	for _, args := range [][]string{
		{"propose", "-game", "pokemon"},
		{"propose", "-game", "chess", "-datastore", ds},
		{"propose", "-game", "pokemon", "-datastore", ds, "-stores", "mcmId,bogusId"},
		{"propose", "-game", "pokemon", "-datastore", ds, "-stores", "scgId"},
		{"propose", "-game", "palworld", "-datastore", ds, "-stores", "mcmId"},
		{"propose", "-game", "pokemon", "-datastore", ds, "-stores", ","},
		{"propose", "-game", "pokemon", "-datastore", ds, "-stores", " "},
		{"propose", "-game", "pokemon", "-datastore", ds, "-stores", ""},
		{"propose", "-game", "pokemon", "-datastore", ds, "-stores", "tcgplayerProductId"},
		{"propose", "-game", "pokemon", "-datastore", ds, "-floor", "-1"},
		{"propose", "-game", "pokemon", "-datastore", ds, "-floor", "101"},
		{"propose", "-game", "pokemon", "-datastore", ds, "-floor", "75%"},
		{"propose", "-game", "pokemon", "-datastore", ds, "-floor", ""},
		{"propose", "-game", "pokemon", "-datastore", ds, "-allow", "scgsId"},
	} {
		var stdout, stderr bytes.Buffer
		got := run(append(args, "-data", filepath.Join(root, "data")), &stdout, &stderr)
		if got != 2 {
			t.Errorf("%v: exit %d, want 2", args, got)
		}
		if stderr.Len() == 0 {
			t.Errorf("%v: no message", args)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "data")); !os.IsNotExist(err) {
		t.Errorf("data directory was created: %v", err)
	}
}

// seedSynced saves pokemonFull's three products as a sync leaves them,
// plus 20 created products each holding an id of store.
func seedSynced(t *testing.T, dir, store string) {
	t.Helper()
	g := &idfile.Game{Sets: sets{
		"SV1": {"Booster Pack": {Identifiers: ids("tcgplayerProductId", "200")}, "Elite Trainer Box": {Identifiers: ids("tcgplayerProductId", "500")}},
		"SV2": {"Paldea Evolved Booster Box": {Identifiers: ids("tcgplayerProductId", "600")}},
	}}
	for id := 1; id <= 20; id++ {
		g.Sets["SV1"]["Made "+strconv.Itoa(id)] = idfile.Product{Identifiers: ids(store, strconv.Itoa(id))}
	}
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
}

func TestProposeShortPull(t *testing.T) {
	for _, c := range []struct {
		store    string
		complete bool
		seen     int
		floor    []string
		short    bool
	}{
		{"mcmId", true, 14, nil, true},
		{"mcmId", true, 15, nil, false},
		{"mcmId", true, 0, []string{"-floor", "0"}, false},
		{"mcmId", true, 17, []string{"-floor", "90"}, true},
		{"mcmId", true, 18, []string{"-floor", "90"}, false},
		{"csiId", false, 0, nil, false},
	} {
		t.Run(fmt.Sprintf("%s %d %v", c.store, c.seen, c.floor), func(t *testing.T) {
			root := t.TempDir()
			data := filepath.Join(root, "data")
			dir := filepath.Join(data, "pokemon")
			ds := filepath.Join(root, "ds.json")
			writeFile(t, ds, pokemonFull)
			seedSynced(t, dir, c.store)
			before := snapshot(t, dir)
			withStores(t, []stores.Store{fakeStore(c.store, c.complete, func() []mtgban.SealedMatch {
				out := []mtgban.SealedMatch{{StoreID: "999", Name: "ETB", UUID: "sv1-500", Via: mtgban.SealedByName}}
				for id := 1; id <= c.seen; id++ {
					out = append(out, mtgban.SealedMatch{StoreID: strconv.Itoa(id), Name: "Sleeves", Via: mtgban.SealedSkipped})
				}
				return out
			})})
			var stdout, stderr bytes.Buffer
			got := run(proposeArgs(ds, data, c.floor...), &stdout, &stderr)
			if !c.short {
				if got != 0 {
					t.Fatalf("exit %d, stderr %q", got, stderr.String())
				}
				g, err := idfile.Load(dir)
				if err != nil {
					t.Fatal(err)
				}
				if g.Sets["SV1"]["Elite Trainer Box"].Identifiers[c.store] != "999" {
					t.Errorf("999 not proposed on 500: %+v", g.Sets["SV1"])
				}
				return
			}
			if got != 1 {
				t.Errorf("exit %d, want 1", got)
			}
			if !strings.Contains(stderr.String(), fmt.Sprintf("%d of the 20", c.seen)) {
				t.Errorf("stderr %q does not say how many were seen", stderr.String())
			}
			if !maps.Equal(before, snapshot(t, dir)) {
				t.Error("a short pull changed the files")
			}
		})
	}
}

// A store that would take back too much changes nothing and fails the run,
// the other stores are saved, and -allow lets the named one through.
func TestProposeTooMany(t *testing.T) {
	const products = 12
	var sealed []string
	for id := 1; id <= products; id++ {
		sealed = append(sealed, fmt.Sprintf(`{"id":"sv1-%d","name":"Box %d","setCode":"SV1","image":"x","externalLinks":{"tcgPlayerId":%d}}`, id, id, id))
	}
	full := strings.Replace(pokemonFull, `"sealed":[`, `"sealed":[`+strings.Join(sealed, ",")+",", 1)
	for _, c := range []struct {
		allow []string
		code  int
		kept  int
	}{
		{nil, 1, products},
		{[]string{"-allow", "csiId"}, 1, products},
		{[]string{"-allow", "mcmId"}, 0, products - 6},
	} {
		t.Run(fmt.Sprint(c.allow), func(t *testing.T) {
			root := t.TempDir()
			data := filepath.Join(root, "data")
			dir := filepath.Join(data, "pokemon")
			ds := filepath.Join(root, "ds.json")
			writeFile(t, ds, full)
			g := &idfile.Game{Sets: sets{"SV1": {}}}
			for id := 1; id <= products; id++ {
				g.Sets["SV1"][fmt.Sprintf("Box %d", id)] = idfile.Product{
					Identifiers: ids("tcgplayerProductId", strconv.Itoa(id), "mcmId", strconv.Itoa(id)),
					Proposed:    []string{"mcmId"},
				}
			}
			if err := g.Save(dir); err != nil {
				t.Fatal(err)
			}
			withStores(t, []stores.Store{
				fakeStore("mcmId", false, func() []mtgban.SealedMatch {
					var out []mtgban.SealedMatch
					for id := 1; id <= 6; id++ {
						out = append(out, mtgban.SealedMatch{StoreID: strconv.Itoa(id), Name: "Box", Via: mtgban.SealedRefused, Reason: "no match"})
					}
					return out
				}),
				fakeStore("csiId", false, func() []mtgban.SealedMatch {
					return []mtgban.SealedMatch{{StoreID: "c1", Name: "ETB", UUID: "sv1-500", Via: mtgban.SealedByName}}
				}),
			})
			var stdout, stderr bytes.Buffer
			if got := run(proposeArgs(ds, data, c.allow...), &stdout, &stderr); got != c.code {
				t.Errorf("exit %d, want %d; stderr %q", got, c.code, stderr.String())
			}
			if tripped := strings.Contains(stderr.String(), "take back 6 of its 12"); tripped != (c.code == 1) {
				t.Errorf("stderr %q", stderr.String())
			}
			g, err := idfile.Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			kept := 0
			for _, p := range g.Sets["SV1"] {
				if p.Identifiers["mcmId"] != "" {
					kept++
				}
			}
			if kept != c.kept || len(g.Review) != products-c.kept {
				t.Errorf("%d mcmIds kept, %d in review, want %d and %d", kept, len(g.Review), c.kept, products-c.kept)
			}
			if g.Sets["SV1"]["Elite Trainer Box"].Identifiers["csiId"] != "c1" {
				t.Error("the other store's id was not saved")
			}
		})
	}
}

func TestProposeKeepsGoneProduct(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, pokemonFull)
	placed := true
	withStores(t, []stores.Store{fakeStore("mcmId", true, func() []mtgban.SealedMatch {
		if placed {
			return []mtgban.SealedMatch{{StoreID: "77", Name: "ETB", UUID: "sv1-500", Via: mtgban.SealedByName}}
		}
		return []mtgban.SealedMatch{{StoreID: "77", Name: "ETB", Via: mtgban.SealedRefused, Reason: "no product matches"}}
	})})
	var stdout, stderr bytes.Buffer
	if got := run(proposeArgs(ds, data), &stdout, &stderr); got != 0 {
		t.Fatalf("day 1 exit %d, stderr %q", got, stderr.String())
	}
	day1 := snapshot(t, data)

	writeFile(t, ds, pokemonWithout500)
	placed = false
	stdout.Reset()
	got := run(proposeArgs(ds, data), &stdout, &stderr)
	if got != 0 {
		t.Fatalf("day 2 exit %d, stderr %q", got, stderr.String())
	}
	if !strings.Contains(stdout.String(), "gone: 500") || !strings.Contains(stdout.String(), "1 known, 0 in review, 0 withdrawn") {
		t.Errorf("day 2 stdout %q", stdout.String())
	}
	if !maps.Equal(day1, snapshot(t, data)) {
		t.Error("a product gone for a day lost its proposed id")
	}

	writeFile(t, ds, pokemonFull)
	placed = true
	got = run(proposeArgs(ds, data), &stdout, &stderr)
	if got != 0 {
		t.Fatalf("day 3 exit %d, stderr %q", got, stderr.String())
	}
	if !maps.Equal(day1, snapshot(t, data)) {
		t.Error("day 3 changed the files")
	}
}

// pokemonCreated is pokemonFull publishing a product our list created.
var pokemonCreated = strings.Replace(pokemonFull, morePokemon, morePokemon+`,
{"id":"sv1-made-here","name":"Made Here","setCode":"SV1","image":"","externalLinks":{},"identifiers":{"csiId":"c-1"}}`, 1)

// A created product the datastore publishes is reached by set and name and
// can lose a proposed id; one it does not publish, like one renamed in the
// files since, keeps its proposed id.
func TestProposeCreatedProducts(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	dir := filepath.Join(data, "pokemon")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, pokemonCreated)
	save(t, data, &idfile.Game{Sets: sets{"SV1": {
		"Made Here":    {Identifiers: ids("csiId", "c-1", "mcmId", "41"), Proposed: []string{"mcmId"}},
		"Made Renamed": {Identifiers: ids("scgId", "s-1", "mcmId", "42"), Proposed: []string{"mcmId"}},
	}}})
	placed := true
	withStores(t, []stores.Store{fakeStore("mcmId", true, func() []mtgban.SealedMatch {
		out := []mtgban.SealedMatch{{StoreID: "42", Name: "Renamed", Via: mtgban.SealedRefused, Reason: "no product matches"}}
		if placed {
			return append(out, mtgban.SealedMatch{StoreID: "41", Name: "Made", UUID: "sv1-made-here", Via: mtgban.SealedByName})
		}
		return append(out, mtgban.SealedMatch{StoreID: "41", Name: "Made", UUID: "sv1-200", Via: mtgban.SealedByName})
	})})
	var stdout, stderr bytes.Buffer
	if got := run(proposeArgs(ds, data), &stdout, &stderr); got != 0 {
		t.Fatalf("day 1 exit %d, stderr %q", got, stderr.String())
	}
	if !strings.Contains(stdout.String(), "mcmId: 2 answers, 0 proposed, 2 known, 0 in review, 0 withdrawn") {
		t.Errorf("day 1 stdout %q", stdout.String())
	}
	day1 := snapshot(t, data)

	placed = false
	stdout.Reset()
	if got := run(proposeArgs(ds, data), &stdout, &stderr); got != 0 {
		t.Fatalf("day 2 exit %d, stderr %q", got, stderr.String())
	}
	if !strings.Contains(stdout.String(), "1 known, 1 in review, 1 withdrawn") {
		t.Errorf("day 2 stdout %q", stdout.String())
	}
	g, err := idfile.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(g.Sets["SV1"]["Made Here"].Identifiers, ids("csiId", "c-1")) {
		t.Errorf("41 not taken back: %+v", g.Sets["SV1"]["Made Here"])
	}
	if !maps.Equal(g.Sets["SV1"]["Made Renamed"].Identifiers, ids("scgId", "s-1", "mcmId", "42")) {
		t.Errorf("the unpublished product lost 42: %+v", g.Sets["SV1"]["Made Renamed"])
	}
	if len(g.Review) != 1 || g.Review[0].ID != "41" || !g.Review[0].Hold || g.Review[0].Name != "Made" {
		t.Errorf("review = %+v", g.Review)
	}
	if maps.Equal(day1, snapshot(t, data)) {
		t.Error("day 2 changed nothing")
	}
}

// The day TCGplayer lists a created product that the datastore, built from
// yesterday's output, still publishes too: the product is adopted, and its
// proposed id stays while both entries name it, whatever the store answers.
func TestProposeAdoptionDay(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	dir := filepath.Join(data, "pokemon")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, strings.Replace(pokemonCreated, `{"id":"sv1-200","name":"Booster Pack"`,
		`{"id":"sv1-777","name":"Made Here","setCode":"SV1","image":"x","externalLinks":{"tcgPlayerId":777}},
{"id":"sv1-200","name":"Booster Pack"`, 1))
	save(t, data, &idfile.Game{Sets: sets{"SV1": {
		"Made Here": {Identifiers: ids("csiId", "c-1", "mcmId", "41"), Proposed: []string{"mcmId"}},
	}}})
	on := "sv1-made-here"
	withStores(t, []stores.Store{fakeStore("mcmId", false, func() []mtgban.SealedMatch {
		return []mtgban.SealedMatch{{StoreID: "41", Name: "Made", UUID: on, Via: mtgban.SealedByName}}
	})})
	want := idfile.Product{Identifiers: ids("tcgplayerProductId", "777", "csiId", "c-1", "mcmId", "41"), Proposed: []string{"mcmId"}}
	for day, uuid := range []string{"sv1-made-here", "sv1-made-here", "sv1-200"} {
		on = uuid
		var stdout, stderr bytes.Buffer
		if got := run(proposeArgs(ds, data), &stdout, &stderr); got != 0 {
			t.Fatalf("day %d: exit %d, stderr %q", day+1, got, stderr.String())
		}
		if day == 0 && !strings.Contains(stdout.String(), "1 adopted") {
			t.Errorf("day 1: not adopted: %q", stdout.String())
		}
		if !strings.Contains(stdout.String(), "0 withdrawn") {
			t.Errorf("day %d: stdout %q", day+1, stdout.String())
		}
		g := load(t, dir)
		got := g.Sets["SV1"]["Made Here"]
		if !maps.Equal(got.Identifiers, want.Identifiers) || !slices.Equal(got.Proposed, want.Proposed) || len(g.Review) != 0 {
			t.Fatalf("day %d: Made Here = %+v, review %+v", day+1, got, g.Review)
		}
	}
}

// A created product never published is adopted: its proposed id stays on
// the run it is adopted, and the stores judge it from the next.
func TestProposeAdoptedThisRun(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	dir := filepath.Join(data, "pokemon")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, strings.Replace(pokemonFull, morePokemon, morePokemon+`,
{"id":"sv1-777","name":"Made Here","setCode":"SV1","image":"x","externalLinks":{"tcgPlayerId":777}}`, 1))
	save(t, data, &idfile.Game{Sets: sets{"SV1": {
		"Made Here": {Identifiers: ids("csiId", "c-1", "mcmId", "41"), Proposed: []string{"mcmId"}},
	}}})
	withStores(t, []stores.Store{fakeStore("mcmId", false, func() []mtgban.SealedMatch {
		return []mtgban.SealedMatch{{StoreID: "41", Name: "Made", UUID: "sv1-200", Via: mtgban.SealedByName}}
	})})
	for day, withdrawn := range []string{"0 withdrawn", "1 withdrawn"} {
		var stdout, stderr bytes.Buffer
		if got := run(proposeArgs(ds, data), &stdout, &stderr); got != 0 {
			t.Fatalf("day %d: exit %d, stderr %q", day+1, got, stderr.String())
		}
		if !strings.Contains(stdout.String(), withdrawn) {
			t.Errorf("day %d: stdout %q, want %s", day+1, stdout.String(), withdrawn)
		}
	}
	if id := load(t, dir).Sets["SV1"]["Made Here"].Identifiers["mcmId"]; id != "" {
		t.Errorf("day 2 kept mcmId %s", id)
	}
}

func TestProposeHeldUntilCleared(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	dir := filepath.Join(data, "pokemon")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, pokemonFull)
	on := "sv1-500"
	withStores(t, []stores.Store{fakeStore("mcmId", true, func() []mtgban.SealedMatch {
		return []mtgban.SealedMatch{{StoreID: "77", Name: "ETB", UUID: on, Via: mtgban.SealedByName}}
	})})
	var stdout, stderr bytes.Buffer
	for _, uuid := range []string{"sv1-500", "sv1-200", "sv1-500"} {
		on = uuid
		if got := run(proposeArgs(ds, data), &stdout, &stderr); got != 0 {
			t.Fatalf("on %s: exit %d, stderr %q", uuid, got, stderr.String())
		}
	}
	g, err := idfile.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Review) != 1 || !g.Review[0].Hold || g.Sets["SV1"]["Elite Trainer Box"].Identifiers["mcmId"] != "" {
		t.Fatalf("77 not held: review %+v, SV1 %+v", g.Review, g.Sets["SV1"])
	}
	g.Review = nil
	if err := g.Save(dir); err != nil {
		t.Fatal(err)
	}
	if got := run(proposeArgs(ds, data), &stdout, &stderr); got != 0 {
		t.Fatalf("after clearing: exit %d, stderr %q", got, stderr.String())
	}
	g, err = idfile.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if g.Sets["SV1"]["Elite Trainer Box"].Identifiers["mcmId"] != "77" {
		t.Fatalf("cleared 77 not proposed again: %+v", g.Sets["SV1"])
	}
}

func TestProposeRefusesStoreIDsLeft(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	ds := filepath.Join(root, "ds.json")
	// encoding/json reads "Identifiers" as identifiers; the strip does not.
	writeFile(t, ds, strings.Replace(pokemonFull, `"tcgPlayerId":200}`, `"tcgPlayerId":200},"Identifiers":{"mcmId":"66"}`, 1))
	withStores(t, []stores.Store{fakeStore("mcmId", true, func() []mtgban.SealedMatch { return nil })})
	var stdout, stderr bytes.Buffer
	got := run(proposeArgs(ds, data), &stdout, &stderr)
	if got != 1 {
		t.Errorf("exit %d, want 1", got)
	}
	if !strings.Contains(stderr.String(), "Booster Pack") || !strings.Contains(stderr.String(), "mcmId") {
		t.Errorf("stderr %q does not name the product and the store", stderr.String())
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Errorf("data directory was created: %v", err)
	}
}

// What a datastore or a store hands over that the files cannot hold is
// refused before anything is saved, or cleaned, never a failed save.
func TestProposeOddInputs(t *testing.T) {
	for name, c := range map[string]struct {
		entry, storeName string
		code             int
		want             string // in stderr, or for exit 0 in review.yaml
	}{
		"empty set code":     {`{"id":"x","name":"Odd","setCode":"","image":"x","externalLinks":{"tcgPlayerId":900}}`, "L", 1, "empty code"},
		"ids disagree":       {`{"id":"x","name":"Disagree","setCode":"SV1","image":"x","externalLinks":{"tcgPlayerId":900},"identifiers":{"tcgplayerProductId":"200"}}`, "L", 1, "Disagree"},
		"store name invalid": {"", "Caf\xe9 Box\x1b[2J", 0, "name: Caf\uFFFD Box[2J\n"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			data := filepath.Join(root, "data")
			ds := filepath.Join(root, "ds.json")
			doc := pokemonFull
			if c.entry != "" {
				doc = strings.Replace(pokemonFull, morePokemon, morePokemon+",\n"+c.entry, 1)
			}
			writeFile(t, ds, doc)
			withStores(t, []stores.Store{fakeStore("mcmId", false, func() []mtgban.SealedMatch {
				return []mtgban.SealedMatch{{StoreID: "41", Name: c.storeName, Via: mtgban.SealedRefused, Reason: "no"}}
			})})
			var stdout, stderr bytes.Buffer
			got := run(proposeArgs(ds, data), &stdout, &stderr)
			if got != c.code {
				t.Fatalf("exit %d, want %d; stderr %q", got, c.code, stderr.String())
			}
			if c.code != 0 {
				if !strings.Contains(stderr.String(), c.want) {
					t.Errorf("stderr %q lacks %q", stderr.String(), c.want)
				}
				if _, err := os.Stat(data); !os.IsNotExist(err) {
					t.Errorf("data directory was created: %v", err)
				}
				return
			}
			review, err := os.ReadFile(filepath.Join(data, "pokemon", "review.yaml"))
			if err != nil || !strings.Contains(string(review), c.want) {
				t.Errorf("review.yaml = %q, %v; want %q", review, err, c.want)
			}
		})
	}
}

func TestProposeSaveFailure(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	dir := filepath.Join(data, "pokemon")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, pokemonFull)
	// A directory where review.yaml goes makes Save fail after the set files.
	if err := os.MkdirAll(filepath.Join(dir, "review.yaml"), 0o755); err != nil {
		t.Fatal(err)
	}
	withStores(t, []stores.Store{fakeStore("mcmId", true, func() []mtgban.SealedMatch {
		return []mtgban.SealedMatch{{StoreID: "5", Name: "Tin", Via: mtgban.SealedRefused, Reason: "no product matches"}}
	})})
	var stdout, stderr bytes.Buffer
	got := run(proposeArgs(ds, data), &stdout, &stderr)
	if got != 3 {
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
	withStores(t, []stores.Store{fakeStore("mcmId", true, func() []mtgban.SealedMatch {
		return []mtgban.SealedMatch{
			{StoreID: "77", Name: "ETB", UUID: "sv1-200", Via: mtgban.SealedByName},
			{StoreID: "78", Name: "Sleeves", UUID: "sv1-500", Via: mtgban.SealedByName},
			{StoreID: "79", Name: "Japanese Box", Via: mtgban.SealedRefused, Reason: "no product matches"},
			{StoreID: "80", Name: "Paldea Box", Via: mtgban.SealedRefused, Reason: "no product matches"},
			{StoreID: "60", Name: "Paldea", UUID: "sv2-600", Via: mtgban.SealedByName},
		}
	})})
	before := snapshot(t, data)
	stdout.Reset()
	stderr.Reset()
	got = run(proposeArgs(ds, data), &stdout, &stderr)
	if got != 0 {
		t.Fatalf("propose exit %d, stderr %q", got, stderr.String())
	}
	if !strings.Contains(stdout.String(), "mcmId: 5 answers, 0 proposed, 4 known, 1 in review, 0 withdrawn") {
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

func TestProposeRefusesMagic(t *testing.T) {
	for _, args := range [][]string{
		{"propose", "-game", "magic", "-datastore", "x"},
		{"associate", "-game", "magic"},
	} {
		var stdout, stderr bytes.Buffer
		if got := run(args, &stdout, &stderr); got != 2 {
			t.Errorf("%v: exit %d, want 2", args, got)
		}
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

func TestBuildMagicUnknownProductFails(t *testing.T) {
	code, out, _, stderr := buildMagicRun(t, "code: DSK\nproducts:\n  Booster Box:\n    identifiers:\n      csiId: \"5\"\n")
	if code != 1 || out != "" {
		t.Errorf("exit %d, out %q", code, out)
	}
	if !strings.Contains(stderr, `product "Booster Box" of set "DSK" is not a sealed product of the datastore`) {
		t.Errorf("stderr %q", stderr)
	}
}
