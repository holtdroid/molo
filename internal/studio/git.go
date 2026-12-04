package studio

import (
	"errors"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"
)

var branch = plumbing.NewBranchReferenceName("main")

// repo is studio.git through go-git plumbing only: blobs, trees and commits
// on refs/heads/main, no worktree.
type repo struct {
	r *git.Repository
}

func openRepo(dir string) (*repo, error) {
	if dir == "" {
		r, err := git.InitWithOptions(memory.NewStorage(), nil, git.InitOptions{DefaultBranch: branch})
		return &repo{r}, err
	}
	r, err := git.PlainOpen(dir)
	if errors.Is(err, git.ErrRepositoryNotExists) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		r, err = git.PlainInitWithOptions(dir, &git.PlainInitOptions{Bare: true, DefaultBranch: branch})
	}
	return &repo{r}, err
}

// head is the tip of main; zero with no commits yet.
func (g *repo) head() (plumbing.Hash, error) {
	ref, err := g.r.Reference(branch, true)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return plumbing.ZeroHash, nil
	}
	if err != nil {
		return plumbing.ZeroHash, err
	}
	return ref.Hash(), nil
}

func (g *repo) resolve(rev string) (*object.Commit, error) {
	if rev == "" {
		h, err := g.head()
		if err != nil {
			return nil, err
		}
		if h.IsZero() {
			return nil, ErrNotFound
		}
		return g.r.CommitObject(h)
	}
	h, err := g.r.ResolveRevision(plumbing.Revision(rev))
	if err != nil {
		return nil, ErrNotFound
	}
	return g.r.CommitObject(*h)
}

// files lists every file of the commit's tree under prefix, path → hash.
func (g *repo) files(c *object.Commit, prefix string) (map[string]plumbing.Hash, error) {
	out := map[string]plumbing.Hash{}
	if c == nil {
		return out, nil
	}
	tree, err := c.Tree()
	if err != nil {
		return nil, err
	}
	if prefix != "" {
		tree, err = tree.Tree(prefix)
		if errors.Is(err, object.ErrDirectoryNotFound) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
	}
	err = tree.Files().ForEach(func(f *object.File) error {
		out[f.Name] = f.Hash
		return nil
	})
	return out, err
}

func (g *repo) treeHash(c *object.Commit, dir string) (string, error) {
	tree, err := c.Tree()
	if err != nil {
		return "", err
	}
	entry, err := tree.FindEntry(dir)
	if err != nil {
		return "", err
	}
	return entry.Hash.String(), nil
}

func (g *repo) read(h plumbing.Hash) ([]byte, error) {
	blob, err := g.r.BlobObject(h)
	if err != nil {
		return nil, err
	}
	rd, err := blob.Reader()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rd.Close() }()
	return io.ReadAll(rd)
}

func (g *repo) blob(data []byte) (plumbing.Hash, error) {
	obj := g.r.Storer.NewEncodedObject()
	obj.SetType(plumbing.BlobObject)
	w, err := obj.Writer()
	if err != nil {
		return plumbing.ZeroHash, err
	}
	if _, err := w.Write(data); err != nil {
		return plumbing.ZeroHash, err
	}
	if err := w.Close(); err != nil {
		return plumbing.ZeroHash, err
	}
	return g.r.Storer.SetEncodedObject(obj)
}

// commit replaces every file under dir with files and commits the result on
// top of main; it returns the parent when nothing changed.
func (g *repo) commit(dir string, files map[string][]byte, author, message string, when time.Time) (plumbing.Hash, bool, error) {
	return g.change(func(all map[string]plumbing.Hash) error {
		for p := range all {
			if strings.HasPrefix(p, dir+"/") {
				delete(all, p)
			}
		}
		for name, data := range files {
			h, err := g.blob(data)
			if err != nil {
				return err
			}
			all[dir+"/"+name] = h
		}
		return nil
	}, author, message, when)
}

