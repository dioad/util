package util

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// assertFile checks a file's content and permissions.
func assertFile(t *testing.T, path, content string, perm os.FileMode) {
	t.Helper()

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, content, string(data))

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, perm, info.Mode().Perm())
}

// assertEntries checks that dir holds only the named entries, so that no
// temporary files have been left behind.
func assertEntries(t *testing.T, dir string, names ...string) {
	t.Helper()

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)

	got := make([]string, 0, len(entries))
	for _, e := range entries {
		got = append(got, e.Name())
	}
	assert.ElementsMatch(t, names, got)
}

func TestWriteFileAtomic(t *testing.T) {
	t.Run("creates and replaces", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "file")

		require.NoError(t, WriteFileAtomic(path, []byte("first"), 0640))
		assertFile(t, path, "first", 0640)

		require.NoError(t, WriteFileAtomic(path, []byte("second"), 0600))
		assertFile(t, path, "second", 0600)
		assertEntries(t, dir, "file")
	})

	t.Run("long file name", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), strings.Repeat("a", 250))

		require.NoError(t, WriteFileAtomic(path, []byte("data"), 0600))
		assertFile(t, path, "data", 0600)
	})

	t.Run("long name split inside a character", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), strings.Repeat("a", maxTempPrefix-1)+"é")

		require.NoError(t, WriteFileAtomic(path, []byte("data"), 0600))
		assertFile(t, path, "data", 0600)
	})

	t.Run("empty path", func(t *testing.T) {
		assert.ErrorIs(t, WriteFileAtomic("", nil, 0600), ErrEmptyPath)
	})

	t.Run("missing directory", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "missing", "file")

		assert.ErrorIs(t, WriteFileAtomic(path, nil, 0600), os.ErrNotExist)
	})

	t.Run("failed rename removes temporary file", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.Mkdir(filepath.Join(dir, "target"), 0750))

		require.Error(t, WriteFileAtomic(filepath.Join(dir, "target"), []byte("data"), 0600))
		assertEntries(t, dir, "target")
	})
}

func TestWriteFileAtomicFunc(t *testing.T) {
	errWrite := errors.New("write failed")

	t.Run("error leaves existing file", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "file")
		require.NoError(t, WriteFileAtomic(path, []byte("original"), 0600))

		err := WriteFileAtomicFunc(path, 0600, func(w io.Writer) error {
			_, _ = io.WriteString(w, "partial")
			return errWrite
		})

		assert.ErrorIs(t, err, errWrite)
		assertFile(t, path, "original", 0600)
		assertEntries(t, dir, "file")
	})

	t.Run("panic removes temporary file", func(t *testing.T) {
		dir := t.TempDir()

		assert.Panics(t, func() {
			_ = WriteFileAtomicFunc(filepath.Join(dir, "file"), 0600, func(io.Writer) error {
				panic("boom")
			})
		})
		assertEntries(t, dir)
	})
}

func TestWriteFilesAtomic(t *testing.T) {
	t.Run("replaces all", func(t *testing.T) {
		dir := t.TempDir()
		a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")

		require.NoError(t, WriteFilesAtomic(0644,
			AtomicFile{Path: a, Data: []byte("A")},
			AtomicFile{Path: b, Data: []byte("B")},
		))

		assertFile(t, a, "A", 0644)
		assertFile(t, b, "B", 0644)
		assertEntries(t, dir, "a", "b")
	})

	t.Run("replaces none if a write fails", func(t *testing.T) {
		dir := t.TempDir()
		a := filepath.Join(dir, "a")
		require.NoError(t, WriteFileAtomic(a, []byte("original"), 0600))

		err := WriteFilesAtomic(0600,
			AtomicFile{Path: a, Data: []byte("new")},
			AtomicFile{Path: filepath.Join(dir, "missing", "b")},
		)

		require.Error(t, err)
		assertFile(t, a, "original", 0600)
		assertEntries(t, dir, "a")
	})

	t.Run("failed rename removes remaining temporary files", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.Mkdir(filepath.Join(dir, "b"), 0750))

		err := WriteFilesAtomic(0600,
			AtomicFile{Path: filepath.Join(dir, "a")},
			AtomicFile{Path: filepath.Join(dir, "b")},
			AtomicFile{Path: filepath.Join(dir, "c")},
		)

		require.Error(t, err)
		assertEntries(t, dir, "a", "b")
	})

	t.Run("no files", func(t *testing.T) {
		assert.ErrorIs(t, WriteFilesAtomic(0600), ErrNoFilesSpecified)
	})
}

func TestSaveStructToFileAtomic(t *testing.T) {
	t.Run("failed encode leaves existing file", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.json")
		require.NoError(t, WriteFileAtomic(path, []byte("original"), 0600))

		err := SaveStructToFile(&struct{ C chan int }{}, path)

		require.Error(t, err)
		assertFile(t, path, "original", 0600)
		assertEntries(t, dir, "config.json")
	})

	t.Run("keeps existing permissions", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.json")
		require.NoError(t, WriteFileAtomic(path, nil, 0640))

		require.NoError(t, SaveStructToFile(&TestConfig{Name: "n"}, path))
		assertFile(t, path, "{\"name\":\"n\",\"value\":0}\n", 0640)
	})

	for _, exists := range []bool{true, false} {
		t.Run(fmt.Sprintf("follows symlink, target exists %t", exists), func(t *testing.T) {
			dir := t.TempDir()
			target, link := filepath.Join(dir, "target.json"), filepath.Join(dir, "link.json")
			if exists {
				require.NoError(t, WriteFileAtomic(target, nil, 0600))
			}
			require.NoError(t, os.Symlink("target.json", link))

			require.NoError(t, SaveStructToFile(&TestConfig{Name: "n"}, link))

			assertFile(t, target, "{\"name\":\"n\",\"value\":0}\n", 0600)
			info, err := os.Lstat(link)
			require.NoError(t, err)
			assert.NotZero(t, info.Mode()&os.ModeSymlink)
		})
	}

	t.Run("symlink loop", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "loop.json")
		require.NoError(t, os.Symlink("loop.json", path))

		assert.Error(t, SaveStructToFile(&TestConfig{}, path))
	})
}

func ExampleWriteFileAtomic() {
	dir, err := os.MkdirTemp("", "example")
	if err != nil {
		return
	}
	defer func() { _ = os.RemoveAll(dir) }()

	path := filepath.Join(dir, "greeting.txt")
	if err := WriteFileAtomic(path, []byte("hello"), 0600); err != nil {
		return
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	fmt.Println(string(data))
	// Output: hello
}
