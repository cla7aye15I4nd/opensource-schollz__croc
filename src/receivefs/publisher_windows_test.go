package receivefs

import (
	"errors"
	"os"
	"testing"
)

func TestPublisherFallsBackWhenRenameIsUnsupported(t *testing.T) {
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, name := range []string{"stage/file", "folder/regular"} {
		if err = root.WriteFileAtomic(name, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// A handle that is not a directory makes the relative rename fail.
	file, err := root.Open("folder/regular")
	if err != nil {
		t.Fatal(err)
	}
	publisher := root.NewPublisher()
	defer publisher.Close()
	publisher.to = pinnedDir{name: "folder", file: file}
	if err = publisher.Publish("stage/file", "folder/new"); err != nil {
		t.Fatal(err)
	}
	if got, err := root.root.ReadFile("folder/new"); err != nil || string(got) != "stage/file" {
		t.Fatalf("published contents = %q, %v", got, err)
	}
}

// Exercise the native rename directly. Publisher.Publish can fall back to
// hard links, which would hide a broken rename on NTFS.
func TestRenameNoReplaceAcrossDirectories(t *testing.T) {
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	openDir := func(name string) *os.File {
		t.Helper()
		if err := root.MkdirAll(name, 0o700); err != nil {
			t.Fatal(err)
		}
		dir, err := root.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		return dir
	}
	from := openDir("stage")
	defer from.Close()
	to := openDir("folder")
	defer to.Close()

	move := func(contents string) error {
		t.Helper()
		if err := root.WriteFileAtomic("stage/file", []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		return renameNoReplace(from, "stage/file", to, "folder/new")
	}
	if err := move("first"); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Lstat("stage/file"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staged name after rename: %v", err)
	}
	if err := move("second"); !errors.Is(err, os.ErrExist) {
		t.Fatalf("expected a conflict, got %v", err)
	}
	for name, want := range map[string]string{"folder/new": "first", "stage/file": "second"} {
		if got, err := root.root.ReadFile(name); err != nil || string(got) != want {
			t.Fatalf("%s = %q, %v", name, got, err)
		}
	}
}
