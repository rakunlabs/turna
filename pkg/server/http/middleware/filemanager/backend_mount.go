package filemanager

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"time"
)

var (
	errReadOnly = fmt.Errorf("storage is read-only: %w", fs.ErrPermission)
	errTopLevel = fmt.Errorf("the top level holds only the storages: %w", fs.ErrPermission)
)

// Storage is one place of a file manager with several storages. It shows up
// as a top level folder named Name.
type Storage struct {
	// Name is the top level folder of this storage. Required and unique.
	Name string `cfg:"name"`
	// Backend is "os" (default) for the local Path or "gcs" for a bucket.
	Backend string `cfg:"backend"`
	// Path is the directory to manage with the "os" backend.
	Path string `cfg:"path"`
	// GCS configures the "gcs" backend.
	GCS GCS `cfg:"gcs"`
	// ReadOnly disables every write operation in this storage.
	ReadOnly bool `cfg:"read_only"`
	// ETag overrides the file manager's ETag for this storage.
	ETag string `cfg:"etag"`
	// ETagRules are checked before the file manager's rules; patterns are
	// relative to the storage.
	ETagRules []ETagRule `cfg:"etag_rules"`
}

type mount struct {
	Storage

	store backend
}

// mountBackend puts several backends side by side: the root lists them as
// folders and every other name starts with the storage name.
type mountBackend struct {
	mounts []*mount
	byName map[string]*mount
}

func newMountBackend(mounts []*mount) *mountBackend {
	b := &mountBackend{mounts: mounts, byName: make(map[string]*mount, len(mounts))}
	for _, m := range mounts {
		b.byName[m.Name] = m
	}

	return b
}

// resolve splits name into its storage and the name inside it. The root
// returns a nil mount.
func (b *mountBackend) resolve(name string) (*mount, string, error) {
	if name == "." {
		return nil, ".", nil
	}

	first, rest, _ := strings.Cut(name, "/")

	m := b.byName[first]
	if m == nil {
		return nil, "", fs.ErrNotExist
	}

	if rest == "" {
		rest = "."
	}

	return m, rest, nil
}

// writable resolves a name that is about to change; storages themselves
// cannot be created, removed or renamed.
func (b *mountBackend) writable(name string) (*mount, string, error) {
	if !strings.Contains(name, "/") {
		return nil, "", errTopLevel
	}

	m, sub, err := b.resolve(name)
	if err != nil {
		return nil, "", err
	}

	if m.ReadOnly {
		return nil, "", errReadOnly
	}

	return m, sub, nil
}

func (b *mountBackend) Open(ctx context.Context, name string) (io.ReadSeekCloser, fs.FileInfo, error) {
	m, sub, err := b.resolve(name)
	if err != nil {
		return nil, nil, err
	}

	if m == nil {
		return emptyFile{strings.NewReader("")}, rootInfo{}, nil
	}

	f, info, err := m.store.Open(ctx, sub)
	if err != nil {
		return nil, nil, err
	}

	if sub == "." {
		info = mountInfo{FileInfo: info, mount: m}
	}

	return f, info, nil
}

func (b *mountBackend) Stat(ctx context.Context, name string) (fs.FileInfo, error) {
	return b.stat(ctx, name, false)
}

func (b *mountBackend) Lstat(ctx context.Context, name string) (fs.FileInfo, error) {
	return b.stat(ctx, name, true)
}

func (b *mountBackend) stat(ctx context.Context, name string, link bool) (fs.FileInfo, error) {
	m, sub, err := b.resolve(name)
	if err != nil {
		return nil, err
	}

	if m == nil {
		return rootInfo{}, nil
	}

	var info fs.FileInfo
	if link {
		info, err = m.store.Lstat(ctx, sub)
	} else {
		info, err = m.store.Stat(ctx, sub)
	}

	if err != nil {
		return nil, err
	}

	if sub == "." {
		info = mountInfo{FileInfo: info, mount: m}
	}

	return info, nil
}

func (b *mountBackend) ReadDir(ctx context.Context, name string) ([]fs.FileInfo, error) {
	m, sub, err := b.resolve(name)
	if err != nil {
		return nil, err
	}

	if m != nil {
		return m.store.ReadDir(ctx, sub)
	}

	infos := make([]fs.FileInfo, 0, len(b.mounts))
	for _, m := range b.mounts {
		infos = append(infos, mountInfo{FileInfo: rootInfo{}, mount: m})
	}

	return infos, nil
}

func (b *mountBackend) WriteFile(ctx context.Context, name string, body io.Reader) error {
	m, sub, err := b.writable(name)
	if err != nil {
		return err
	}

	return m.store.WriteFile(ctx, sub, body)
}

func (b *mountBackend) MkdirAll(ctx context.Context, name string) error {
	m, sub, err := b.writable(name)
	if err != nil {
		return err
	}

	return m.store.MkdirAll(ctx, sub)
}

func (b *mountBackend) RemoveAll(ctx context.Context, name string) error {
	m, sub, err := b.writable(name)
	if err != nil {
		return err
	}

	return m.store.RemoveAll(ctx, sub)
}

func (b *mountBackend) Rename(ctx context.Context, from, to string) error {
	fromMount, fromSub, err := b.writable(from)
	if err != nil {
		return err
	}

	toMount, toSub, err := b.writable(to)
	if err != nil {
		return err
	}

	if fromMount == toMount {
		return fromMount.store.Rename(ctx, fromSub, toSub)
	}

	if err := copyTree(ctx, fromMount.store, fromSub, toMount.store, toSub); err != nil {
		return err
	}

	return fromMount.store.RemoveAll(ctx, fromSub)
}

// copyTree copies a file or a folder with everything below it to another backend.
func copyTree(ctx context.Context, src backend, from string, dst backend, to string) error {
	info, err := src.Stat(ctx, from)
	if err != nil {
		return err
	}

	if !info.IsDir() {
		f, _, err := src.Open(ctx, from)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()

		return dst.WriteFile(ctx, to, f)
	}

	if err := dst.MkdirAll(ctx, to); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}

	infos, err := src.ReadDir(ctx, from)
	if err != nil {
		return err
	}

	for _, child := range infos {
		if err := copyTree(ctx, src, path.Join(from, child.Name()), dst, path.Join(to, child.Name())); err != nil {
			return err
		}
	}

	return nil
}

type rootInfo struct{}

func (rootInfo) Name() string       { return "." }
func (rootInfo) Size() int64        { return 0 }
func (rootInfo) ModTime() time.Time { return time.Time{} }
func (rootInfo) IsDir() bool        { return true }
func (rootInfo) Sys() any           { return nil }
func (rootInfo) Mode() fs.FileMode  { return fs.ModeDir | 0o755 }

// mountInfo is the top level folder of a storage.
type mountInfo struct {
	fs.FileInfo

	mount *mount
}

func (i mountInfo) Name() string { return i.mount.Name }
