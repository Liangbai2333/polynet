package ipc

import (
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/proto"

	rpc "github.com/liangbai2333/polynet/internal/gen/polynet/v1/polynetv1connect"
	"github.com/liangbai2333/polynet/internal/problem"
)

// Listen returns the listener for the local API at path, one of config.Paths. The
// daemon must already hold its single-instance lock.
//
// Every connection must say who is at the other end: see peerOf.
func Listen(path string) (net.Listener, error) { return listen(path) }

// Remove removes what Listen leaves at path when the listener closes. The daemon
// does it last when it stops, so that a path that is gone means a daemon that is
// gone.
func Remove(path string) error { return remove(path) }

const maxRequest = 1 << 20

type service struct {
	backend Backend // nil while the daemon waits for its configuration file
	dev     bool
	self    string // the ID of the account that this process runs as
	logger  *slog.Logger
}

// NewServer returns an HTTP server for use with Listen. Close stops active
// watches too. In dev mode only the daemon's own user may make calls.
func NewServer(backend Backend, dev bool, logger *slog.Logger) *http.Server {
	if logger == nil {
		logger = slog.Default()
	}
	s := &service{backend: backend, dev: dev, self: ownID(), logger: logger}
	return s.server()
}

// NewWaitingServer is NewServer for a daemon that waits until its configuration
// file is valid. It does nothing but answer every call with the problems that the
// file has at that moment; see ConfigProblems. The operators are in the file, so
// it does not know any: outside of dev mode, only root and administrators hear
// about the problems.
func NewWaitingServer(problems func() []problem.Problem, dev bool, logger *slog.Logger) *http.Server {
	s := &service{dev: dev, self: ownID(), logger: logger}
	return s.guard(func(w http.ResponseWriter, r *http.Request) {
		_ = errorWriter.Write(w, r, problemError(waitingForConfig, firstProblems(problems())))
	})
}

// maxProblems is how many bytes of problems a waiting server sends. With gRPC they
// are in a header, in base64, and the library of the Mac app closes the connection
// if the headers have more than 16 KB.
const maxProblems = 8 << 10

// firstProblems returns as many of the problems as can be sent, and at least one.
func firstProblems(problems []problem.Problem) []problem.Problem {
	size := 0
	for i, p := range problems {
		// Around each one is the name of its type.
		if size += proto.Size(protoProblem(p)) + 64; size > maxProblems && i > 0 {
			return problems[:i]
		}
	}
	return problems
}

func (s *service) server() *http.Server {
	server := connect.NewServer()
	rpc.RegisterPolynetServiceHandler(server, s)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server, connecthttp.WithReadMaxBytes(maxRequest))
	return s.guard(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == rpc.PolynetServiceUpdateDaemonProcedure {
			r = withUpload(w, r)
		} else {
			r.Body = http.MaxBytesReader(w, r.Body, maxRequest)
		}
		mux.ServeHTTP(w, r)
	})
}

var errorWriter = connecthttp.NewErrorWriter()

// guard returns a server that has answer reply to those who may use Polynet, and
// refuses everybody else.
func (s *service) guard(answer http.HandlerFunc) *http.Server {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Check before reading, decompressing or decoding the request.
		if err := s.authorize(r.Context()); err != nil {
			_ = errorWriter.Write(w, r, err)
			return
		}
		answer(w, r)
	})

	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	return &http.Server{
		Handler:           handler,
		Protocols:         protocols,
		ConnContext:       s.connContext,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    32 << 10,
		// No absolute WriteTimeout: watches may live indefinitely.
		// Suppress net/http diagnostics that could include request data.
		ErrorLog: log.New(io.Discard, "", 0),
	}
}
