package migrate

import (
	"testing"
	"testing/fstest"

	"github.com/krmylmz/hybrid-pm/migrations"
)

func TestLoadSortsAndValidates(t *testing.T) {
	ms, err := Load(fstest.MapFS{
		"0002_b.sql": {Data: []byte("b")},
		"0001_a.sql": {Data: []byte("a")},
		"README.md":  {Data: []byte("ignored")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 2 || ms[0].Version != 1 || ms[1].Version != 2 {
		t.Fatalf("got %+v", ms)
	}
}

func TestLoadRejectsBadNamesAndDuplicates(t *testing.T) {
	for _, fsys := range []fstest.MapFS{
		{"1_a.sql": {Data: []byte("x")}},
		{"0001_a.sql": {Data: []byte("x")}, "0001_b.sql": {Data: []byte("y")}},
	} {
		if _, err := Load(fsys); err == nil {
			t.Errorf("want error for %v", fsys)
		}
	}
}

func TestEmbeddedMigrationsLoad(t *testing.T) {
	ms, err := Load(migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) == 0 || ms[0].Version != 1 {
		t.Fatalf("got %d migrations", len(ms))
	}
}
