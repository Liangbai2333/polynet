package ipc_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	rpc "github.com/liangbai2333/polynet/internal/gen/polynet/v1/polynetv1connect"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/ipc/ipctest"
	"github.com/liangbai2333/polynet/internal/update"
)

// bothProtocols runs test with the protocol of the CLI and that of the app.
func bothProtocols(t *testing.T, test func(t *testing.T, opts ...connecthttp.Option)) {
	t.Run("Connect", func(t *testing.T) { test(t) })
	t.Run("gRPC", func(t *testing.T) { test(t, connecthttp.WithGRPC()) })
}

// openUpdate begins an UpdateDaemon call to the server at path.
func openUpdate(t *testing.T, path string, opts ...connecthttp.Option) rpc.PolynetServiceUpdateDaemonClientStream {
	t.Helper()
	stream, err := ipc.NewClient(path, opts...).UpdateDaemon(timeout(t))
	if err != nil {
		t.Fatal(err)
	}
	return stream
}

func send(t *testing.T, stream rpc.PolynetServiceUpdateDaemonClientStream, signature, program string) {
	t.Helper()
	if err := stream.Send(&pb.UpdateDaemonRequest{Signature: []byte(signature), Program: []byte(program)}); err != nil {
		t.Fatal(err)
	}
}

// checkProblem checks that err has this problem and no other.
func checkProblem(t *testing.T, err error, code string) {
	t.Helper()
	if ps := ipc.Problems(err); len(ps) != 1 || ps[0].Code != code {
		t.Errorf("problems %v in %v, want %s", ps, err, code)
	}
}

func TestUpdateDaemon(t *testing.T) {
	// More than other requests can have, and no part like another.
	want := make([]byte, 5<<20/2)
	for i := range len(want) / 4 {
		binary.BigEndian.PutUint32(want[4*i:], uint32(i))
	}
	bothProtocols(t, func(t *testing.T, opts ...connecthttp.Option) {
		var signature, got []byte
		b := &ipctest.Backend{InstallFunc: func(s []byte, program io.Reader) (err error) {
			signature = s
			got, err = io.ReadAll(program)
			return err
		}}
		path := ipctest.Serve(t, b, slog.Default())
		for _, first := range []int{0, 1000} {
			stream := openUpdate(t, path, opts...)
			send(t, stream, "a signature", string(want[:first]))
			for rest := want[first:]; len(rest) > 0; {
				n := min(512<<10, len(rest))
				send(t, stream, "", string(rest[:n]))
				rest = rest[n:]
			}
			if _, err := stream.CloseAndReceive(); err != nil {
				t.Fatal(err)
			}
			if string(signature) != "a signature" || !bytes.Equal(got, want) {
				t.Errorf("with %d bytes in the first message: signature %q and %d bytes, want %d", first, signature, len(got), len(want))
			}
		}
	})
}

func TestUpdateSignature(t *testing.T) {
	large := strings.Repeat("s", update.MaxSignature)
	bothProtocols(t, func(t *testing.T, opts ...connecthttp.Option) {
		var called bool
		b := &ipctest.Backend{InstallFunc: func(_ []byte, program io.Reader) error {
			called = true
			_, err := io.Copy(io.Discard, program)
			return err
		}}
		path := ipctest.Serve(t, b, slog.New(slog.DiscardHandler))
		for _, tt := range []struct {
			name       string
			signatures []string // of the messages
			ok, called bool
		}{
			{"no message", nil, false, false},
			{"none", []string{""}, false, false},
			{"in the second message", []string{"", "s"}, false, false},
			{"too large", []string{large + "s"}, false, false},
			{"largest", []string{large, ""}, true, true},
			{"another one later", []string{"s", "", "s"}, false, true},
		} {
			t.Run(tt.name, func(t *testing.T) {
				called = false
				stream := openUpdate(t, path, opts...)
				for _, s := range tt.signatures {
					// The daemon may have refused it already.
					if err := stream.Send(&pb.UpdateDaemonRequest{Signature: []byte(s), Program: []byte("p")}); err != nil && !errors.Is(err, io.EOF) {
						t.Fatal(err)
					}
				}
				if _, err := stream.CloseAndReceive(); !tt.ok {
					checkProblem(t, err, "update_untrusted")
				} else if err != nil {
					t.Error(err)
				}
				if called != tt.called {
					t.Errorf("the daemon was asked: %v", called)
				}
			})
		}
	})
}

