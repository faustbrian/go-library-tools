// Package repositoryfile admits bounded caller-owned filesystem inputs.
// Read rejects symlinked below-root components and checks opened identity;
// OpenContext preserves ordinary Stat/Open semantics and OpenRootContext borrows
// os.Root confinement. These are intentionally different entry points, requiring
// a stable trusted filesystem and cooperative I/O, not an atomic source snapshot.
// Returned handles belong to callers; no background worker or cgo is added.
package repositoryfile

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
)

var (
	// ErrUnsafePath identifies an absolute, escaping, or symlinked path.
	ErrUnsafePath = errors.New("unsafe repository path")
	// ErrNotRegular identifies a file type that is not a regular file.
	ErrNotRegular = errors.New("repository file is not regular")
	// ErrTooLarge identifies input that exceeds its declared bound.
	ErrTooLarge = errors.New("repository file exceeds maximum size")
)

// Read returns at most maximum bytes from a regular file below root. Every
// existing path component must be a real directory or file, never a symlink.
// maximum must be nonnegative and leave room for a one-byte look-ahead in int64.
// Zero admits only empty regular files; path validation and opened-file checks
// still apply. Negative and unsupported limits return ErrTooLarge before
// filesystem acquisition.
func Read(root, relative string, maximum int64) ([]byte, error) {
	return read(root, relative, maximum, operatingSystem{})
}

// ValidateDirectory verifies that relative identifies a real directory below
// root and that no existing path component is a symlink.
func ValidateDirectory(root, relative string) error {
	_, info, err := inspectPath(root, relative, operatingSystem{})
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: %s", ErrNotRegular, relative)
	}
	return nil
}

// ValidateRegularFile verifies that relative identifies a real regular file
// below root and that no existing path component is a symlink.
func ValidateRegularFile(root, relative string) error {
	_, err := InspectRegularFile(root, relative)
	return err
}

// InspectRegularFile returns metadata for a real regular file below root after
// rejecting symlinked path components. The snapshot is for pre-read admission;
// Read independently rechecks the path and opened-file identity before reading.
func InspectRegularFile(root, relative string) (os.FileInfo, error) {
	_, info, err := inspectPath(root, relative, operatingSystem{})
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s", ErrNotRegular, relative)
	}
	return info, nil
}

type fileSystem interface {
	Lstat(string) (os.FileInfo, error)
	Open(string) (file, error)
}

type file interface {
	io.Reader
	Stat() (os.FileInfo, error)
	Close() error
}

type operatingSystem struct{}

func (operatingSystem) Lstat(name string) (os.FileInfo, error) {
	return os.Lstat(name)
}

func (operatingSystem) Open(name string) (file, error) {
	// #nosec G304 -- read validates containment, regularity, and same-file identity before consuming content
	return os.Open(name)
}

// noCancellation is the checkpoint for Read, which has no caller context.
func noCancellation() error { return nil }

func read(root, relative string, maximum int64, files fileSystem) ([]byte, error) {
	if maximum < 0 || maximum == math.MaxInt64 {
		return nil, ErrTooLarge
	}
	current, expected, err := inspectPath(root, relative, files)
	if err != nil {
		return nil, err
	}
	file, err := openAdmitted(noCancellation, relative, maximum, expected, func(string) (file, error) { return files.Open(current) })
	if err != nil {
		return nil, err
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maximum+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", relative, err)
	}
	if int64(len(data)) > maximum {
		return nil, fmt.Errorf("%w: %s", ErrTooLarge, relative)
	}
	return data, nil
}

func inspectPath(root, relative string, files interface {
	Lstat(string) (os.FileInfo, error)
}) (string, os.FileInfo, error) {
	clean := filepath.Clean(relative)
	if relative == "" || filepath.IsAbs(relative) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", nil, ErrUnsafePath
	}

	current := root
	parts := strings.Split(clean, string(filepath.Separator))
	for _, part := range parts[:len(parts)-1] {
		current = filepath.Join(current, part)
		info, err := files.Lstat(current)
		if err != nil {
			return "", nil, fmt.Errorf("inspect %s: %w", relative, err)
		}
		if info == nil {
			return "", nil, fmt.Errorf("inspect %s: %w", relative, ErrUnsafePath)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", nil, fmt.Errorf("%w: %s", ErrUnsafePath, relative)
		}
		if !info.IsDir() {
			return "", nil, fmt.Errorf("%w: path component %s", ErrNotRegular, part)
		}
	}
	current = filepath.Join(current, parts[len(parts)-1])
	expected, err := files.Lstat(current)
	if err != nil {
		return "", nil, fmt.Errorf("inspect %s: %w", relative, err)
	}
	if expected == nil {
		return "", nil, fmt.Errorf("inspect %s: %w", relative, ErrUnsafePath)
	}
	if expected.Mode()&os.ModeSymlink != 0 {
		return "", nil, fmt.Errorf("%w: %s", ErrUnsafePath, relative)
	}
	return current, expected, nil
}
