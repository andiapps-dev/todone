package attach

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func hashOf(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "files"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestAFileIsKeptUnderItsHashAndReadBack(t *testing.T) {
	s := open(t)
	body := []byte("a screenshot")
	h := hashOf(body)
	n, err := s.Put(h, bytes.NewReader(body), 1<<20)
	if err != nil || n != int64(len(body)) {
		t.Fatalf("put: %d %v", n, err)
	}
	if size, err := s.Size(h, false); err != nil || size != int64(len(body)) {
		t.Fatalf("size: %d %v", size, err)
	}
	f, err := s.Open(h, false)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, _ := io.ReadAll(f)
	if !bytes.Equal(got, body) {
		t.Fatalf("read back %q", got)
	}
	// two levels of folders from the hash, and the same bytes again are fine
	if _, err := os.Stat(filepath.Join(s.Dir(), h[:2], h[2:4], h)); err != nil {
		t.Fatalf("not where expected: %v", err)
	}
	if _, err := s.Put(h, bytes.NewReader(body), 1<<20); err != nil {
		t.Fatalf("putting it again: %v", err)
	}
}

func TestContentThatIsNotWhatItClaimsToBeIsRefusedAndLeavesNothing(t *testing.T) {
	s := open(t)
	h := hashOf([]byte("the real one"))
	if _, err := s.Put(h, strings.NewReader("something else"), 1<<20); !errors.Is(err, ErrMismatch) {
		t.Fatalf("got %v", err)
	}
	if _, err := s.Size(h, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a refused upload left a file: %v", err)
	}
	assertNoStrays(t, s)
}

func TestAFileOverTheLimitIsRefusedAndAtTheLimitIsKept(t *testing.T) {
	s := open(t)
	body := bytes.Repeat([]byte("x"), 100)
	h := hashOf(body)
	if _, err := s.Put(h, bytes.NewReader(body), 99); !errors.Is(err, ErrTooBig) {
		t.Fatalf("over: %v", err)
	}
	assertNoStrays(t, s)
	if _, err := s.Put(h, bytes.NewReader(body), 100); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
}

func TestOnlyARealHashMakesAPath(t *testing.T) {
	s := open(t)
	for _, bad := range []string{"", "../../etc/passwd", "ABCDEF" + strings.Repeat("0", 58), strings.Repeat("a", 63), strings.Repeat("a", 65), strings.Repeat("g", 64), "a/b" + strings.Repeat("0", 61)} {
		if _, err := s.Put(bad, strings.NewReader("x"), 10); !errors.Is(err, ErrBadHash) {
			t.Errorf("put %q: %v", bad, err)
		}
		if _, err := s.Open(bad, false); !errors.Is(err, ErrBadHash) {
			t.Errorf("open %q: %v", bad, err)
		}
		if _, err := s.Size(bad, true); !errors.Is(err, ErrBadHash) {
			t.Errorf("size %q: %v", bad, err)
		}
	}
}

func TestAThumbnailIsKeptBesideItsFileAndNotCheckedAgainstTheHash(t *testing.T) {
	s := open(t)
	h := hashOf([]byte("big picture"))
	if _, err := s.PutThumb(h, strings.NewReader("tiny"), 100); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Size(h, true); err != nil {
		t.Fatalf("thumb: %v", err)
	}
	if _, err := s.Size(h, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a thumbnail must not make the file exist: %v", err)
	}
	if _, err := s.PutThumb(h, strings.NewReader(strings.Repeat("x", 101)), 100); !errors.Is(err, ErrTooBig) {
		t.Fatalf("a big thumbnail: %v", err)
	}
}

func TestSweepRemovesWhatNothingWantsAndOnlyWhatIsOldEnough(t *testing.T) {
	s := open(t)
	put := func(body string, age time.Duration) string {
		h := hashOf([]byte(body))
		if _, err := s.Put(h, strings.NewReader(body), 1<<20); err != nil {
			t.Fatal(err)
		}
		if _, err := s.PutThumb(h, strings.NewReader("t"), 100); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-age)
		for _, thumb := range []bool{false, true} {
			if err := os.Chtimes(s.path(h, thumb), old, old); err != nil {
				t.Fatal(err)
			}
		}
		return h
	}
	wanted := put("wanted", 48*time.Hour)
	orphan := put("orphan", 48*time.Hour)
	fresh := put("just uploaded", time.Minute) // its row has not synced yet
	// an upload that died, old and new
	stray := filepath.Join(s.Dir(), "ab", "cd", ".upload-dead")
	if err := os.MkdirAll(filepath.Dir(stray), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stray, []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(stray, old, old)
	// something that is not ours is left alone
	foreign := filepath.Join(s.Dir(), "README")
	_ = os.WriteFile(foreign, []byte("hi"), 0o600)
	_ = os.Chtimes(foreign, old, old)

	files, bytesGone, err := s.Sweep(map[string]bool{wanted: true}, time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if files != 3 || bytesGone == 0 { // the orphan and its thumbnail, and the dead upload
		t.Fatalf("removed %d files, %d bytes", files, bytesGone)
	}
	for _, c := range []struct {
		h     string
		thumb bool
		want  bool
	}{{wanted, false, true}, {wanted, true, true}, {orphan, false, false}, {orphan, true, false}, {fresh, false, true}, {fresh, true, true}} {
		_, err := s.Size(c.h, c.thumb)
		if (err == nil) != c.want {
			t.Errorf("%s thumb=%v present=%v, want %v", c.h[:6], c.thumb, err == nil, c.want)
		}
	}
	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Errorf("the dead upload is still there")
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Errorf("a file that is not ours was removed")
	}
	if _, err := os.Stat(filepath.Join(s.Dir(), orphan[:2])); err == nil && orphan[:2] != wanted[:2] && orphan[:2] != fresh[:2] {
		t.Errorf("the emptied folder was left")
	}
}

func TestOpenRefusesADirectoryItCannotWriteTo(t *testing.T) {
	if _, err := Open(""); err == nil {
		t.Fatal("no directory was accepted")
	}
	file := filepath.Join(t.TempDir(), "afile")
	_ = os.WriteFile(file, []byte("x"), 0o600)
	if _, err := Open(filepath.Join(file, "sub")); err == nil {
		t.Fatal("a directory under a file was accepted")
	}
}

func assertNoStrays(t *testing.T, s *Store) {
	t.Helper()
	_ = filepath.WalkDir(s.Dir(), func(p string, d os.DirEntry, _ error) error {
		if d != nil && !d.IsDir() {
			t.Errorf("left behind: %s", p)
		}
		return nil
	})
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("the connection dropped") }

func TestAnUploadThatBreaksPartWayKeepsNothing(t *testing.T) {
	s := open(t)
	h := hashOf([]byte("x"))
	if _, err := s.Put(h, io.MultiReader(strings.NewReader("par"), brokenReader{}), 100); err == nil {
		t.Fatal("a broken upload was accepted")
	}
	assertNoStrays(t, s)
}

func TestAFileThatIsNotThereIsNotFound(t *testing.T) {
	s := open(t)
	h := hashOf([]byte("nothing"))
	if _, err := s.Open(h, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("open: %v", err)
	}
	if _, err := s.Size(h, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("size: %v", err)
	}
}

func TestPutFailsCleanlyWhenTheFolderCannotBeMade(t *testing.T) {
	s := open(t)
	h := hashOf([]byte("blocked"))
	// a file where the first folder level should be
	if err := os.WriteFile(filepath.Join(s.Dir(), h[:2]), []byte("in the way"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(h, strings.NewReader("blocked"), 100); err == nil {
		t.Fatal("expected an error")
	}
}

// Folders that stop being usable (a full or read-only disk, a bad mount) are reported, never ignored.
func TestAFolderThatCannotBeUsedIsReported(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores folder permissions")
	}
	// Open: a folder that exists but cannot be written to
	ro := t.TempDir()
	if err := os.Chmod(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o700) })
	if _, err := Open(ro); err == nil {
		t.Error("a folder that cannot be written to was accepted")
	}

	s := open(t)
	h := hashOf([]byte("kept"))
	if _, err := s.Put(h, strings.NewReader("kept"), 100); err != nil {
		t.Fatal(err)
	}
	shard := filepath.Join(s.Dir(), h[:2], h[2:4])
	other := hashOf([]byte("second"))
	other = h[:4] + other[4:] // same folder as the first
	// Put: the folder is there but cannot be written to
	if err := os.Chmod(shard, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shard, 0o700) })
	if _, err := s.Put(other, strings.NewReader("second"), 100); err == nil {
		t.Error("a write into a read-only folder worked")
	}
	// Sweep: it cannot remove what it should
	if _, _, err := s.Sweep(map[string]bool{}, time.Now().Add(time.Hour)); err == nil {
		t.Error("a sweep that could not remove a file said all was well")
	}
	// Size and the walk: a folder that cannot be looked into
	if err := os.Chmod(shard, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Size(h, false); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("size in an unreadable folder: %v", err)
	}
	if _, _, err := s.Sweep(map[string]bool{}, time.Now().Add(time.Hour)); err == nil {
		t.Error("a sweep that could not read a folder said all was well")
	}
}

