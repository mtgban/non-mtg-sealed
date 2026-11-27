package main

import (
	"bytes"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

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
			if !strings.Contains(stderr.String(), "validate") || !strings.Contains(stderr.String(), "build") {
				t.Errorf("usage does not name both commands: %q", stderr.String())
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

// seedClash saves a pokemon game where two products share one mcmId.
func seedClash(t *testing.T, data string) {
	t.Helper()
	g := &idfile.Game{Sets: map[string][]idfile.Entry{"SV1": {
		{TCGplayerProductID: 1, Name: "One", Identifiers: map[string][]string{"mcmId": {"9"}}},
		{TCGplayerProductID: 2, Name: "Two", Identifiers: map[string][]string{"mcmId": {"9"}}},
	}}}
	if err := g.Save(filepath.Join(data, "pokemon")); err != nil {
		t.Fatal(err)
	}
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
	if !strings.Contains(stdout.String(), "pokemon: 2 added, 0 renamed, 0 moved, 0 gone") {
		t.Errorf("summary missing: %q", stdout.String())
	}
	g, err := idfile.Load(filepath.Join(data, "pokemon"))
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Sets["SV1"]) != 2 {
		t.Errorf("SV1 entries = %v, want 2", g.Sets["SV1"])
	}
}

func TestValidateReportsGone(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, pokemonStore)
	seed := &idfile.Game{Sets: map[string][]idfile.Entry{"SV1": {{TCGplayerProductID: 77, Name: "Old"}}}}
	if err := seed.Save(filepath.Join(data, "pokemon")); err != nil {
		t.Fatal(err)
	}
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
	if !strings.Contains(stderr.String(), `products 1, 2 share mcmId "9"`) {
		t.Errorf("problem does not name both products: %q", stderr.String())
	}
	if !maps.Equal(before, snapshot(t, data)) {
		t.Error("files changed")
	}
}

func TestValidateNoDatastore(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	g := &idfile.Game{Sets: map[string][]idfile.Entry{"SV1": {{TCGplayerProductID: 5, Name: "Five", Identifiers: map[string][]string{"mcmId": {"3"}}}}}}
	if err := g.Save(filepath.Join(data, "pokemon")); err != nil {
		t.Fatal(err)
	}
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
	g := &idfile.Game{Sets: map[string][]idfile.Entry{"SV1": {{TCGplayerProductID: 5, Name: "Five", Identifiers: map[string][]string{"mcmId": {"3"}}}}}}
	if err := g.Save(filepath.Join(data, "pokemon")); err != nil {
		t.Fatal(err)
	}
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
	seed := &idfile.Game{Sets: map[string][]idfile.Entry{"SV1": {{TCGplayerProductID: 77, Name: "Old"}}}}
	if err := seed.Save(filepath.Join(data, "pokemon")); err != nil {
		t.Fatal(err)
	}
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

func TestValidateRefusesUnreadableSetCode(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	ds := filepath.Join(root, "ds.json")
	writeFile(t, ds, `{"data":{"game":"pokemon","sealed":[{"name":"Box","setCode":"ST #2","externalLinks":{"tcgPlayerId":9}}]}}`)
	seed := &idfile.Game{Sets: map[string][]idfile.Entry{"SV1": {{TCGplayerProductID: 77, Name: "Old"}}}}
	if err := seed.Save(filepath.Join(data, "pokemon")); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, data)
	var stdout, stderr bytes.Buffer
	if got := run([]string{"validate", "-game", "pokemon", "-datastore", ds, "-data", data}, &stdout, &stderr); got != 1 {
		t.Errorf("exit %d, want 1", got)
	}
	if !strings.Contains(stderr.String(), `"ST #2"`) {
		t.Errorf("stderr %q", stderr.String())
	}
	if !maps.Equal(before, snapshot(t, data)) {
		t.Error("files changed")
	}
}
