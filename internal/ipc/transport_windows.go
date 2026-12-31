package ipc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/tailscale/go-winio"
	"golang.org/x/sys/windows"
)

const (
	pipePrefix = `\\.\pipe\`

	// Only administrators and the system can make a pipe whose name starts like
	// this. The one of the installed service does; see config.DefaultPaths.
	reservedPrefix = pipePrefix + `ProtectedPrefix\Administrators\`

	// pipeBuffer is how much one side can write before the other one reads.
	pipeBuffer = 64 << 10
)

// clientRights is what a client may do with the pipe: read, write, and see whose
// it is. GENERIC_WRITE would be more than that. It includes FILE_APPEND_DATA,
// which for a pipe is the right to make another instance of it
// (FILE_CREATE_PIPE_INSTANCE). Whoever has that can serve the next client in our
// place, and get the passwords that it sends.
const clientRights = windows.FILE_READ_DATA | windows.FILE_WRITE_DATA | windows.FILE_READ_ATTRIBUTES |
	windows.READ_CONTROL | windows.SYNCHRONIZE

// listen makes the pipe called path. It fails if there is one already.
//
// Every account (AU) can connect to a reserved name, like to the socket on Unix,
// and then hears from us whether it may use Polynet. Any other name is that of a
// daemon with --dev, which is only for the account that runs it.
//
// Other computers cannot connect: go-winio makes every instance with
// PIPE_REJECT_REMOTE_CLIENTS. The list does not refuse the group NETWORK for
// that. Those who log in to this computer with SSH are in it too, and what they
// run here may use Polynet if their account may.
func listen(path string) (net.Listener, error) {
	if !hasPrefix(path, pipePrefix) {
		return nil, notPipe(path)
	}
	access := "O:BAD:P(A;;FA;;;SY)(A;;FA;;;BA)" + fmt.Sprintf("(A;;%#x;;;AU)", clientRights)
	if !hasPrefix(path, reservedPrefix) {
		access = fmt.Sprintf("O:%[1]sD:P(A;;FA;;;%[1]s)", ownID())
	}
	l, err := winio.ListenPipe(path, &winio.PipeConfig{SecurityDescriptor: access, InputBufferSize: pipeBuffer, OutputBufferSize: pipeBuffer})
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return nil, fmt.Errorf("another program has this pipe already, or this account may not make it: %w", err)
	}
	if err != nil {
		return nil, err
	}
	return pipeListener{l}, nil
}

// pipeListener does not let an HTTP server stop because making the next instance
// of the pipe failed, for example because others have too many connections open.
// The server waits for a moment and tries again.
type pipeListener struct{ net.Listener }

func (l pipeListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if errors.Is(err, net.ErrClosed) {
		return nil, err
	}
	if err != nil {
		return nil, temporaryError{err}
	}
	return newPipeConn(c)
}

type temporaryError struct{ error }

func (temporaryError) Timeout() bool   { return false }
func (temporaryError) Temporary() bool { return true }

// pipeConn is one end of a pipe. It says that a deadline is over with the error
// that net.Conn promises, by which HTTP servers and clients know it.
type pipeConn struct {
	net.Conn
	handle windows.Handle // valid until Close
}

func newPipeConn(c net.Conn) (net.Conn, error) {
	pipe, ok := c.(interface{ Fd() uintptr })
	if !ok { // not reached: go-winio's have it
		c.Close()
		return nil, errors.ErrUnsupported
	}
	return &pipeConn{c, windows.Handle(pipe.Fd())}, nil
}

func (c *pipeConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	return n, deadlineError(err)
}

func (c *pipeConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	return n, deadlineError(err)
}

func deadlineError(err error) error {
	if err == winio.ErrTimeout {
		return os.ErrDeadlineExceeded
	}
	return err
}

func remove(string) error { return nil } // a pipe goes with its last handle

// dial connects to the pipe called path, if whoever has made it may know what we
// send: the system, an administrator, or ourselves. Others can have made one with
// a name that is not reserved, before a daemon with --dev did.
//
// The other side can see who we are, but not act as us.
func dial(ctx context.Context, path string) (net.Conn, error) {
	fail := func(err error) error { return &net.OpError{Op: "dial", Net: "pipe", Err: err} }
	if !hasPrefix(path, pipePrefix) {
		return nil, fail(notPipe(path))
	}
	c, err := winio.DialPipeAccessImpLevel(ctx, path, clientRights, winio.PipeImpLevelIdentification)
	if err == nil {
		c, err = newPipeConn(c)
	}
	if err != nil {
		return nil, fail(err)
	}
	if err := checkOwner(c.(*pipeConn).handle); err != nil {
		c.Close()
		return nil, fail(err)
	}
	return c, nil
}

// checkOwner returns an error if somebody else has made the pipe that we are
// connected to. It asks for the owner, whom nobody can choose freely: it is the
// account itself or, for administrators only, their group. All instances of a pipe
// have the owner of the first one. We let nobody else make another instance of
// ours, so the owner is also who is at the other end.
func checkOwner(pipe windows.Handle) error {
	sd, err := windows.GetSecurityInfo(pipe, windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	if owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) || owner.IsWellKnown(windows.WinLocalSystemSid) || owner.String() == ownID() {
		return nil
	}
	return errors.New("the pipe belongs to another user")
}

// hasPrefix ignores case, as Windows does in names of pipes.
func hasPrefix(path, prefix string) bool {
	return len(path) >= len(prefix) && strings.EqualFold(path[:len(prefix)], prefix)
}

func notPipe(path string) error {
	return fmt.Errorf(`%s is not the name of a pipe on this computer, like %spolynet`, path, pipePrefix)
}
