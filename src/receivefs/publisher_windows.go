package receivefs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Publisher publishes several staged files. A hard link followed by a delete
// is slow on Windows, so it renames without replacement between directories
// that it opens once, instead of resolving both paths again for every file.
// It is not safe for concurrent use.
type Publisher struct {
	root     *Root
	from, to pinnedDir
}

type pinnedDir struct {
	name string
	file *os.File
}

func (r *Root) NewPublisher() *Publisher { return &Publisher{root: r} }

// Publish has the same contract as Root.PublishNew.
func (p *Publisher) Publish(staged, destination string) error {
	oldClean, err := native(staged, false)
	if err != nil {
		return err
	}
	newClean, err := native(destination, false)
	if err != nil {
		return err
	}
	if err = p.pin(&p.from, filepath.Dir(oldClean)); err != nil {
		return err
	}
	if err = p.pin(&p.to, filepath.Dir(newClean)); err != nil {
		return err
	}
	err = renameNoReplace(p.from.file, oldClean, p.to.file, newClean)
	if err == nil || errors.Is(err, fs.ErrExist) {
		return err
	}
	// Some filesystems, such as network shares, reject renames relative to a
	// directory handle. Nothing has moved, so use the ordinary checked path.
	return p.root.PublishNew(staged, destination)
}

// pin keeps only the most recent directory open, after refusing symlinks in
// its path. Later renames cannot be redirected by replacing that path.
func (p *Publisher) pin(dir *pinnedDir, name string) error {
	if dir.file != nil && dir.name == name {
		return nil
	}
	if err := dir.close(); err != nil {
		return err
	}
	if err := p.root.RejectSymlinkPath(filepath.ToSlash(name)); err != nil {
		return err
	}
	file, err := p.root.root.Open(name)
	if err != nil {
		return err
	}
	dir.name, dir.file = name, file
	return nil
}

func (d *pinnedDir) close() error {
	if d.file == nil {
		return nil
	}
	err := d.file.Close()
	d.file = nil
	return err
}

// Close releases both directories. Staging cannot be removed before this.
func (p *Publisher) Close() error { return errors.Join(p.from.close(), p.to.close()) }
