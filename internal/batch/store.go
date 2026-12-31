package batch

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Entry struct {
	ID               string `json:"id"`
	Kind             string `json:"kind"`
	Model            string `json:"model"`
	Status           string `json:"status"`
	InputDigest      string `json:"input_digest,omitempty"`
	ParametersDigest string `json:"parameters_digest"`
	BudgetUSD        string `json:"budget_usd,omitempty"`
	Code             int    `json:"exit_code"`
	ResultFile       string `json:"result_file,omitempty"`
	Output           string `json:"output,omitempty"`
	UpdatedAt        string `json:"updated_at"`
}
type State struct {
	SchemaVersion  int     `json:"schema_version"`
	ManifestDigest string  `json:"manifest_digest"`
	ManifestPath   string  `json:"manifest_path"`
	BudgetUSD      string  `json:"budget_usd"`
	CreatedAt      string  `json:"created_at"`
	UpdatedAt      string  `json:"updated_at"`
	Entries        []Entry `json:"entries"`
}

type Store struct {
	mu     sync.Mutex
	root   *os.Root
	lock   *os.File
	dir    string
	state  State
	exists bool
}

func DefaultDir() (string, error) {
	path, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("The user configuration directory is unavailable.")
	}
	return filepath.Join(path, "askdodo", "batch"), nil
}

// OpenStore holds a process-level exclusive lock. Crashed processes release the
// OS lock automatically; no lease timer or unsafe stale-lock deletion is used.
func OpenStore(base string, manifest Manifest) (*Store, error) {
	if base == "" {
		var err error
		base, err = DefaultDir()
		if err != nil {
			return nil, err
		}
	}
	absolute, err := filepath.Abs(base)
	if err != nil {
		return nil, fmt.Errorf("The batch state directory is invalid.")
	}
	if err = os.MkdirAll(absolute, 0700); err != nil {
		return nil, fmt.Errorf("The private batch directory could not be created.")
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return nil, fmt.Errorf("The batch state directory could not be resolved.")
	}
	before, err := os.Lstat(resolved)
	if err != nil || !before.IsDir() || checkPrivate(before) != nil {
		return nil, fmt.Errorf("Batch state must use an owner-private directory (mode 700).")
	}
	baseRoot, err := os.OpenRoot(resolved)
	if err != nil {
		return nil, fmt.Errorf("The private batch directory could not be anchored.")
	}
	defer baseRoot.Close()
	if err = baseRoot.Mkdir(manifest.Key, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, fmt.Errorf("The batch run directory could not be created.")
	}
	info, err := baseRoot.Lstat(manifest.Key)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || checkPrivate(info) != nil {
		return nil, fmt.Errorf("The batch run directory is not private and regular.")
	}
	root, err := baseRoot.OpenRoot(manifest.Key)
	if err != nil {
		return nil, fmt.Errorf("The batch run directory could not be anchored.")
	}
	current, err := root.Stat(".")
	if err != nil || !os.SameFile(info, current) {
		root.Close()
		return nil, fmt.Errorf("The batch run directory changed while opening.")
	}
	if old, err := root.Lstat("lock"); err == nil && (!old.Mode().IsRegular() || checkPrivate(old) != nil) {
		root.Close()
		return nil, fmt.Errorf("The batch lock file is not private and regular.")
	}
	lock, err := root.OpenFile("lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		root.Close()
		return nil, fmt.Errorf("The batch lock could not be opened.")
	}
	if err = acquireLock(lock); err != nil {
		lock.Close()
		root.Close()
		return nil, fmt.Errorf("This batch is already locked by another process, or exclusive locking is unavailable. No paid request was sent.")
	}
	store := &Store{root: root, lock: lock, dir: filepath.Join(resolved, manifest.Key)}
	if err = store.load(manifest); err != nil {
		store.Close()
		return nil, err
	}
	return store, nil
}
func (s *Store) Dir() string  { return s.dir }
func (s *Store) Exists() bool { return s.exists }
func (s *Store) Close() error {
	if s.lock != nil {
		releaseLock(s.lock)
		s.lock.Close()
		s.lock = nil
	}
	if s.root != nil {
		return s.root.Close()
	}
	return nil
}
func (s *Store) Snapshot() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	copy := s.state
	copy.Entries = append([]Entry(nil), s.state.Entries...)
	return copy
}

