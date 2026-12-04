package filemanager

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/fsouza/fake-gcs-server/fakestorage"
)

func newMultiHandler(t *testing.T) (http.Handler, string, string) {
	t.Helper()

	a, b := t.TempDir(), t.TempDir()

	m := &FileManager{Storages: []Storage{
		{Name: "a", Path: a},
		{Name: "b", Path: b},
		{Name: "ro", Path: b, ReadOnly: true, ETag: etagStrong},
	}}

	mw, err := m.Middleware()
	if err != nil {
		t.Fatal(err)
	}

	return mw(nil), a, b
}

func TestStoragesList(t *testing.T) {
	h, a, _ := newMultiHandler(t)

	if err := os.WriteFile(filepath.Join(a, "x.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	rec := do(h, http.MethodGet, "/api/list?path=/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}

	var res struct {
		Entries []entry `json:"entries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}

	if len(res.Entries) != 3 || res.Entries[0].Path != "/a" || !res.Entries[0].Dir {
		t.Fatalf("entries = %+v", res.Entries)
	}

	if rec := do(h, http.MethodGet, "/raw/a/x.txt", nil); rec.Body.String() != "x" {
		t.Fatalf("raw = %d %q", rec.Code, rec.Body.String())
	}

	if rec := do(h, http.MethodGet, "/raw/missing/x.txt", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown storage = %d", rec.Code)
	}

	rec = do(h, http.MethodGet, "/api/info", nil)

	var info infoResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}

	if len(info.Storages) != 3 || !info.Storages[2].ReadOnly || info.Storages[0].Backend != backendOS {
		t.Fatalf("info = %+v", info)
	}
}

func TestStoragesWrite(t *testing.T) {
	h, a, b := newMultiHandler(t)

	if rec := do(h, http.MethodPut, "/api/file?path=/a/dir/f.txt", []byte("hi")); rec.Code != http.StatusOK {
		t.Fatalf("write = %d %s", rec.Code, rec.Body.String())
	}

	if v, _ := os.ReadFile(filepath.Join(a, "dir", "f.txt")); string(v) != "hi" {
		t.Fatalf("file = %q", v)
	}

	// top level holds only the storages
	if rec := do(h, http.MethodPut, "/api/file?path=/top.txt", []byte("x")); rec.Code != http.StatusForbidden {
		t.Fatalf("top level write = %d", rec.Code)
	}

	if rec := do(h, http.MethodDelete, "/api/file?path=/a", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("delete storage = %d", rec.Code)
	}

	if rec := do(h, http.MethodPut, "/api/file?path=/ro/f.txt", []byte("x")); rec.Code != http.StatusForbidden {
		t.Fatalf("read-only write = %d", rec.Code)
	}

	// moving across storages copies and removes
	body := []byte(`{"from":"/a/dir","to":"/b/moved"}`)
	if rec := do(h, http.MethodPost, "/api/move", body, "Content-Type", "application/json"); rec.Code != http.StatusOK {
		t.Fatalf("move = %d %s", rec.Code, rec.Body.String())
	}

	if v, _ := os.ReadFile(filepath.Join(b, "moved", "f.txt")); string(v) != "hi" {
		t.Fatalf("moved file = %q", v)
	}

	if _, err := os.Stat(filepath.Join(a, "dir")); !os.IsNotExist(err) {
		t.Fatalf("source still there: %v", err)
	}

	// the read-only storage shares the directory, reads work with its own etag mode
	rec := do(h, http.MethodGet, "/raw/ro/moved/f.txt", nil)
	if rec.Body.String() != "hi" || rec.Header().Get("ETag")[0] != '"' {
		t.Fatalf("read-only read = %q etag %q", rec.Body.String(), rec.Header().Get("ETag"))
	}

	body = []byte(`{"from":"/b/moved/f.txt","to":"/ro/f.txt"}`)
	if rec := do(h, http.MethodPost, "/api/move", body, "Content-Type", "application/json"); rec.Code != http.StatusForbidden {
		t.Fatalf("move into read-only = %d", rec.Code)
	}
}

func TestStoragesGCSAndOS(t *testing.T) {
	server := fakestorage.NewServer(nil)
	t.Cleanup(server.Stop)
	server.CreateBucketWithOpts(fakestorage.CreateBucketOpts{Name: "one"})
	server.CreateBucketWithOpts(fakestorage.CreateBucketOpts{Name: "two"})

	client := server.Client()
	dir := t.TempDir()

	m := &FileManager{}
	m.store = newMountBackend([]*mount{
		{Storage: Storage{Name: "one", Backend: backendGCS, GCS: GCS{Bucket: "one"}}, store: newGCSBackend(client.Bucket("one"), "")},
		{Storage: Storage{Name: "two", Backend: backendGCS, GCS: GCS{Bucket: "two"}}, store: newGCSBackend(client.Bucket("two"), "p")},
		{Storage: Storage{Name: "disk", Path: dir}, store: mustOS(t, dir)},
	})

	mw, err := m.Middleware()
	if err != nil {
		t.Fatal(err)
	}

	h := mw(nil)

	if rec := do(h, http.MethodPut, "/api/file?path=/one/a/b.json", []byte(`{}`)); rec.Code != http.StatusOK {
		t.Fatalf("write = %d %s", rec.Code, rec.Body.String())
	}

	body := []byte(`{"from":"/one/a","to":"/two/c"}`)
	if rec := do(h, http.MethodPost, "/api/move", body, "Content-Type", "application/json"); rec.Code != http.StatusOK {
		t.Fatalf("bucket move = %d %s", rec.Code, rec.Body.String())
	}

	if v, ok := readObject(t, client.Bucket("two"), "p/c/b.json"); !ok || v != `{}` {
		t.Fatalf("object = %q %v", v, ok)
	}

	if _, ok := readObject(t, client.Bucket("one"), "a/b.json"); ok {
		t.Fatal("source object still there")
	}

	body = []byte(`{"from":"/two/c/b.json","to":"/disk/b.json"}`)
	if rec := do(h, http.MethodPost, "/api/move", body, "Content-Type", "application/json"); rec.Code != http.StatusOK {
		t.Fatalf("bucket to disk = %d %s", rec.Code, rec.Body.String())
	}

	if v, _ := os.ReadFile(filepath.Join(dir, "b.json")); string(v) != `{}` {
		t.Fatalf("disk file = %q", v)
	}
}

func TestStoragesConfig(t *testing.T) {
	cases := []*FileManager{
		{Storages: []Storage{{Name: "", Path: t.TempDir()}}},
		{Storages: []Storage{{Name: "a/b", Path: t.TempDir()}}},
		{Storages: []Storage{{Name: "a", Path: t.TempDir()}, {Name: "a", Path: t.TempDir()}}},
		{Storages: []Storage{{Name: "a"}}},
		{Storages: []Storage{{Name: "a", Path: t.TempDir(), ETag: "nope"}}},
		{Path: t.TempDir(), Storages: []Storage{{Name: "a", Path: t.TempDir()}}},
	}

	for i, m := range cases {
		if _, err := m.Middleware(); err == nil {
			t.Fatalf("case %d accepted", i)
		}
	}
}

func mustOS(t *testing.T, dir string) backend {
	t.Helper()

	b, err := newOSBackend(dir)
	if err != nil {
		t.Fatal(err)
	}

	return b
}
