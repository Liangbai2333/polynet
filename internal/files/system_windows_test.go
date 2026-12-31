//go:build systest

package files

import (
	"bufio"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/liangbai2333/polynet/internal/files/filestest"
)

// say says what came out of doing something.
func say(err error) {
	if err != nil {
		filestest.Say("%s", strings.TrimSuffix(errors.Unwrap(err).Error(), "."))
	} else {
		filestest.Say("done")
	}
}

// userPart is what another user does.
func userPart(args []string) {
	path := args[1]
	switch args[0] {
	case "mkdir":
		say(os.Mkdir(path, 0o700))
	case "write":
		say(os.WriteFile(path, []byte("theirs"), 0o600))
	case "junction":
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", path, args[2]).CombinedOutput(); err != nil {
			filestest.Say("%v: %s", err, out)
		} else {
			filestest.Say("done")
		}
	case "symlink":
		say(os.Symlink(args[2], path))
	case "link":
		say(os.Link(args[2], path))
	case "hold":
		// A folder that is open to everybody, and is not later on.
		root, err := os.OpenRoot(path)
		if err != nil {
			panic(err)
		}
		say(root.WriteFile("before", nil, 0o600))
		say(root.Remove("before"))
		bufio.NewReader(os.Stdin).ReadString('\n')
		say(root.WriteFile("after", nil, 0o600))
		say(root.Mkdir("after", 0o700))
	case "spy":
		// Whatever can be done with a folder and what is in it, by its full path.
		_, err := os.ReadDir(path)
		say(err)
		say(os.WriteFile(filepath.Join(path, "new"), nil, 0o600))
		say(os.Rename(path, path+"-2"))
		say(os.Remove(path))
		say(change(path))
		for _, name := range args[2:] {
			file := filepath.Join(path, name)
			_, err := os.ReadFile(file)
			say(err)
			f, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND, 0)
			f.Close()
			say(err)
			say(os.Remove(file))
			say(os.Rename(file, path+"-2"))
			say(change(file))
		}
	}
}

