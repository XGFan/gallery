package storage

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ErrPathOutsideRoot is returned when a storage path attempts to escape its root directory.
var ErrPathOutsideRoot = errors.New("path escapes root directory")

type LocalFs struct {
	*os.File
}

func hasTraversalSegment(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

// ResolvePathWithinRoot resolves a root-relative path under root and rejects traversal,
// absolute paths, backslashes, NUL bytes, and any path escaping root.
func ResolvePathWithinRoot(root, name string) (string, error) {
	if root == "" {
		return "", fmt.Errorf("%w: empty root", ErrPathOutsideRoot)
	}
	if strings.ContainsRune(name, '\x00') || strings.ContainsRune(name, '\\') {
		return "", fmt.Errorf("%w: invalid path %q", ErrPathOutsideRoot, name)
	}
	if strings.HasPrefix(name, "/") || filepath.IsAbs(name) {
		return "", fmt.Errorf("%w: absolute path %q", ErrPathOutsideRoot, name)
	}
	if hasTraversalSegment(name) {
		return "", fmt.Errorf("%w: traversal segment in %q", ErrPathOutsideRoot, name)
	}

	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	target := filepath.Clean(filepath.Join(rootAbs, filepath.FromSlash(name)))
	rel, err := filepath.Rel(rootAbs, target)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrPathOutsideRoot, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("%w: %q", ErrPathOutsideRoot, name)
	}
	return target, nil
}

func (fs *LocalFs) resolvePath(name string) (string, error) {
	if fs == nil || fs.File == nil {
		return "", fmt.Errorf("%w: uninitialized storage", ErrPathOutsideRoot)
	}
	return ResolvePathWithinRoot(fs.Name(), name)
}

func (fs *LocalFs) OpenOrMkdir(name string) Storage {
	target, err := fs.resolvePath(name)
	if err != nil {
		log.Panicln(err)
	}
	return &LocalFs{SafetyOpenDirectory(target)}
}

func (fs *LocalFs) Save(name string, reader io.ReadCloser) error {
	defer reader.Close()
	fileName, err := fs.resolvePath(name)
	if err != nil {
		return err
	}
	fileWriter, e := os.OpenFile(fileName, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0666)
	if e != nil {
		return e
	}
	_, e = io.Copy(fileWriter, reader)
	if e != nil {
		fileWriter.Close()
		return e
	}
	e = fileWriter.Close()
	return e
}

func (fs *LocalFs) Exist(name string) bool {
	fileName, err := fs.resolvePath(name)
	if err != nil {
		return false
	}
	if _, err := os.Stat(fileName); err != nil {
		return false
	}
	return true
}

func (fs *LocalFs) Open(name string) (http.File, error) {
	fileName, err := fs.resolvePath(name)
	if err != nil {
		return nil, err
	}
	return os.Open(fileName)
}

func (fs *LocalFs) Rename(oldName, newName string) error {
	oldFileName, err := fs.resolvePath(oldName)
	if err != nil {
		return err
	}
	newFileName, err := fs.resolvePath(newName)
	if err != nil {
		return err
	}
	return os.Rename(oldFileName, newFileName)
}

func (fs *LocalFs) Create(name string) (FileInf, error) {
	target, err := fs.resolvePath(name)
	if err != nil {
		return nil, err
	}
	if err := SafetyCreateDirectoryByFileNameInRoot(fs.Name(), target); err != nil {
		return nil, err
	}
	return os.OpenFile(target, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0666)
}

func (fs *LocalFs) ReadDir(name string) ([]os.FileInfo, error) {
	fileName, err := fs.resolvePath(name)
	if err != nil {
		return nil, err
	}
	open, err := os.Open(fileName)
	if err != nil {
		return nil, err
	}
	defer open.Close()
	return open.Readdir(0)
}

func (fs *LocalFs) Read(name string) ([]byte, error) {
	fileName, err := fs.resolvePath(name)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(fileName)
}

func (fs *LocalFs) Join(s ...string) string {
	return path.Join(s...)
}

func (fs *LocalFs) GetPath() string {
	return fs.File.Name()
}

func SafetyOpenDirectory(paths ...string) *os.File {
	fp := path.Join(paths...)
	if _, err := os.Stat(fp); os.IsNotExist(err) {
		err = os.MkdirAll(fp, 0755)
	}
	f, err := os.Open(fp)
	if err != nil {
		log.Panicln(err)
	}
	return f
}

func SafetyCreateDirectoryByFileName(fileName string) error {
	if strings.ContainsRune(fileName, '\x00') || strings.ContainsRune(fileName, '\\') {
		return fmt.Errorf("%w: invalid path %q", ErrPathOutsideRoot, fileName)
	}
	if hasTraversalSegment(filepath.ToSlash(fileName)) {
		return fmt.Errorf("%w: traversal segment in %q", ErrPathOutsideRoot, fileName)
	}
	if strings.ContainsRune(fileName, os.PathSeparator) {
		dir := filepath.Dir(filepath.Clean(fileName))
		if dir != "" && dir != "." {
			return os.MkdirAll(dir, 0755)
		}
	}
	return nil
}

// SafetyCreateDirectoryByFileNameInRoot creates the parent directory for fileName
// only if fileName resolves strictly within root.
func SafetyCreateDirectoryByFileNameInRoot(root, fileName string) error {
	if root == "" {
		return fmt.Errorf("%w: empty root", ErrPathOutsideRoot)
	}
	if strings.ContainsRune(fileName, '\x00') || strings.ContainsRune(fileName, '\\') {
		return fmt.Errorf("%w: invalid path %q", ErrPathOutsideRoot, fileName)
	}
	if hasTraversalSegment(filepath.ToSlash(fileName)) {
		return fmt.Errorf("%w: traversal segment in %q", ErrPathOutsideRoot, fileName)
	}

	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	var target string
	if filepath.IsAbs(fileName) {
		target = filepath.Clean(fileName)
	} else {
		target = filepath.Clean(filepath.Join(rootAbs, filepath.FromSlash(fileName)))
	}
	rel, err := filepath.Rel(rootAbs, target)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrPathOutsideRoot, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("%w: %q", ErrPathOutsideRoot, fileName)
	}
	if target == rootAbs {
		return nil
	}
	return os.MkdirAll(filepath.Dir(target), 0755)
}

func NewLocalFs(paths ...string) Storage {
	directory := SafetyOpenDirectory(paths...)
	return &LocalFs{directory}
}
