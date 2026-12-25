package flutterwavesandbox

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type Event struct {
	Kind string `json:"kind"`
	ID   int64  `json:"id"`
}

func (e Event) filename() string { return fmt.Sprintf("%s-%d.json", e.Kind, e.ID) }
func (e Event) valid() bool      { return e.ID > 0 && (e.Kind == "charge" || e.Kind == "transfer") }

type Inbox struct {
	Dir    string
	Secret string
}

func (i Inbox) Init() error {
	if len(i.Secret) < 32 || strings.TrimSpace(i.Secret) != i.Secret {
		return errors.New("webhook secret must be at least 32 characters")
	}
	return ensureDir(i.Dir)
}
func ensureDir(dir string) error {
	if dir == "" {
		return errors.New("inbox directory required")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	s, e := os.Lstat(dir)
	if e != nil || !s.IsDir() || s.Mode().Perm()&0077 != 0 {
		return errors.New("inbox must be a private directory (0700)")
	}
	return nil
}

// Atomic, durable, immutable event key; duplicate delivery is harmless. Only ID and event kind are retained.
func write(dir, name string, v any, replace bool) error {
	if err := ensureDir(dir); err != nil {
		return err
	}
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, ".event-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(append(b, '\n')); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	dest := filepath.Join(dir, name)
	if replace {
		e = os.Rename(f.Name(), dest)
	} else {
		e = os.Link(f.Name(), dest)
		if errors.Is(e, os.ErrExist) {
			e = nil
		}
	}
	if e != nil {
		return e
	}
	d, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}
func (i Inbox) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	h := r.Header.Values("verif-hash")
	if len(i.Secret) < 32 || len(h) != 1 || subtle.ConstantTimeCompare([]byte(i.Secret), []byte(h[0])) != 1 {
		w.WriteHeader(401)
		return
	}
	b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if e != nil {
		w.WriteHeader(400)
		return
	}
	var p struct {
		Event string `json:"event"`
		Data  struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal(b, &p) != nil {
		w.WriteHeader(400)
		return
	}
	kind := ""
	switch p.Event {
	case "charge.completed":
		kind = "charge"
	case "transfer.completed":
		kind = "transfer"
	default:
		w.WriteHeader(200)
		return
	}
	ev := Event{kind, p.Data.ID}
	if !ev.valid() {
		w.WriteHeader(400)
		return
	}
	if write(i.Dir, ev.filename(), ev, false) != nil {
		w.WriteHeader(503)
		return
	}
	w.WriteHeader(200)
}
func (i Inbox) Events() ([]Event, error) {
	if e := ensureDir(i.Dir); e != nil {
		return nil, e
	}
	files, e := os.ReadDir(i.Dir)
	if e != nil {
		return nil, e
	}
	var events []Event
	for _, f := range files {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		info, e := f.Info()
		if e != nil || !info.Mode().IsRegular() || info.Size() > 1024 {
			return nil, errors.New("unexpected inbox file")
		}
		b, e := os.ReadFile(filepath.Join(i.Dir, f.Name()))
		if e != nil {
			return nil, e
		}
		var v Event
		if json.Unmarshal(b, &v) != nil || !v.valid() || v.filename() != f.Name() {
			return nil, errors.New("invalid inbox event")
		}
		events = append(events, v)
	}
	return events, nil
}
func (i Inbox) SaveEvidence(e Evidence) error {
	if e.LedgerPosted || e.Environment != "test" || e.ExpectedMatched || !(Event{e.Kind, e.ID}).valid() {
		return errors.New("invalid unbound evidence")
	}
	return write(filepath.Join(i.Dir, "verified"), (Event{e.Kind, e.ID}).filename(), e, true)
}
