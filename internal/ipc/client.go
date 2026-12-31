package ipc

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/connect/v2/connectproto"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	rpc "github.com/liangbai2333/polynet/internal/gen/polynet/v1/polynetv1connect"
	"github.com/liangbai2333/polynet/internal/problem"
)

// NewClient connects only to the local API at path, one of config.Paths. The
// first call dials it.
func NewClient(path string, opts ...connecthttp.Option) rpc.PolynetServiceClient {
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	client := &http.Client{Transport: &http.Transport{
		Protocols: protocols,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			return dial(ctx, path)
		},
		IdleConnTimeout:       time.Minute,
		ResponseHeaderTimeout: 30 * time.Second,
	}}
	transport := connecthttp.NewTransport(client, "http://localhost", opts...)
	return rpc.NewPolynetServiceClient(connect.NewClient(transport))
}

// Problems returns the Problem details in wire order, skipping other types.
func Problems(err error) []*pb.Problem {
	var rpcErr *connect.Error
	if !errors.As(err, &rpcErr) {
		return nil
	}
	var out []*pb.Problem
	for _, detail := range rpcErr.Details() {
		msg, err := connectproto.UnmarshalErrorDetail(detail)
		if p, ok := msg.(*pb.Problem); err == nil && ok {
			out = append(out, p)
		}
	}
	return out
}

// ConfigProblems returns what is wrong with the daemon's configuration file if
// that is why it does not do anything yet, which any call can say. It returns nil
// for any other error, also if the call itself had wrong settings.
func ConfigProblems(err error) []*pb.Problem {
	ps := Problems(err)
	if connect.CodeOf(err) != waitingForConfig || len(ps) == 0 || ps[0].Code != string(problem.InvalidConfig) {
		return nil
	}
	return ps
}

// MaxPart is how much of the program one message of SendProgram has; see
// UpdateDaemonRequest in the .proto file.
const MaxPart = 512 << 10

// NotSentError is why SendProgram did not send the program, so that nothing has
// changed: it could not begin, or, if Reading, not read the program to the end.
type NotSentError struct {
	Err     error
	Reading bool
}

func (e *NotSentError) Error() string { return e.Err.Error() }
func (e *NotSentError) Unwrap() error { return e.Err }

// SendProgram has the daemon replace itself with this program; see UpdateDaemon
// in the .proto file. Complete says whether all of it was sent, also if there is
// an error. If it was, and the error is not an answer, the daemon may have begun
// to install it.
func SendProgram(ctx context.Context, client rpc.PolynetServiceClient, signature []byte, program io.Reader) (complete bool, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stream, err := client.UpdateDaemon(ctx)
	if err != nil {
		return false, &NotSentError{Err: err}
	}
	// If the daemon does not want the rest, sending fails, and the answer says
	// why.
	err = stream.Send(&pb.UpdateDaemonRequest{Signature: signature})
	for part := make([]byte, MaxPart); err == nil && !complete; {
		n, readErr := io.ReadFull(program, part)
		complete = errors.Is(readErr, io.EOF) || errors.Is(readErr, io.ErrUnexpectedEOF)
		if readErr != nil && !complete {
			return false, &NotSentError{readErr, true} // and cancel, so that this is not taken for the end
		}
		if n > 0 {
			err = stream.Send(&pb.UpdateDaemonRequest{Program: part[:n]})
		}
	}
	complete = complete && err == nil
	_, err = stream.CloseAndReceive()
	return complete, err
}
