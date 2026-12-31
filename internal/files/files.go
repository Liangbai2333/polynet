// Package files is what Unix and Windows do differently with the files that
// Polynet keeps: making folders private, and replacing or renaming a file that
// somebody else has open.
//
// On Unix a folder that only its owner can enter protects all that is in it. On
// Windows it does not: whoever knows the path of a file in it can open it if the
// file itself allows that. New files get the access list of the folder that they
// are made in, so nothing here has to be done for each of them.
package files

import "os"

// PrivateDir creates dir if it is missing, with the folders above it that are
// missing too, and gives access to it and to everything in it to those only who
// may have it: root, on Windows the system and administrators, or with dev the
// account that this process runs as.
//
// The folder above can be one in which everybody may make folders, like
// ProgramData on Windows. If somebody else has made dir first, PrivateDir returns
// an error on Windows, and dir must not be used: see private_windows.go. The
// folder above must not be one in which others can rename or delete what is not
// theirs.
func PrivateDir(dir string, dev bool) error { return privateDir(dir, dev) }

// MkdirAll creates dir if it is missing, with the folders above it that are
// missing too, so that only the account of this process has access: on Windows
// only the system and administrators, if this process has their rights. It does
// not look at a folder that is there.
func MkdirAll(dir string) error { return mkdirAll(dir) }

// ReadFile is os.ReadFile, but does not keep others from replacing or renaming
// the file while it is read, which on Windows os.ReadFile does.
func ReadFile(path string) ([]byte, error) { return readFile(path) }

// OpenAppend opens the file at path to write at its end, and creates it if it is
// missing. If there is a link, it does not write to what that leads to. Others can
// replace, rename and delete the file while it is open.
func OpenAppend(path string) (*os.File, error) { return openAppend(path) }

// Rename is os.Rename for two paths in the same folder. On Windows it also works
// while others have one of the files open, if they opened it like ReadFile.
func Rename(from, to string) error { return rename(from, to) }

// Replace is Rename, but should it not work because another program has one of
// the files open, it tries again for a moment. It also makes sure that losing
// power does not bring the old file back, if the system can do that.
func Replace(from, to string) error { return replace(from, to) }

// RemoveAll is os.RemoveAll, but should it not work because another program has a
// file open, or because the system still has a program that has just ended, it
// tries again for a moment.
func RemoveAll(path string) error { return removeAll(path) }

// InUse reports whether err, of changing a file, can mean that somebody has it
// open, or that it is a program that runs. On Unix neither is a problem.
func InUse(err error) bool { return inUse(err) }