// TestUpdateRefusedEarly has the daemon refuse a program that the client is
// still sending. The client has to find out why, not only that it cannot send
// any more.
func TestUpdateRefusedEarly(t *testing.T) {
	bothProtocols(t, func(t *testing.T, opts ...connecthttp.Option) {
		b := &ipctest.Backend{InstallFunc: func([]byte, io.Reader) error { return update.Untrusted("no") }}
		stream := openUpdate(t, ipctest.Serve(t, b, slog.New(slog.DiscardHandler)), opts...)
		part := &pb.UpdateDaemonRequest{Signature: []byte("s"), Program: make([]byte, 512<<10)}
		// Without the daemon reading any of it, HTTP/2 takes about 1 MiB.
		const most = 20
		sent := 0
		for ; sent < most; sent++ {
			if err := stream.Send(part); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				t.Fatal(err)
			}
			part.Signature = nil
		}
		if sent == most {
			t.Errorf("%d MiB could be sent", most/2)
		}
		_, err := stream.CloseAndReceive()
		checkProblem(t, err, "update_untrusted")
		if ps := ipc.Problems(err); len(ps) == 1 && ps[0].Params["detail"] != "no" {
			t.Errorf("details %v", ps[0].Params)
		}
	})
}

// TestUpdateBroken checks what the daemon gets if the client goes away, which
// must not look like the end of the program.
func TestUpdateBroken(t *testing.T) {
	bothProtocols(t, func(t *testing.T, opts ...connecthttp.Option) {
		read := make(chan error, 1)
		began := make(chan struct{})
		b := &ipctest.Backend{InstallFunc: func(_ []byte, program io.Reader) error {
			close(began)
			_, err := io.Copy(io.Discard, program)
			read <- err
			return err
		}}
		path := ipctest.Serve(t, b, slog.New(slog.DiscardHandler))
		ctx, cancel := context.WithCancel(timeout(t))
		stream, err := ipc.NewClient(path, opts...).UpdateDaemon(ctx)
		if err != nil {
			t.Fatal(err)
		}
		send(t, stream, "s", "p")
		<-began
		cancel()
		select {
		case err := <-read:
			if err == nil {
				t.Error("the program just ended")
			}
		case <-time.After(5 * time.Second):
			t.Error("the daemon still waits")
		}
	})
}

func TestUpdateTimeouts(t *testing.T) {
	const short, long = 300 * time.Millisecond, time.Minute
	for _, tt := range []struct {
		name           string
		more           bool // whether there are messages after the first
		message, total time.Duration
	}{
		{"nothing more", false, short, long},
		{"nothing more at the end", false, long, short},
		{"a bit from time to time", true, long, short},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ipc.SetUpdateLimits(t, 1<<20, tt.message, tt.total)
			bothProtocols(t, func(t *testing.T, opts ...connecthttp.Option) {
				read := make(chan error, 1)
				b := &ipctest.Backend{InstallFunc: func(_ []byte, program io.Reader) error {
					_, err := io.Copy(io.Discard, program)
					read <- err
					return err
				}}
				stream := openUpdate(t, ipctest.Serve(t, b, slog.New(slog.DiscardHandler)), opts...)
				start := time.Now()
				send(t, stream, "s", "p")
				if tt.more {
					go func() {
						for stream.Send(&pb.UpdateDaemonRequest{Program: []byte("p")}) == nil {
							time.Sleep(short / 10)
						}
					}()
				}
				select {
				case err := <-read:
					if took := time.Since(start); connect.CodeOf(err) != connect.CodeDeadlineExceeded || took < short {
						t.Errorf("%v after %v", err, took)
					}
				case <-time.After(4 * time.Second):
					t.Fatal("the daemon still waits")
				}
				if _, err := stream.CloseAndReceive(); connect.CodeOf(err) != connect.CodeDeadlineExceeded {
					t.Errorf("the client got %v", err)
				}
			})
		})
	}
}

// TestUpdateSize checks the limits of a request and of one message in it, also
// before the daemon wants the program.
func TestUpdateSize(t *testing.T) {
	const size = 3 << 20
	ipc.SetUpdateLimits(t, size, 5*time.Second, 5*time.Second)
	bothProtocols(t, func(t *testing.T, opts ...connecthttp.Option) {
		var got int64
		var called bool
		b := &ipctest.Backend{InstallFunc: func(_ []byte, program io.Reader) (err error) {
			called = true
			got, err = io.Copy(io.Discard, program)
			return err
		}}
		path := ipctest.Serve(t, b, slog.New(slog.DiscardHandler))
		for _, tt := range []struct {
			name       string
			messages   []int // sizes of their parts of the program
			ok, called bool
		}{
			{"most", []int{0, 1000 << 10, 1000 << 10, 1000 << 10}, true, true},
			{"too many", []int{0, 1000 << 10, 1000 << 10, 1000 << 10, 1000 << 10}, false, true},
			{"one is too large", []int{0, 1 << 20}, false, true},
			{"the first is too large", []int{1 << 20}, false, false},
		} {
			got, called = 0, false
			stream := openUpdate(t, path, opts...)
			signature, want := "s", 0
			for _, n := range tt.messages {
				err := stream.Send(&pb.UpdateDaemonRequest{Signature: []byte(signature), Program: make([]byte, n)})
				if err != nil && !errors.Is(err, io.EOF) {
					t.Fatal(err)
				}
				signature = ""
				want += n
			}
			_, err := stream.CloseAndReceive()
			if tt.ok && (err != nil || got != int64(want)) {
				t.Errorf("%s: %d bytes, %v; want %d", tt.name, got, err, want)
			}
			if !tt.ok && (connect.CodeOf(err) != connect.CodeResourceExhausted || got > size) {
				t.Errorf("%s: %d bytes, %v", tt.name, got, err)
			}
			if called != tt.called {
				t.Errorf("%s: the daemon was asked: %v", tt.name, called)
			}
		}
	})
}

