package prices

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRead(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "retail", "CT0Sealed.json"), `{"info":{},"inventory":{
		"sv1-500":[{"price":1,"original_id":"77"},{"price":2,"original_id":"77"}],
		"sv1-200":[{"price":1}]}}`)
	write(t, filepath.Join(dir, "retail", "CTSealed.json"), `{"info":{},"inventory":{"sv1-200":[{"original_id":"8"}]}}`)
	write(t, filepath.Join(dir, "buylist", "CTSealed.json"), `{"info":{},"buylist":{"sv1-500":[{"original_id":"77"},{"original_id":"9"}]}}`)
	write(t, filepath.Join(dir, "retail", "CTSealed.json.xz"), `not json`)
	got, err := Read(dir)
	want := []Listing{{"77", "sv1-500"}, {"8", "sv1-200"}, {"9", "sv1-500"}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("Read = %v, %v, want %v", got, err, want)
	}
}

func TestReadNothing(t *testing.T) {
	got, err := Read(filepath.Join(t.TempDir(), "absent"))
	if err != nil || len(got) != 0 {
		t.Errorf("Read = %v, %v, want nothing", got, err)
	}
}

func TestReadRefuses(t *testing.T) {
	for name, content := range map[string]string{"cut short": `{"inventory":{"a":[`, "not a price file": `{"data":{}}`} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, "retail", "X.json"), content)
		if got, err := Read(dir); err == nil {
			t.Errorf("%s: read %v", name, got)
		}
	}
}