// change gives everybody access to path, if this account may do that.
func change(path string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	for _, right := range []uint32{windows.WRITE_DAC, windows.WRITE_OWNER} {
		h, err := windows.CreateFile(name, right, 7, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if err == nil {
			windows.CloseHandle(h)
			return nil
		}
		if err != windows.ERROR_ACCESS_DENIED {
			return &fs.PathError{Op: "open", Path: path, Err: err}
		}
	}
	return &fs.PathError{Op: "open", Path: path, Err: windows.ERROR_ACCESS_DENIED}
}

const (
	done   = "done"
	denied = "Access is denied"
)

// nothing is what a spy says who cannot do any of the 5 things with any of n paths.
func nothing(n int) string {
	return strings.TrimSuffix(strings.Repeat(denied+"\n", 5*n), "\n")
}

// inProgramData returns the path of a folder there that does not exist, like the
// one of the installed service.
func inProgramData(t *testing.T) string {
	t.Helper()
	data, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(data, "polynet-test-"+rand.Text()[:8])
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

// TestSystemPrivateDir has a standard user try what they can with the folder of
// the service, before and after there is one.
func TestSystemPrivateDir(t *testing.T) {
	if args := filestest.Part(); args != nil {
		userPart(args)
		return
	}
	a := filestest.NewAccounts(t)
	user := func(want string, args ...string) {
		t.Helper()
		if got := filestest.Run(t, a.Standard, "TestSystemPrivateDir", args...); got != want {
			t.Fatalf("%q: %s, want %s", args, got, want)
		}
	}
	// What a link leads to, which must stay as it is.
	target := inProgramData(t)
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	precious := filepath.Join(target, "precious")
	write(t, precious, "text")
	before := []string{filestest.Descriptor(t, target), filestest.Descriptor(t, precious)}
	unchanged := func(when string) {
		t.Helper()
		if after := []string{filestest.Descriptor(t, target), filestest.Descriptor(t, precious)}; fmt.Sprint(after) != fmt.Sprint(before) {
			t.Errorf("%s: the target of a link changed from %q to %q", when, before, after)
		}
		check(t, precious, "text")
	}

	t.Run("their folder", func(t *testing.T) {
		dir := inProgramData(t)
		user(done, "mkdir", dir)
		user(done, "write", filepath.Join(dir, "config.json"))
		refused(t, PrivateDir(dir, false), notOurs, dir)
		check(t, filepath.Join(dir, "config.json"), "theirs")
		// It is still theirs if they let us have it.
		filestest.Describe(t, dir, "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
		refused(t, PrivateDir(dir, false), notOurs, dir)
	})
	t.Run("their link", func(t *testing.T) {
		dir := inProgramData(t)
		user(done, "junction", dir, target)
		refused(t, PrivateDir(dir, false), isLink, dir)
		unchanged("a junction instead of the folder")
		user("A required privilege is not held by the client", "symlink", dir+"-2", target)
	})
	t.Run("in an administrator's folder", func(t *testing.T) {
		dir := inProgramData(t)
		// Made by hand, so that others can make files there as in ProgramData.
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		sub := filepath.Join(dir, "state")
		if err := os.Mkdir(sub, 0o700); err != nil {
			t.Fatal(err)
		}
		for _, dir2 := range []string{dir, sub} {
			for _, args := range [][]string{
				{"write", filepath.Join(dir2, "config.json")},
				{"mkdir", filepath.Join(dir2, "logs")},
				{"junction", filepath.Join(dir2, "logs"), target},
			} {
				user(done, args...)
				why := notOurs
				if args[0] == "junction" {
					why = isLink
				}
				for range 2 {
					refused(t, PrivateDir(dir, false), why, args[1])
				}
				unchanged(args[0])
				if err := os.Remove(args[1]); err != nil {
					t.Fatal(err)
				}
				// It has been closed to them. Open it for the next one.
				for _, d := range []string{dir, sub} {
					filestest.Describe(t, d, "D:AI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICIIO;FA;;;CO)(A;OICI;0x1200a9;;;BU)(A;CI;0x116;;;BU)")
				}
			}
		}
		// A hard link to a file that is not theirs takes rights on that file.
		user(denied, "link", filepath.Join(dir, "link"), precious)

		holder := filestest.Start(t, a.Standard, "TestSystemPrivateDir", "hold", sub)
		holder.Await(2) // now they have the folder open
		if err := PrivateDir(dir, false); err != nil {
			t.Fatal(err)
		}
		if got, want := holder.Wait(), strings.Join([]string{done, done, denied, denied}, "\n"); got != want {
			t.Errorf("with the folder open from before: %q, want %q", got, want)
		}
		write(t, filepath.Join(sub, "key"), "ours")
		user(nothing(2), "spy", dir, `state\key`)
		user(nothing(1), "spy", sub)
	})
	t.Run("ours", func(t *testing.T) {
		dir := inProgramData(t)
		sub := filepath.Join(dir, "state")
		for _, d := range []string{dir, sub} {
			if err := PrivateDir(d, false); err != nil {
				t.Fatal(err)
			}
		}
		write(t, filepath.Join(dir, "config.json"), "ours")
		write(t, filepath.Join(sub, "key"), "ours")
		for i := range 3 {
			switch i {
			case 1:
				if err := PrivateDir(dir, false); err != nil {
					t.Fatal(err)
				}
			case 2: // as from another folder
				filestest.Share(t, filepath.Join(dir, "config.json"))
				if err := PrivateDir(dir, false); err != nil {
					t.Fatal(err)
				}
			}
			user(nothing(3), "spy", dir, "config.json", `state\key`)
			if got := filestest.Run(t, a.Limited, "TestSystemPrivateDir", "spy", dir, "config.json"); strings.Contains(got, done) {
				t.Errorf("an administrator's other programs: %s", got)
			}
		}
		check(t, filepath.Join(dir, "config.json"), "ours")
		check(t, filepath.Join(sub, "key"), "ours")
	})
}