func TestAFileOfUnknownHashIsKeptUnderTheHashItHas(t *testing.T) {
	s := open(t)
	h, n, err := s.PutAny(strings.NewReader("whose hash nobody told us"), 100)
	if err != nil || n != 25 || h != hashOf([]byte("whose hash nobody told us")) {
		t.Fatalf("PutAny: %s %d %v", h, n, err)
	}
	if size, err := s.Size(h, false); err != nil || size != 25 {
		t.Errorf("it is not there: %d %v", size, err)
	}
	// the same again is the same file
	if h2, _, err := s.PutAny(strings.NewReader("whose hash nobody told us"), 100); err != nil || h2 != h {
		t.Errorf("again: %s %v", h2, err)
	}
	if _, _, err := s.PutAny(strings.NewReader(strings.Repeat("x", 101)), 100); !errors.Is(err, ErrTooBig) {
		t.Errorf("over the limit: %v", err)
	}
	if _, _, err := s.PutAny(io.MultiReader(strings.NewReader("par"), brokenReader{}), 100); err == nil {
		t.Error("a broken upload was accepted")
	}
	// only the one file is left: nothing from the refused ones
	var left int
	_ = filepath.WalkDir(s.Dir(), func(p string, d os.DirEntry, _ error) error {
		if d != nil && !d.IsDir() {
			left++
		}
		return nil
	})
	if left != 1 {
		t.Errorf("%d files on disk, want 1", left)
	}
}

