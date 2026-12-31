package speech

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// Output reserves a private temporary file before payment. Close removes only
// that temporary file, never a previously published or pre-existing destination.
type Output struct {
	root                  *os.Root
	file                  *os.File
	path, name, temporary string
	published, closed     bool
}

func PrepareOutput(path string) (*Output, error) {
	if path == "" || strings.IndexFunc(path, unicode.IsControl) >= 0 {
		return nil, outputError()
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, outputError()
	}
	parent, name := filepath.Dir(absolute), filepath.Base(absolute)
	if name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
		return nil, outputError()
	}
	parent, err = filepath.EvalSymlinks(parent)
	if err != nil {
		return nil, outputError()
	}
	absolute = filepath.Join(parent, name)
	before, err := os.Lstat(parent)
	if err != nil {
		return nil, outputError()
	}
	root, err := os.OpenRoot(parent)
	if err != nil {
		return nil, outputError()
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(before, opened) {
		root.Close()
		return nil, outputError()
	}
	if _, err := root.Lstat(name); !errors.Is(err, os.ErrNotExist) {
		root.Close()
		return nil, outputError()
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		root.Close()
		return nil, outputError()
	}
	temporary := ".askdodo-speech-" + hex.EncodeToString(token[:])
	file, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		root.Close()
		return nil, outputError()
	}
	if err := file.Chmod(0600); err != nil {
		file.Close()
		root.Remove(temporary)
		root.Close()
		return nil, outputError()
	}
	return &Output{root: root, file: file, path: absolute, name: name, temporary: temporary}, nil
}

func (output *Output) Close() error {
	if output == nil || output.closed {
		return nil
	}
	output.closed = true
	if output.file != nil {
		output.file.Close()
		output.file = nil
	}
	if !output.published {
		output.root.Remove(output.temporary)
	}
	return output.root.Close()
}

func (output *Output) publish(audio []byte) error {
	if output == nil || output.closed || output.published || output.file == nil {
		return outputError()
	}
	if _, err := output.file.Write(audio); err != nil {
		return outputError()
	}
	if err := output.file.Sync(); err != nil {
		return outputError()
	}
	original, err := output.file.Stat()
	if err != nil {
		return outputError()
	}
	if err := output.file.Close(); err != nil {
		output.file = nil
		return outputError()
	}
	output.file = nil
	staged, err := output.root.Lstat(output.temporary)
	if err != nil || !staged.Mode().IsRegular() || !os.SameFile(original, staged) {
		return outputError()
	}
	// Link fails if another process creates the destination in the meantime.
	if err := output.root.Link(output.temporary, output.name); err != nil {
		return outputError()
	}
	published, err := output.root.Lstat(output.name)
	if err != nil || !published.Mode().IsRegular() || !os.SameFile(original, published) {
		return outputError()
	}
	output.published = true
	if err := output.root.Remove(output.temporary); err != nil {
		return outputError()
	}
	return syncOutputDirectory(output.root)
}
