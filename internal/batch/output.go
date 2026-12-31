package batch

import (
	"fmt"
	"os"
	"path/filepath"
)

// PublishText saves a model response only in the caller's selected output file.
// Neither the state checkpoint nor the event/result metadata contains its body.
func PublishText(path, text string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("The chat output path is invalid.")
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(absolute))
	if err != nil {
		return "", fmt.Errorf("The chat output directory must already exist.")
	}
	name := filepath.Base(absolute)
	root, err := os.OpenRoot(parent)
	if err != nil {
		return "", fmt.Errorf("The chat output directory could not be anchored.")
	}
	defer root.Close()
	if _, err := root.Lstat(name); !os.IsNotExist(err) {
		return "", fmt.Errorf("The chat output already exists; it will not be replaced.")
	}
	temporary, err := randomName()
	if err != nil {
		return "", err
	}
	file, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", fmt.Errorf("A private chat output file could not be prepared.")
	}
	defer root.Remove(temporary)
	if _, err = file.WriteString(text); err != nil {
		file.Close()
		return "", fmt.Errorf("The chat output could not be saved.")
	}
	if err = file.Sync(); err != nil {
		file.Close()
		return "", fmt.Errorf("The chat output could not be synchronized.")
	}
	if file.Close() != nil {
		return "", fmt.Errorf("The chat output could not be closed.")
	}
	if err = root.Link(temporary, name); err != nil {
		return "", fmt.Errorf("The chat output could not be published without replacing a file.")
	}
	directory, err := root.Open(".")
	if err == nil {
		err = directory.Sync()
		directory.Close()
	}
	if err != nil && directorySyncRequired() {
		return "", fmt.Errorf("The chat output directory could not be synchronized.")
	}
	return filepath.Join(parent, name), nil
}
