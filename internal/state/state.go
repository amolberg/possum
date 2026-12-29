// Package state remembers, across processes and crashes, what has to be put
// back when the PC wakes up.
package state

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/amolberg/possum/internal/display"
	"github.com/amolberg/possum/internal/openrgb"
)

// State exists on disk while the PC is playing dead, and afterwards if not
// everything could be restored.
type State struct {
	Since    time.Time                  `json:"since"`
	BootID   string                     `json:"boot_id"`
	Watcher  int                        `json:"watcher,omitempty"` // PID
	Devices  map[string]json.RawMessage `json:"devices,omitempty"` // snapshots by device ID
	Monitors []display.Monitor          `json:"monitors,omitempty"`
	OpenRGB  *openrgb.Process           `json:"openrgb,omitempty"` // server to keep using
	Warnings []string                   `json:"warnings,omitempty"`
}

// Asleep reports whether the PC is playing dead right now.
func (st *State) Asleep() bool {
	return st != nil && st.Watcher != 0 && st.BootID == BootID()
}

// Store is the directory that holds possum's state.
type Store struct{ dir string }

// Open returns the store in $XDG_STATE_HOME/possum, creating it if needed.
func Open() (*Store, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		base = filepath.Join(home, ".local", "state")
	}
	dir := filepath.Join(base, "possum")
	return &Store{dir}, os.MkdirAll(dir, 0o700)
}

// Lock keeps other possum processes from changing hardware at the same time.
// It is released by calling the returned function, or when the process ends.
func (s *Store) Lock() (func(), error) {
	f, err := os.OpenFile(filepath.Join(s.dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX)
		if err != unix.EINTR {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

// Load returns the current state, or nil if there is nothing to restore.
func (s *Store) Load() (*State, error) {
	data, err := os.ReadFile(s.path())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var st State
	return &st, json.Unmarshal(data, &st)
}

// Save writes the state so that it survives a crash or power loss.
func (s *Store) Save(st *State) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return s.write(s.path(), data)
}

// Clear records that everything is restored.
func (s *Store) Clear() error {
	err := os.Remove(s.path())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Lights returns whether decorative lighting should be on while awake. chosen
// is false if the user never ran "possum lights".
func (s *Store) Lights() (on, chosen bool) {
	data, err := os.ReadFile(filepath.Join(s.dir, "lights"))
	if err != nil {
		return true, false
	}
	return strings.TrimSpace(string(data)) != "off", true
}

// SetLights remembers the user's choice.
func (s *Store) SetLights(on bool) error {
	choice := "off\n"
	if on {
		choice = "on\n"
	}
	return s.write(filepath.Join(s.dir, "lights"), []byte(choice))
}

// Path returns the location of another file in the state directory.
func (s *Store) Path(name string) string { return filepath.Join(s.dir, name) }

func (s *Store) path() string { return filepath.Join(s.dir, "asleep.json") }

func (s *Store) write(path string, data []byte) error {
	f, err := os.OpenFile(path+".tmp", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// BootID identifies the current boot.
func BootID() string {
	id, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(id))
}
