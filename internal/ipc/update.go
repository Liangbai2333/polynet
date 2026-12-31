package ipc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"connectrpc.com/connect/v2"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	rpc "github.com/liangbai2333/polynet/internal/gen/polynet/v1/polynetv1connect"
	"github.com/liangbai2333/polynet/internal/update"
)

// updateLimits are the limits of an UpdateDaemon request once the daemon wants
// the program. Until then, and for the size of each message, it has the same as
// any other request. Tests change them.
var updateLimits = struct {
	size    int64         // of the request, with what is around the program
	message time.Duration // until the next message is there
	total   time.Duration // until the last one is
}{update.MaxProgram + 16<<20, 15 * time.Second, time.Minute}

// upload is the body of an UpdateDaemon request.
type upload struct {
	io.ReadCloser // body, up to a limit
	body          io.ReadCloser
	w             http.ResponseWriter
	end           time.Time // zero as long as the limits are those of any request
}

type uploadKey struct{}

// withUpload returns r with an upload for its body, which UpdateDaemon finds in
// its context.
func withUpload(w http.ResponseWriter, r *http.Request) *http.Request {
	u := &upload{ReadCloser: http.MaxBytesReader(w, r.Body, maxRequest), body: r.Body, w: w}
	r = r.WithContext(context.WithValue(r.Context(), uploadKey{}, u))
	r.Body = u
	return r
}

// next allows the client to send another message.
func (u *upload) next() error {
	now := time.Now()
	if u.end.IsZero() {
		u.end = now.Add(updateLimits.total)
		u.ReadCloser = http.MaxBytesReader(u.w, u.body, updateLimits.size)
	}
	deadline := now.Add(updateLimits.message)
	if u.end.Before(deadline) {
		deadline = u.end
	}
	return http.NewResponseController(u.w).SetReadDeadline(deadline)
}

// program reads the program from the messages of an UpdateDaemon request.
type program struct {
	stream rpc.PolynetServiceUpdateDaemonServerStream
	upload *upload
	rest   []byte // of the message before
	err    error  // why there are no more messages
}

func (p *program) Read(b []byte) (int, error) {
	for len(p.rest) == 0 && p.err == nil {
		p.rest, p.err = p.receive()
	}
	if len(p.rest) == 0 {
		return 0, p.err
	}
	n := copy(b, p.rest)
	p.rest = p.rest[n:]
	return n, nil
}

func (p *program) receive() ([]byte, error) {
	if err := p.upload.next(); err != nil {
		return nil, fmt.Errorf("waiting for the program: %w", err)
	}
	msg, err := p.stream.Receive()
	switch {
	case errors.Is(err, io.EOF):
		return nil, io.EOF
	case err != nil:
		return nil, err
	case len(msg.Signature) > 0:
		return nil, update.Untrusted("there is a second signature")
	}
	return msg.Program, nil
}

func (s *service) UpdateDaemon(ctx context.Context, stream rpc.PolynetServiceUpdateDaemonServerStream) (*pb.UpdateDaemonResponse, error) {
	upload, ok := ctx.Value(uploadKey{}).(*upload)
	if !ok {
		return nil, s.rpcError(errors.New("an update without its request"), false)
	}
	first, err := stream.Receive()
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	switch n := len(first.GetSignature()); {
	case n == 0:
		return nil, s.rpcError(update.Untrusted("there is no signature"), false)
	case n > update.MaxSignature:
		return nil, s.rpcError(update.Untrusted("the signature is too large"), false)
	}
	err = s.backend.UpdateDaemon(ctx, first.Signature, &program{stream: stream, upload: upload, rest: first.Program})
	// The request itself can be wrong, or end too early.
	if failed, ok := errors.AsType[*connect.Error](err); ok {
		return nil, failed
	}
	return &pb.UpdateDaemonResponse{}, s.rpcError(err, false)
}
