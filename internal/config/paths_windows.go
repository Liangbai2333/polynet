package config

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// systemPipe has a name that only administrators and the system can give to a
// pipe. With any other name, another user could make the pipe before the daemon
// does, and answer in its place.
const systemPipe = `\\.\pipe\ProtectedPrefix\Administrators\Polynet\polynet`

// devSocket is different for each directory, and so for each user.
func devSocket(dir string) string {
	sum := sha256.Sum256([]byte(dir))
	return `\\.\pipe\polynet-dev-` + hex.EncodeToString(sum[:8])
}

func systemPaths() (Paths, error) {
	// Not from the environment, which whoever starts a program decides.
	data, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return Paths{}, fmt.Errorf("config: finding the ProgramData folder: %w", err)
	}
	dir := filepath.Join(data, "Polynet")
	return Paths{
		Config: filepath.Join(dir, "config.json"),
		State:  filepath.Join(dir, "state"),
		Log:    filepath.Join(dir, "logs", "polynet.log"),
		Socket: systemPipe,
	}, nil
}