// put writes or, with nil data, removes single files and commits on top of main.
func (g *repo) put(files map[string][]byte, author, message string, when time.Time) (plumbing.Hash, bool, error) {
	return g.change(func(all map[string]plumbing.Hash) error {
		for p, data := range files {
			if data == nil {
				delete(all, p)
				continue
			}
			h, err := g.blob(data)
			if err != nil {
				return err
			}
			all[p] = h
		}
		return nil
	}, author, message, when)
}

func (g *repo) change(apply func(all map[string]plumbing.Hash) error, author, message string, when time.Time) (plumbing.Hash, bool, error) {
	parent, err := g.head()
	if err != nil {
		return plumbing.ZeroHash, false, err
	}
	all := map[string]plumbing.Hash{}
	var parentTree plumbing.Hash
	if !parent.IsZero() {
		c, err := g.r.CommitObject(parent)
		if err != nil {
			return plumbing.ZeroHash, false, err
		}
		parentTree = c.TreeHash
		if all, err = g.files(c, ""); err != nil {
			return plumbing.ZeroHash, false, err
		}
	}
	if err := apply(all); err != nil {
		return plumbing.ZeroHash, false, err
	}
	if len(all) == 0 && parent.IsZero() {
		return parent, false, nil
	}
	root, err := g.tree(all)
	if err != nil {
		return plumbing.ZeroHash, false, err
	}
	if root == parentTree {
		return parent, false, nil
	}
	sig := object.Signature{Name: author, Email: "studio@molo.invalid", When: when}
	c := &object.Commit{Author: sig, Committer: sig, Message: message, TreeHash: root}
	if !parent.IsZero() {
		c.ParentHashes = []plumbing.Hash{parent}
	}
	obj := g.r.Storer.NewEncodedObject()
	if err := c.Encode(obj); err != nil {
		return plumbing.ZeroHash, false, err
	}
	h, err := g.r.Storer.SetEncodedObject(obj)
	if err != nil {
		return plumbing.ZeroHash, false, err
	}
	next := plumbing.NewHashReference(branch, h)
	var old *plumbing.Reference
	if !parent.IsZero() {
		old = plumbing.NewHashReference(branch, parent)
	}
	if err := g.r.Storer.CheckAndSetReference(next, old); err != nil {
		return plumbing.ZeroHash, false, err
	}
	return h, true, nil
}

// tree writes the nested trees for a flat path → blob map.
func (g *repo) tree(files map[string]plumbing.Hash) (plumbing.Hash, error) {
	blobs := map[string]plumbing.Hash{}
	dirs := map[string]map[string]plumbing.Hash{}
	for p, h := range files {
		head, rest, nested := strings.Cut(p, "/")
		if !nested {
			blobs[head] = h
			continue
		}
		if dirs[head] == nil {
			dirs[head] = map[string]plumbing.Hash{}
		}
		dirs[head][rest] = h
	}
	var entries []object.TreeEntry
	for name, h := range blobs {
		entries = append(entries, object.TreeEntry{Name: name, Mode: filemode.Regular, Hash: h})
	}
	for name, sub := range dirs {
		h, err := g.tree(sub)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		entries = append(entries, object.TreeEntry{Name: name, Mode: filemode.Dir, Hash: h})
	}
	sort.Slice(entries, func(i, j int) bool { return sortKey(entries[i]) < sortKey(entries[j]) })
	obj := g.r.Storer.NewEncodedObject()
	if err := (&object.Tree{Entries: entries}).Encode(obj); err != nil {
		return plumbing.ZeroHash, err
	}
	return g.r.Storer.SetEncodedObject(obj)
}

func sortKey(e object.TreeEntry) string {
	if e.Mode == filemode.Dir {
		return e.Name + "/"
	}
	return e.Name
}

func (g *repo) log(path string, limit int) ([]*object.Commit, error) {
	h, err := g.head()
	if err != nil || h.IsZero() {
		return nil, err
	}
	opts := &git.LogOptions{From: h}
	if path != "" {
		opts.PathFilter = func(p string) bool { return p == path || strings.HasPrefix(p, path+"/") }
	}
	iter, err := g.r.Log(opts)
	if err != nil {
		return nil, err
	}
	defer iter.Close()
	var out []*object.Commit
	for len(out) < limit {
		c, err := iter.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}
