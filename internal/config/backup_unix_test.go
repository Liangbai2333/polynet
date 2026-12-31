//go:build unix

package config

import (
	"os"
	"syscall"
	"testing"

	"github.com/liangbai2333/polynet/internal/files/filestest"
)

// TestBackupUmask: the copy is private whatever the umask is.
func TestBackupUmask(t *testing.T) {
	defer syscall.Umask(syscall.Umask(0))
	path := writeTemp(t, backupBefore)
	b, err := TakeBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	filestest.Private(t, BackupPath(path))
	if err := os.WriteFile(path, []byte(backupAfter), 0o644); err != nil {
		t.Fatal(err)
	}
	restore(t, b, true)
	filestest.Private(t, path)
}
