// Package jobs keeps the minimum private recovery evidence for video jobs.
package jobs

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const maxRecordBytes = 8 * 1024

var (
	ErrNotFound  = errors.New("local job record not found")
	idPattern    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	queuePattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	modelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,255}$`)
)

// Record deliberately excludes prompts, credentials, URLs, prices and responses.
// ID is also the submission's Idempotency-Key. An empty QueueID is unresolved.
type Record struct {
	ID        string `json:"id"`
	Model     string `json:"model"`
	QueueID   string `json:"queue_id,omitempty"`
	State     string `json:"state"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// Store anchors file access to a private directory even if its path is renamed.
// Call Close when finished. Its mutex serializes updates within this instance.
type Store struct {
	dir  string
	root *os.Root
	mu   sync.Mutex
}

func DefaultDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", errors.New("cannot locate the job directory; select --jobs-dir")
	}
	return filepath.Join(dir, "askdodo", "jobs"), nil
}

func NewStore(dir string) (*Store, error) {
	if dir == "" {
		var err error
		dir, err = DefaultDir()
		if err != nil {
			return nil, err
		}
	}
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return nil, errors.New("cannot resolve the job directory")
	}
	if err := makeDirectory(absolute); err != nil {
		return nil, err
	}
	before, err := os.Lstat(absolute)
	if err != nil || checkDirectory(before) != nil {
		return nil, errors.New("job directory must be private, owned by the current user, and not a symbolic link")
	}
	root, err := os.OpenRoot(absolute)
	if err != nil {
		return nil, errors.New("cannot open the private job directory")
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(before, opened) || checkDirectory(opened) != nil {
		root.Close()
		return nil, errors.New("job directory changed while opening")
	}
	return &Store{dir: absolute, root: root}, nil
}

func (s *Store) Dir() string  { return s.dir }
func (s *Store) Close() error { return s.root.Close() }

// Create persists and syncs the submission identity before a caller can queue it.
func (s *Store) Create(model string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !modelPattern.MatchString(model) {
		return Record{}, errors.New("cannot record an invalid model ID")
	}
	id, err := newID()
	if err != nil {
		return Record{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	record := Record{ID: id, Model: model, State: "prepared", CreatedAt: now, UpdatedAt: now}
	if err := s.write(record, true); err != nil {
		return Record{}, err
	}
	return record, nil
}

// Update never changes a known queue identity or overwrites a terminal outcome.
func (s *Store) Update(id, state, queueID string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, err := s.load(id)
	if err != nil {
		return Record{}, err
	}
	queueID = strings.ToLower(queueID)
	if !validState(state) || (queueID != "" && !queuePattern.MatchString(queueID)) {
		return Record{}, errors.New("invalid job state or queue ID")
	}
	if record.QueueID != "" && queueID != "" && record.QueueID != queueID {
		return Record{}, errors.New("a known queue ID cannot be replaced")
	}
	if (record.State == "completed" || record.State == "failed") && record.State != state {
		return Record{}, errors.New("a terminal job outcome cannot be replaced")
	}
	if queueID != "" {
		record.QueueID = queueID
	}
	if (state == "submitted" || state == "completed") && record.QueueID == "" {
		return Record{}, errors.New("a submitted job must retain its queue ID")
	}
	record.State = state
	record.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := s.write(record, false); err != nil {
		return Record{}, err
	}
	return record, nil
}

// Bind retains the service's actual model and queue identity after submission.
// A service may return a different queue UUID from the Idempotency-Key.
func (s *Store) Bind(id, model, queueID string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, err := s.load(id)
	if err != nil {
		return Record{}, err
	}
	queueID = strings.ToLower(queueID)
	if !modelPattern.MatchString(model) || !queuePattern.MatchString(queueID) {
		return Record{}, errors.New("invalid submitted job identity")
	}
	if record.QueueID != "" && (record.QueueID != queueID || record.Model != model) {
		return Record{}, errors.New("a submitted job identity cannot be replaced")
	}
	if record.State == "completed" || record.State == "failed" {
		return Record{}, errors.New("a terminal job identity cannot be replaced")
	}
	record.Model, record.QueueID, record.State = model, queueID, "submitted"
	record.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := s.write(record, false); err != nil {
		return Record{}, err
	}
	return record, nil
}

func (s *Store) Load(id string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load(id)
}

func (s *Store) List() ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, err := s.root.Open(".")
	if err != nil {
		return nil, errors.New("cannot read the job directory")
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, errors.New("cannot list the job directory")
	}
	records := []Record{}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		record, err := s.load(strings.TrimSuffix(entry.Name(), ".json"))
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].CreatedAt < records[j].CreatedAt })
	return records, nil
}

