package logs

import (
	"os"
	"path/filepath"
	"strconv"

	"github.com/liangbai2333/polynet/internal/files"
)

// rotator is the log file. It renames the file to path.1, path.1 to path.2
// and so on before a write would make it larger than maxSize, keeping
// backups rotated files. Its owner serializes calls.
type rotator struct {
	path    string
	maxSize int64
	backups int

	f    *os.File // nil from rotate until Write opens the next file
	size int64
}

func openRotator(path string, maxSize int64, backups int) (*rotator, error) {
	if err := files.MkdirAll(filepath.Dir(path)); err != nil {
		return nil, err
	}
	r := &rotator{path: path, maxSize: maxSize, backups: backups}
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *rotator) open() error {
	f, err := os.OpenFile(r.path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	r.f, r.size = f, fi.Size()
	return nil
}

// Write writes p, one formatted record, rotating first if needed.
func (r *rotator) Write(p []byte) (int, error) {
	if r.size > 0 && r.size+int64(len(p)) > r.maxSize {
		r.rotate()
	}
	if r.f == nil {
		if err := r.open(); err != nil {
			return 0, err
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

// rotate closes the file and shifts the rotated files by one, dropping the
// oldest. Write then opens a new file. If renaming fails, Write reopens
// the same file and the next write tries again.
func (r *rotator) rotate() {
	r.Close()
	for i := r.backups - 1; i >= 1; i-- {
		files.Rename(r.backup(i), r.backup(i+1)) // fails harmlessly if missing
	}
	files.Rename(r.path, r.backup(1))
}

func (r *rotator) backup(i int) string {
	return r.path + "." + strconv.Itoa(i)
}

func (r *rotator) Close() error {
	if r.f == nil {
		return nil
	}
	err := r.f.Close()
	r.f = nil
	return err
}
