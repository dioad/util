package util

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unicode/utf8"
)

// maxTempPrefix bounds how much of the target's name is reused in the name of
// its temporary file, so that long names stay within filesystem limits.
const maxTempPrefix = 128

// AtomicFile is a file to be written by WriteFilesAtomic.
type AtomicFile struct {
	Path string // Path is the file to replace.
	Data []byte // Data is its new content.
}

// WriteFileAtomic atomically replaces the file at path with data. The file's
// permissions are set to exactly perm, regardless of the umask. See
// WriteFileAtomicFunc for how paths are treated and what durability it offers.
//
// Example:
//
//	err := util.WriteFileAtomic("/etc/app/token", token, 0600)
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	return WriteFileAtomicFunc(path, perm, writeBytes(data))
}

// WriteFileAtomicFunc atomically replaces the file at path with whatever write
// produces. The file's permissions are set to exactly perm, regardless of the
// umask. If write returns an error, or any write to w fails, the file at path
// is left as it was. w must not be used after write returns.
//
// The new content is written to a temporary file in the target's directory,
// synced, and renamed over the target, so a failed write never leaves a
// truncated or partly written file behind.
//
// The parent directory is then synced so that the rename itself survives a
// crash. This is skipped on Windows and on filesystems that do not support it,
// and when the directory cannot be opened for reading. Any other sync failure
// is returned, although by then the new file is already in place.
//
// The path is used as given, as with os.WriteFile: ~ and environment variables
// are not expanded and missing directories are not created. The target is
// replaced by a new file, so its ownership and hard links are not carried over,
// a symbolic link at path is replaced rather than followed, and a read-only
// target is overwritten if its directory is writable.
//
// Example:
//
//	err := util.WriteFileAtomicFunc("report.json", 0644, func(w io.Writer) error {
//	    return json.NewEncoder(w).Encode(report)
//	})
func WriteFileAtomicFunc(path string, perm os.FileMode, write func(w io.Writer) error) error {
	temp, err := writeTempFile(path, perm, write)
	if err != nil {
		return err
	}

	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("failed to replace %s: %w", path, err)
	}

	return syncDir(filepath.Dir(path))
}

// WriteFilesAtomic replaces several files, each with permissions perm. Every
// file is first written to a temporary file, and nothing is replaced unless all
// of those writes succeed. The files are then renamed into place in order.
//
// Each file is replaced atomically, but the group as a whole is not: if a
// rename fails, or the process stops part way, the earlier files have already
// been replaced and the later ones have not. See WriteFileAtomicFunc for how
// paths are treated and what durability it offers.
//
// Example:
//
//	err := util.WriteFilesAtomic(0644,
//	    util.AtomicFile{Path: "manifest.json", Data: manifest},
//	    util.AtomicFile{Path: "manifest.json.sig", Data: signature},
//	)
func WriteFilesAtomic(perm os.FileMode, files ...AtomicFile) error {
	if len(files) == 0 {
		return ErrNoFilesSpecified
	}

	temps := make([]string, 0, len(files))
	renamed := 0
	defer func() {
		for _, temp := range temps[renamed:] {
			_ = os.Remove(temp)
		}
	}()

	for _, file := range files {
		temp, err := writeTempFile(file.Path, perm, writeBytes(file.Data))
		if err != nil {
			return err
		}
		temps = append(temps, temp)
	}

	for i, file := range files {
		if err := os.Rename(temps[i], file.Path); err != nil {
			return fmt.Errorf("failed to replace %s: %w", file.Path, err)
		}
		renamed++
	}

	for _, file := range files {
		if err := syncDir(filepath.Dir(file.Path)); err != nil {
			return err
		}
	}

	return nil
}

// writeBytes returns a write function that writes data.
func writeBytes(data []byte) func(io.Writer) error {
	return func(w io.Writer) error {
		_, err := io.Copy(w, bytes.NewReader(data))
		return err
	}
}

// errWriter records the first error returned by the underlying writer, so that
// a failed write is noticed even if the caller ignores it.
type errWriter struct {
	w   io.Writer
	err error
}

// Write implements io.Writer.
func (e *errWriter) Write(p []byte) (int, error) {
	n, err := e.w.Write(p)
	if err != nil && e.err == nil {
		e.err = err
	}
	return n, err
}

// tempPrefix shortens name to at most maxTempPrefix bytes without splitting a
// character, as some filesystems reject names that are not valid UTF-8.
func tempPrefix(name string) string {
	if len(name) <= maxTempPrefix {
		return name
	}

	n := maxTempPrefix
	for n > 0 && !utf8.RuneStart(name[n]) {
		n--
	}
	return name[:n]
}

// writeTempFile writes a synced temporary file beside path and returns its
// name. The temporary file is removed if it cannot be completed.
func writeTempFile(path string, perm os.FileMode, write func(io.Writer) error) (name string, err error) {
	if path == "" {
		return "", fmt.Errorf("%w: cannot write a file with an empty path", ErrEmptyPath)
	}

	f, err := os.CreateTemp(filepath.Dir(path), "."+tempPrefix(filepath.Base(path))+".tmp-*")
	if err != nil {
		return "", fmt.Errorf("failed to create temporary file for %s: %w", path, err)
	}

	complete := false
	// Deferred so that the temporary file is also removed if write panics.
	defer func() {
		if !complete {
			_ = f.Close()
			_ = os.Remove(f.Name())
		}
	}()

	w := &errWriter{w: f}
	err = write(w)
	if err == nil {
		err = w.err
	}
	if err == nil {
		err = f.Chmod(perm)
	}
	if err == nil {
		err = f.Sync()
	}
	if err == nil {
		err = f.Close()
	}
	if err != nil {
		return "", fmt.Errorf("failed to write %s: %w", path, err)
	}

	complete = true
	return f.Name(), nil
}

// syncDir flushes a directory, making renames within it durable.
func syncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}

	d, err := os.Open(dir) // #nosec G304 -- parent directory of a file just written
	if errors.Is(err, fs.ErrPermission) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("file replaced, but failed to open directory %s to sync it: %w", dir, err)
	}
	defer func() { _ = d.Close() }()

	err = d.Sync()
	if err != nil && !errors.Is(err, errors.ErrUnsupported) && !errors.Is(err, syscall.EINVAL) {
		return fmt.Errorf("file replaced, but failed to sync directory %s: %w", dir, err)
	}

	return nil
}