func (s *Store) load(manifest Manifest) error {
	file, err := s.root.Open("state.json")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("The private batch state could not be read.")
	}
	defer file.Close()
	info, err := file.Stat()
	link, linkErr := s.root.Lstat("state.json")
	if err != nil || linkErr != nil || !info.Mode().IsRegular() || link.Mode()&os.ModeSymlink != 0 || checkPrivate(info) != nil || !os.SameFile(info, link) {
		return fmt.Errorf("The batch checkpoint is not a private regular file.")
	}
	raw, err := io.ReadAll(io.LimitReader(file, 4*1024*1024+1))
	if err != nil || len(raw) > 4*1024*1024 {
		return fmt.Errorf("The batch checkpoint exceeds its safe limit.")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&s.state) != nil || s.state.SchemaVersion != 1 || s.state.ManifestDigest != manifest.Digest || s.state.ManifestPath != manifest.Path || len(s.state.Entries) != len(manifest.Items) {
		return fmt.Errorf("The manifest or checkpoint changed. Do not rerun paid work; retain the original manifest and state.")
	}
	for index, item := range manifest.Items {
		entry := s.state.Entries[index]
		if entry.ID != item.ID || entry.Kind != item.Kind || entry.Model != item.Model || !validStatus(entry.Status) || entry.ResultFile != "" && entry.ResultFile != item.ID+".result.json" {
			return fmt.Errorf("The batch checkpoint identity is invalid.")
		}
	}
	s.exists = true
	return nil
}
func (s *Store) Initialize(manifest Manifest, budget string, entries []Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exists {
		return fmt.Errorf("This manifest already has private execution state. Use batch status or batch resume; run never pays for it again.")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	s.state = State{SchemaVersion: 1, ManifestDigest: manifest.Digest, ManifestPath: manifest.Path, BudgetUSD: budget, CreatedAt: now, UpdatedAt: now, Entries: entries}
	if err := s.save(); err != nil {
		return err
	}
	s.exists = true
	return nil
}
func (s *Store) Update(id, status string, code int, resultFile string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !validStatus(status) {
		return fmt.Errorf("Invalid batch checkpoint state.")
	}
	for index := range s.state.Entries {
		if s.state.Entries[index].ID != id {
			continue
		}
		old := s.state.Entries[index].Status
		if (old == "completed" && status != "completed") || (old == "failed" && status != "failed") || ((old == "submitted" || old == "unknown") && status == "pending") {
			return fmt.Errorf("Attempted work cannot be reset for automatic submission.")
		}
		s.state.Entries[index].Status = status
		s.state.Entries[index].Code = code
		s.state.Entries[index].ResultFile = resultFile
		s.state.Entries[index].UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		return s.save()
	}
	return fmt.Errorf("Unknown batch item.")
}
func (s *Store) save() error {
	s.state.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	raw, err := json.Marshal(s.state)
	if err != nil {
		return fmt.Errorf("The batch checkpoint could not be encoded.")
	}
	return s.writeAtomic("state.json", append(raw, '\n'), true)
}
func (s *Store) writeAtomic(name string, raw []byte, replace bool) error {
	temporary, err := randomName()
	if err != nil {
		return err
	}
	file, err := s.root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("The private checkpoint temporary file could not be created.")
	}
	defer s.root.Remove(temporary)
	if _, err = file.Write(raw); err != nil {
		file.Close()
		return fmt.Errorf("The private checkpoint could not be written.")
	}
	if err = file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("The private checkpoint could not be synchronized.")
	}
	if file.Close() != nil {
		return fmt.Errorf("The private checkpoint could not be closed.")
	}
	if replace {
		if old, err := s.root.Lstat(name); err == nil && (!old.Mode().IsRegular() || checkPrivate(old) != nil) {
			return fmt.Errorf("The existing checkpoint is not a private regular file.")
		}
		err = s.root.Rename(temporary, name)
	} else {
		err = s.root.Link(temporary, name)
	}
	if err != nil {
		return fmt.Errorf("The private result could not be published without replacement.")
	}
	directory, err := s.root.Open(".")
	if err == nil {
		err = directory.Sync()
		directory.Close()
	}
	if err != nil && directorySyncRequired() {
		return fmt.Errorf("The private result directory could not be synchronized.")
	}
	return nil
}
func randomName() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("A private checkpoint name could not be generated.")
	}
	return ".tmp-" + hex.EncodeToString(raw), nil
}
func validStatus(value string) bool {
	switch value {
	case "pending", "not_submitted", "submitting", "unknown", "submitted", "completed", "failed":
		return true
	}
	return false
}

func (s *Store) WriteResult(id string, raw []byte) error {
	if !itemPattern.MatchString(id) || len(raw) > 8*1024*1024 || !json.Valid(raw) {
		return fmt.Errorf("The batch result is not valid bounded JSON.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeAtomic(id+".result.json", raw, false)
}
func (s *Store) ReadResult(id string) (map[string]any, error) {
	if !itemPattern.MatchString(id) {
		return nil, fmt.Errorf("Invalid result item ID.")
	}
	file, err := s.root.Open(id + ".result.json")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	link, linkErr := s.root.Lstat(id + ".result.json")
	if err != nil || linkErr != nil || !info.Mode().IsRegular() || link.Mode()&os.ModeSymlink != 0 || checkPrivate(info) != nil {
		return nil, fmt.Errorf("The private result file is unsafe.")
	}
	raw, err := io.ReadAll(io.LimitReader(file, 8*1024*1024+1))
	if err != nil || len(raw) > 8*1024*1024 {
		return nil, fmt.Errorf("The private result exceeds its safe limit.")
	}
	var result map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&result) != nil {
		return nil, fmt.Errorf("The private result is not valid JSON.")
	}
	return result, nil
}
func (s *Store) ItemDir(id string) (string, error) {
	if !itemPattern.MatchString(id) {
		return "", fmt.Errorf("Invalid item ID.")
	}
	name := id + ".jobs"
	if err := s.root.Mkdir(name, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", fmt.Errorf("A private item job directory could not be created.")
	}
	info, err := s.root.Lstat(name)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || checkPrivate(info) != nil {
		return "", fmt.Errorf("The item job directory is not owner-private.")
	}
	return filepath.Join(s.dir, name), nil
}

func (s *Store) ReplaceResult(id string, raw []byte) error {
	if !itemPattern.MatchString(id) || len(raw) > 8*1024*1024 || !json.Valid(raw) {
		return fmt.Errorf("The refreshed result is invalid.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeAtomic(id+".result.json", raw, true)
}
