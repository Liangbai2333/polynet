// Package filestest checks in tests who has access to a file or folder.
package filestest

import "testing"

// Private fails t if others than the account that runs the test have access to
// the file or folder at path. On Windows, the system and administrators may have
// it too.
func Private(t testing.TB, path string) {
	t.Helper()
	private(t, path)
}

// Descriptor returns who has access to the file or folder at path, to see whether
// that changes.
func Descriptor(t testing.TB, path string) string {
	t.Helper()
	return descriptor(t, path)
}

// Link makes a link at path that leads to target. On Windows it is a junction, which
// everybody may make, if target is a folder. If it is a file, the test is skipped
// for those who may not make a link to it.
func Link(t testing.TB, target, path string) {
	t.Helper()
	link(t, target, path)
}

// ReadOnly keeps everybody from adding, renaming and deleting anything in the
// folder dir, until undo is called or the test ends. It skips the test for root on
// Unix, whom nothing keeps from that.
func ReadOnly(t testing.TB, dir string) (undo func()) {
	t.Helper()
	return restrict(t, dir, false)
}

// Unreadable keeps everybody from reading the file, or seeing what is in the
// folder, at path. Otherwise it is like ReadOnly.
func Unreadable(t testing.TB, path string) (undo func()) {
	t.Helper()
	return restrict(t, path, true)
}

// Share gives everybody access to the file or folder at path.
func Share(t testing.TB, path string) {
	t.Helper()
	share(t, path)
}