// rawClient sends requests as gRPC-Web, over HTTP/1.1 or HTTP/2, and returns the
// code in the answer.
func rawClient(t *testing.T, path string, http2 bool) func(procedure string, body io.Reader) string {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(!http2)
	protocols.SetUnencryptedHTTP2(http2)
	c := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		Protocols: protocols,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return ipc.Dial(ctx, path)
		},
	}}
	t.Cleanup(c.CloseIdleConnections)
	return func(procedure string, body io.Reader) string {
		res, err := c.Post("http://localhost"+procedure, "application/grpc-web+proto", body)
		if err != nil {
			return err.Error()
		}
		res.Body.Close()
		return res.Header.Get("Grpc-Status")
	}
}

// Codes in the answers.
const (
	deadlineExceeded  = "4"
	resourceExhausted = "8"
)

// frame returns a message in gRPC-Web. Its content is a field that no request
// has.
func frame(size int) []byte {
	const field, bytes = 1000, 2
	data := binary.AppendUvarint(nil, field<<3|bytes)
	data = binary.AppendUvarint(data, uint64(size-5))
	data = append(data, make([]byte, size-len(data))...)
	return append(binary.BigEndian.AppendUint32([]byte{0}, uint32(size)), data...)
}

// otherCalls returns every procedure but UpdateDaemon.
func otherCalls(t *testing.T) []string {
	var calls []string
	service := pb.File_polynet_v1_polynet_proto.Services().ByName("PolynetService")
	for i := range service.Methods().Len() {
		procedure := fmt.Sprintf("/%s/%s", service.FullName(), service.Methods().Get(i).Name())
		if procedure != rpc.PolynetServiceUpdateDaemonProcedure {
			calls = append(calls, procedure)
		}
	}
	if len(calls) != service.Methods().Len()-1 || len(calls) < 10 {
		t.Fatalf("other calls: %v", calls)
	}
	return calls
}

// TestOtherLimits checks that the larger limits are for UpdateDaemon alone: all
// other calls refuse more than 1 MiB, in one message or in two. None gets as far
// as the daemon, which would panic.
func TestOtherLimits(t *testing.T) {
	one := frame(1<<20 + 1)
	two := append(frame(600<<10), frame(600<<10)...)
	for _, http2 := range []bool{false, true} {
		post := rawClient(t, ipctest.Serve(t, &ipctest.Backend{}, slog.New(slog.DiscardHandler)), http2)
		for _, procedure := range otherCalls(t) {
			for _, body := range [][]byte{one, two} {
				if got := post(procedure, bytes.NewReader(body)); got != resourceExhausted {
					t.Errorf("%s with %d bytes and HTTP/2 %v: %s", procedure, len(body), http2, got)
				}
			}
		}
	}
}

// TestReadTimeout checks how long the daemon waits for a request: 15 seconds
// for every call, and also for the first message of UpdateDaemon.
func TestReadTimeout(t *testing.T) {
	b := &ipctest.Backend{InstallFunc: func(_ []byte, program io.Reader) error {
		_, err := io.Copy(io.Discard, program)
		return err
	}}
	srv := ipc.NewServer(b, true, slog.New(slog.DiscardHandler))
	if srv.ReadTimeout != 15*time.Second {
		t.Errorf("the timeout is %v", srv.ReadTimeout)
	}
	const limit = 500 * time.Millisecond
	srv.ReadTimeout = limit
	path := ipctest.SocketPath(t)
	l, err := ipc.Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(l)
	defer srv.Close()

	var waiting sync.WaitGroup
	for _, http2 := range []bool{false, true} {
		post := rawClient(t, path, http2)
		for _, procedure := range append(otherCalls(t), rpc.PolynetServiceUpdateDaemonProcedure) {
			waiting.Go(func() {
				body, w := io.Pipe()
				defer w.Close()
				go w.Write(frame(100)[:50])
				start := time.Now()
				got := post(procedure, body)
				if took := time.Since(start); got != deadlineExceeded || took < limit {
					t.Errorf("%s with HTTP/2 %v: %s after %v", procedure, http2, got, took)
				}
			})
		}
	}
	waiting.Wait()

	// Only what comes after the signature may take longer.
	stream := openUpdate(t, path)
	send(t, stream, "s", "")
	for range 4 {
		time.Sleep(limit / 2)
		send(t, stream, "", "p")
	}
	if _, err := stream.CloseAndReceive(); err != nil {
		t.Errorf("a slow program: %v", err)
	}
}
