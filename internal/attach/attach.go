// Package attach keeps the files attached to tasks on disk.
//
// A file is stored under the SHA-256 of its bytes, so the same picture attached twice (or to a copy of a task) is kept
// once, and a path can never be made from anything a person typed. The bytes are checked against the hash they were
// sent under before they are kept, so a name always means the content it names. Which task a file belongs to, its
// display name and its rotation are not here: they are synced rows (merge.TypeAttachment).
package attach

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

var (
	// ErrBadHash is a name that is not a SHA-256 in lower-case hex.
	ErrBadHash = errors.New("not a SHA-256 hash")
	// ErrMismatch is content that does not hash to the name it was sent under.
	ErrMismatch = errors.New("the file does not match its hash")
	// ErrTooBig is content over the limit.
	ErrTooBig = errors.New("the file is too big")
	// ErrNotFound is a file that is not there.
	ErrNotFound = errors.New("no such file")
)

var hashRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ValidHash reports whether s is a SHA-256 in lower-case hex.
func ValidHash(s string) bool { return hashRE.MatchString(s) }

// Store is a directory of files.
type Store struct {
	dir string
}

// Open makes sure dir exists and can be written to, and returns the store for it.
func Open(dir string) (*Store, error) {
	if dir == "" {
		return nil, errors.New("no attachments directory")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	probe, err := os.CreateTemp(dir, ".probe-*")
	if err != nil {
		return nil, fmt.Errorf("the attachments directory %s cannot be written to: %w", dir, err)
	}
	name := probe.Name()
	_ = probe.Close()
	return &Store{dir: dir}, os.Remove(name)
}

// Dir is where the files are.
func (s *Store) Dir() string { return s.dir }

// path is where the file for hash h lives (and "<h>.thumb" for its thumbnail): two levels of folders keep any one of
// them small. The caller has checked h.
func (s *Store) path(h string, thumb bool) string {
	p := filepath.Join(s.dir, h[:2], h[2:4], h)
	if thumb {
		p += ".thumb"
	}
	return p
}

// Put keeps what r holds under hash, if it hashes to that and is no longer than max bytes. It is written to a
// temporary file and moved into place, so a reader never sees half a file and a failed upload leaves nothing. Putting
// what is already there is fine. It returns the number of bytes kept.
func (s *Store) Put(hash string, r io.Reader, max int64) (int64, error) {
	return s.put(hash, r, max, false)
}

// PutThumb keeps a thumbnail for the file named hash. A thumbnail is whatever small picture the device made, so it is
// not checked against the hash; it is only limited in size.
func (s *Store) PutThumb(hash string, r io.Reader, max int64) (int64, error) {
	return s.put(hash, r, max, true)
}

func (s *Store) put(hash string, r io.Reader, max int64, thumb bool) (int64, error) {
	if !ValidHash(hash) {
		return 0, ErrBadHash
	}
	dest := s.path(hash, thumb)
	if err := os.MkdirAll(filepath.Dir(dest), 0o750); err != nil {
		return 0, err
	}
	name, got, n, err := spool(filepath.Dir(dest), r, max)
	if err != nil {
		return 0, err
	}
	defer os.Remove(name) // a no-op once it has been renamed
	if !thumb && got != hash {
		return 0, ErrMismatch
	}
	return n, os.Rename(name, dest)
}

// PutAny keeps what r holds when the caller does not know its hash up front (an upload through the public API, which has
// no app to hash it first): it is hashed as it is written, then moved to the place its hash names. It returns the hash
// and the length. Like Put, a failed or oversized upload leaves nothing behind.
func (s *Store) PutAny(r io.Reader, max int64) (string, int64, error) {
	name, hash, n, err := spool(s.dir, r, max)
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(name) // a no-op once it has been renamed
	dest := s.path(hash, false)
	if err := os.MkdirAll(filepath.Dir(dest), 0o750); err != nil {
		return "", 0, err
	}
	return hash, n, os.Rename(name, dest)
}

// spool writes r (at most max bytes) to a new temporary file in dir and returns its name, the SHA-256 of what was written
// and the length. On any failure nothing is left behind.
func spool(dir string, r io.Reader, max int64) (name, hash string, n int64, err error) {
	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		return "", "", 0, err
	}
	sum := sha256.New()
	n, err = io.Copy(io.MultiWriter(tmp, sum), io.LimitReader(r, max+1))
	if err == nil && n > max {
		err = ErrTooBig
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o640)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return "", "", 0, err
	}
	return tmp.Name(), hex.EncodeToString(sum.Sum(nil)), n, nil
}

// Size is the length of the file named hash, or ErrNotFound.
func (s *Store) Size(hash string, thumb bool) (int64, error) {
	if !ValidHash(hash) {
		return 0, ErrBadHash
	}
	st, err := os.Stat(s.path(hash, thumb))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}

// Open opens the file named hash (or its thumbnail) for reading, or returns ErrNotFound.
func (s *Store) Open(hash string, thumb bool) (*os.File, error) {
	if !ValidHash(hash) {
		return nil, ErrBadHash
	}
	f, err := os.Open(s.path(hash, thumb))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	return f, err
}

// Sweep removes every file whose hash is not in keep and that was last written before cutoff (so a file that was
// uploaded a moment ago, and has not had its row synced yet, is left alone), and the folders it empties. It returns
// how many files and bytes went. Leftovers of an upload that died (".upload-*") go once they are older than cutoff too.
func (s *Store) Sweep(keep map[string]bool, cutoff time.Time) (files int, bytes int64, err error) {
	err = filepath.WalkDir(s.dir, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil || d.IsDir() {
			return werr
		}
		info, ierr := d.Info()
		if ierr != nil || !info.ModTime().Before(cutoff) {
			return ierr
		}
		name := d.Name()
		if name[0] == '.' && name != ".probe" {
			if len(name) > 8 && name[:8] == ".upload-" { // an upload that never finished
				files++
				bytes += info.Size()
				return os.Remove(p)
			}
			return nil
		}
		h := name
		if len(h) > 6 && h[len(h)-6:] == ".thumb" {
			h = h[:len(h)-6]
		}
		if !ValidHash(h) || keep[h] {
			return nil // not ours, or still wanted
		}
		files++
		bytes += info.Size()
		return os.Remove(p)
	})
	if err != nil {
		return files, bytes, err
	}
	// Tidy folders the sweep emptied: deepest first, and Remove fails on one that still has something in it, which
	// is what we want.
	var dirs []string
	_ = filepath.WalkDir(s.dir, func(p string, d fs.DirEntry, werr error) error {
		if werr == nil && d.IsDir() && p != s.dir {
			dirs = append(dirs, p)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i])
	}
	return files, bytes, nil
}