func (s *Store) load(id string) (Record, error) {
	if !idPattern.MatchString(id) {
		return Record{}, errors.New("local job ID must be a UUIDv4")
	}
	name := id + ".json"
	before, err := s.root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return Record{}, ErrNotFound
	}
	if err != nil || checkRecord(before) != nil {
		return Record{}, errors.New("local job record must be a private regular file")
	}
	file, err := s.root.Open(name)
	if err != nil {
		return Record{}, errors.New("cannot open the local job record")
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(before, opened) || checkRecord(opened) != nil {
		return Record{}, errors.New("local job record changed while opening")
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxRecordBytes+1))
	if err != nil || len(raw) > maxRecordBytes {
		return Record{}, errors.New("cannot read the local job record within its size limit")
	}
	var record Record
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&record); err != nil {
		return Record{}, errors.New("local job record has an invalid format")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF || record.ID != id || validate(record) != nil {
		return Record{}, errors.New("local job record has invalid recovery information")
	}
	return record, nil
}

func (s *Store) write(record Record, create bool) error {
	if err := validate(record); err != nil {
		return err
	}
	id, err := newID()
	if err != nil {
		return err
	}
	name := record.ID + ".json"
	temporary := ".pending-" + id
	file, err := s.root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("cannot create a private temporary job record; no new submission is safe")
	}
	defer s.root.Remove(temporary)
	encodeErr := json.NewEncoder(file).Encode(record)
	if encodeErr == nil {
		encodeErr = file.Sync()
	}
	closeErr := file.Close()
	if encodeErr != nil || closeErr != nil {
		return errors.New("cannot persist the job record; no new submission is safe")
	}
	if create {
		// Link publishes a complete file atomically without overwriting a UUID.
		err = s.root.Link(temporary, name)
	} else {
		before, inspectErr := s.root.Lstat(name)
		if inspectErr != nil || checkRecord(before) != nil {
			return errors.New("local job record changed before saving")
		}
		err = s.root.Rename(temporary, name)
	}
	if err != nil {
		return errors.New("cannot atomically save the local job record; retain the known job identity")
	}
	if err := syncDirectory(s.root); err != nil {
		return errors.New("cannot sync the job directory; retain the known job identity")
	}
	return nil
}

func validate(record Record) error {
	if !idPattern.MatchString(record.ID) || !modelPattern.MatchString(record.Model) || !validState(record.State) {
		return errors.New("invalid local job recovery information")
	}
	if record.QueueID != "" && !queuePattern.MatchString(record.QueueID) {
		return errors.New("invalid queue ID in local job record")
	}
	created, err := time.Parse(time.RFC3339Nano, record.CreatedAt)
	if err != nil {
		return errors.New("invalid local job creation time")
	}
	updated, err := time.Parse(time.RFC3339Nano, record.UpdatedAt)
	if err != nil || updated.Before(created) || created.Location() != time.UTC || updated.Location() != time.UTC {
		return errors.New("invalid local job update time")
	}
	return nil
}

func validState(state string) bool {
	switch state {
	case "prepared", "submitting", "submitted", "submission_unknown", "completed", "failed":
		return true
	default:
		return false
	}
}

func newID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", errors.New("cannot create a random local job identity")
	}
	value[6] = (value[6] & 0x0f) | 0x40
	value[8] = (value[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", value[0:4], value[4:6], value[6:8], value[8:10], value[10:16]), nil
}

func makeDirectory(path string) error {
	for current := path; ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			parent := filepath.Dir(current)
			if parent == current {
				return errors.New("cannot locate the job directory parent")
			}
			if err := makeDirectory(parent); err != nil {
				return err
			}
			if err := os.Mkdir(current, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return errors.New("cannot create the job directory")
			}
			info, err = os.Lstat(current)
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("job directory and all parent directories must be directories without symbolic links")
		}
		if filepath.Dir(current) == current {
			return nil
		}
	}
}
