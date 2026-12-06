	
package migrations

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestSplitSections(t *testing.T) {
	content := "-- +goose Up\nCREATE TABLE a (id int);\n\n-- +goose Down\nDROP TABLE a;\n"
	up, err := Up(content)
	if err != nil || up != "CREATE TABLE a (id int);" {
		t.Fatalf("up: %q %v", up, err)
	}
	down, err := Down(content)
	if err != nil || down != "DROP TABLE a;" {
		t.Fatalf("down: %q %v", down, err)
	}
}

func TestRejectsMissingSections(t *testing.T) {
	if _, err := Up("SELECT 1;"); err == nil {
		t.Fatal("expected error for missing Up")
	}
	if _, err := Down("-- +goose Up\nSELECT 1;"); err == nil {
		t.Fatal("expected error for missing Down")
	}
	if _, err := Up("-- +goose Up\n-- +goose Down\nSELECT 1;"); err == nil {
		t.Fatal("expected error for empty Up")
	}
}

func TestFilesAreSorted(t *testing.T) {
	fsys := fstest.MapFS{"0002_b.sql": {}, "0001_a.sql": {}, "notes.txt": {}}
	names, err := Files(fsys)
	if err != nil || strings.Join(names, ",") != "0001_a.sql,0002_b.sql" {
		t.Fatalf("got %v %v", names, err)
	}
	if Version("0001_a.sql") != "0001_a" {
		t.Fatal("unexpected version")
	}
}

func TestEmbeddedMigrationsAreValid(t *testing.T) {
	names, err := Files(FS)
	if err != nil || len(names) == 0 {
		t.Fatalf("no migrations: %v", err)
	}
	for _, name := range names {
		data, err := FS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		up, err := Up(string(data))
		if err != nil || strings.Contains(up, "DROP TABLE") {
			t.Errorf("%s: invalid Up section: %v", name, err)
		}
		if _, err := Down(string(data)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}