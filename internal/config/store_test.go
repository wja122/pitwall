package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestStorePreservesUnknownFieldsAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	initial := `{"brightness":75,"wifi_password":"keep-me","extension":{"enabled":true},"modules":{"f1_timing":{"host":"example"}}}`
	if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Update(func(d Document) error { d.Set("brightness", 42); return nil }); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	got := reopened.Snapshot()
	if got.Config().Brightness != 42 || string(got["wifi_password"]) != `"keep-me"` || string(got["extension"]) == "" || len(got.Config().Modules["f1_timing"]) == 0 {
		t.Fatalf("lost persisted values: %v", got)
	}
	// Mutating a snapshot must not mutate the store's backing bytes.
	got["brightness"][0] = '9'
	if s.Snapshot().Config().Brightness != 42 {
		t.Fatal("snapshot aliases store")
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatal("configuration is not private")
	}
}

func TestStoreFailureLeavesStateUntouched(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	fallback := filepath.Join(dir, "fallback.json")
	if err := os.WriteFile(fallback, []byte(`{"brightness":75}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path, fallback)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	} // Rename must fail even when tests run as root.
	if err := s.Update(func(d Document) error { d.Set("brightness", 15); return nil }); err == nil {
		t.Fatal("expected write failure")
	}
	if s.Snapshot().Config().Brightness != 75 {
		t.Fatal("failed save published new state")
	}
	files, _ := filepath.Glob(filepath.Join(dir, ".pitwall-config-*"))
	if len(files) != 0 {
		t.Fatal("temporary file leaked")
	}
}

func TestConcurrentStoreUpdates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	_ = os.WriteFile(path, []byte(`{}`), 0600)
	s, _ := Open(path, "")
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.Update(func(d Document) error {
				var count int
				_ = json.Unmarshal(d["count"], &count)
				d.Set("count", count+1)
				return nil
			}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if string(s.Snapshot()["count"]) != "12" {
		t.Fatal("lost concurrent updates")
	}
}