// PutAny reports a folder it cannot use, and a read that fails, and leaves nothing behind.
func TestPutAnyReportsWhatGoesWrong(t *testing.T) {
	s := open(t)
	if _, _, err := s.PutAny(iotestErrReader{}, 100); err == nil {
		t.Error("a failed read was reported as a kept file")
	}
	if os.Geteuid() != 0 {
		if err := os.Chmod(s.Dir(), 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(s.Dir(), 0o700) })
		if _, _, err := s.PutAny(strings.NewReader("x"), 100); err == nil {
			t.Error("a write into a read-only folder worked")
		}
		_ = os.Chmod(s.Dir(), 0o700)
	}
	// the shard folder for this content cannot be made: a file stands where the folder should be
	body := "blocked"
	h := hashOf([]byte(body))
	if err := os.WriteFile(filepath.Join(s.Dir(), h[:2]), []byte("in the way"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.PutAny(strings.NewReader(body), 100); err == nil {
		t.Error("an upload went through where its folder could not be made")
	}
	if left, _ := filepath.Glob(filepath.Join(s.Dir(), ".upload-*")); len(left) != 0 {
		t.Errorf("failed uploads left %v behind", left)
	}
}

type iotestErrReader struct{}

func (iotestErrReader) Read([]byte) (int, error) { return 0, os.ErrClosed }
