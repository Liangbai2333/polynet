package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/liangbai2333/polynet/apps/desktop/internal/release"
	"github.com/liangbai2333/polynet/internal/files"
)

// Preferences are what the app keeps for this user until the next time. Other
// versions of it read the same file: a field can be added, but keeps its name.
type Preferences struct {
	UpdateChecks    UpdateChecks    `json:"updateChecks,omitempty"`
	LastUpdateCheck time.Time       `json:"lastUpdateCheck,omitzero"` // also if it did not work
	NewestVersion   release.Version `json:"newestVersion,omitzero"`   // that it found
}

// UpdateChecks is what the user wants. Until they have said that, it is empty.
type UpdateChecks string

const (
	ChecksDaily UpdateChecks = "daily"
	ChecksNever UpdateChecks = "never"
)

// readPreferences returns the zero ones if there are none, or if they cannot be
// read: then the app asks once more.
func readPreferences(path string) (p Preferences) {
	data, err := files.ReadFile(path)
	if err != nil || json.Unmarshal(data, &p) != nil {
		return Preferences{}
	}
	return p
}

func (p Preferences) write(path string) error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	// WriteFile would make a folder that only administrators can enter, should the
	// app run as one just this time.
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return files.WriteFile(path, append(data, '\n'))
}
