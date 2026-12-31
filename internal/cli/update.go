package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	"github.com/liangbai2333/polynet/internal/config"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/privilege"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/service"
	"github.com/liangbai2333/polynet/internal/update"
)

// withSudo ends an error of update that does not keep an administrator from
// installing this version.
var withSudo = "To install this version all the same, run " + privilege.Command("polynet install") + "."

// update is 'polynet install' without root: it sends this program to the service
// that runs, which replaces itself with it if the signature allows that
// (docs/decisions.md ADR-041).
func (c *serviceCommand) update() error {
	version := c.host.version
	before, err := c.status(c.cmd.Context())
	if err != nil {
		return c.notReached(err)
	}
	if state := c.state(); state == service.NotInstalled || state == service.Stopped {
		return service.ErrOtherDaemon
	}
	running := before.GetDaemon().GetVersion()
	switch {
	case running == version:
		c.sayInstalled(true)
		c.sayNext(len(before.Networks))
		return nil
	case update.Newer(running, version):
		return &service.OlderError{Installed: running, Version: version}
	}

	path, err := c.host.program()
	if err != nil {
		return err
	}
	path, file, err := signatureFile(path)
	if err != nil {
		return err
	}
	program, err := c.host.open(path)
	if err != nil {
		return err
	}
	defer program.Close()
	signature, err := os.ReadFile(file)
	if err != nil {
		return &serviceError{
			fmt.Sprintf("The background service cannot tell whether to trust this program, because it has no signature: %s. %s", strings.TrimSuffix(err.Error(), "."), withSudo),
			untrusted(err.Error()),
		}
	}
	c.say("Sending version %s to the background service, which is version %s.", version, printable(running))
	if err := c.send(signature, program); err != nil {
		return err
	}
	c.say("The background service is updating itself. The networks are away for a moment.")
	after, err := c.updated(before)
	if err != nil {
		return err
	}
	c.sayInstalled(false)
	c.sayNext(len(after.Networks))
	return nil
}

// notReached explains err, for which the service did not say its status.
func (c *serviceCommand) notReached(err error) error {
	code := connect.CodeOf(err)
	o := &options{paths: func(bool) (config.Paths, error) { return c.paths, nil }}
	var why strings.Builder
	switch {
	case c.cmd.Context().Err() != nil:
		return c.cmd.Context().Err()
	case ipc.ConfigProblems(err) != nil:
		o.waitingHint(&why, ipc.ConfigProblems(err))
		return &serviceError{why.String() + withSudo, problemsIn(err)}
	case len(problemsIn(err)) > 0:
		return &serviceError{apiErrorText(err) + " " + withSudo, problemsIn(err)}
	case !unavailable(err) && code != connect.CodeDeadlineExceeded:
		return failed(apiErrorText(err) + " " + withSudo)
	}
	state := c.state()
	o.connectHint(&why, state)
	if state != service.NotInstalled { // which has the same advice
		why.WriteString(withSudo)
	}
	return &serviceError{strings.TrimSuffix(why.String(), "\n"), []*pb.Problem{newProblem(problem.NeedsRoot, nil)}}
}

// signatureFile returns where the signature of program would be, and program
// without links. In the app, it cannot be next to the program: only programs can
// be there, or else macOS does not take the app as signed.
func signatureFile(program string) (path, signature string, err error) {
	path, err = filepath.EvalSymlinks(program)
	if err != nil {
		return "", "", err
	}
	helpers := filepath.Dir(path)
	contents := filepath.Dir(helpers)
	// Most disks of Macs do not tell upper and lower case apart.
	if strings.EqualFold(filepath.Base(helpers), "Helpers") && strings.EqualFold(filepath.Base(contents), "Contents") {
		return path, filepath.Join(contents, "Resources", "polynet.sig"), nil
	}
	return path, path + ".sig", nil
}

// send sends the program to the service. Without an error, the service may have
// begun to install it.
func (c *serviceCommand) send(signature []byte, program io.Reader) error {
	ctx, cancel := context.WithTimeout(c.cmd.Context(), c.host.sendTimeout)
	defer cancel()
	complete, err := ipc.SendProgram(ctx, c.client, signature, program)
	if unsent, ok := errors.AsType[*ipc.NotSentError](err); ok {
		if unsent.Reading {
			return unsent.Err
		}
		return failed(apiErrorText(unsent.Err) + " " + withSudo)
	}

	switch ps := problemsIn(err); {
	case err == nil:
		return nil
	case len(ps) > 0:
		return refused(ps)
	case !complete && c.cmd.Context().Err() != nil:
		return failed("Nothing was changed, because the program was not sent to the end.")
	case !complete && ctx.Err() != nil:
		return failed("The background service did not take the program in time, so nothing was changed. " + withSudo)
	}
	switch connect.CodeOf(err) {
	case connect.CodeUnimplemented:
		return &serviceError{
			"The background service is too old to update itself. Run " + privilege.Command("polynet install") + " this time.",
			[]*pb.Problem{newProblem(problem.NeedsRoot, nil)},
		}
	case connect.CodeUnavailable, connect.CodeUnknown, connect.CodeCanceled, connect.CodeDeadlineExceeded:
		// This is no answer: the connection broke, or it took too long. The
		// reason can be that the service is being replaced, with this program
		// or by somebody who was faster.
		return nil
	}
	return failed("The background service did not take the program: " + apiErrorText(err) + " " + withSudo)
}

// updated waits until the service runs this version, and returns its status.
// before is the status from before the program was sent.
func (c *serviceCommand) updated(before *pb.Status) (*pb.Status, error) {
	ctx, cancel := context.WithTimeout(c.cmd.Context(), c.host.updateTimeout)
	defer cancel()
	version := c.host.version
	// An earlier update to the same version can have failed too. That is not news
	// as long as the same daemon says the same about it.
	known := before.GetDaemon().GetFailedUpdate()
	// This version answers since then, last with status. Without status, it does
	// not.
	var since time.Time
	var status *pb.Status
	for {
		now, err := c.status(ctx)
		if ctx.Err() != nil {
			break // which is no reason to think that the service is gone
		}
		daemon := now.GetDaemon()
		failure := daemon.GetFailedUpdate()
		if err == nil && (failure == nil || !proto.Equal(daemon.GetStartedAt(), before.GetDaemon().GetStartedAt())) {
			known = nil
		}
		switch {
		case err != nil: // it is being replaced
			status = nil
		case daemon.GetVersion() == version:
			if status == nil {
				since = time.Now()
			}
			status = now
			// The installation goes back if the new version does not run for long.
			if time.Since(since) >= c.host.steadyTime {
				return status, nil
			}
		case update.Newer(daemon.GetVersion(), version): // somebody else was faster
			return nil, &service.OlderError{Installed: daemon.GetVersion(), Version: version}
		case failure.GetVersion() == version && !proto.Equal(failure, known):
			return nil, notUpdated(failure)
		default:
			status = nil
		}
		select {
		case <-time.After(c.host.pollInterval):
		case <-ctx.Done():
		}
	}
	switch {
	case c.cmd.Context().Err() != nil:
		return nil, c.stoppedWaiting()
	case status != nil:
		return status, nil
	case known.GetVersion() == version:
		return nil, notUpdated(known)
	}
	return nil, failed(fmt.Sprintf("Version %s does not run after %v. Run 'polynet version' to see which version does. %s", version, c.host.updateTimeout, withSudo))
}

// stoppedWaiting is the error if the user does not wait for the end of an update
// that may have begun.
func (c *serviceCommand) stoppedWaiting() error {
	return failed(fmt.Sprintf("Not waiting any longer. The update to version %s goes on; run 'polynet version' to see when it is done.", c.host.version))
}

// failed is an error that has no code of its own.
func failed(text string) error {
	return &serviceError{text, []*pb.Problem{newProblem(problem.ServiceFailed, map[string]string{problem.ParamDetail: text})}}
}

// untrusted is the problem that the service does not take this program from
// somebody who is not root. detail says why.
func untrusted(detail string) []*pb.Problem {
	return []*pb.Problem{newProblem(problem.UpdateUntrusted, map[string]string{problem.ParamDetail: detail})}
}

// refused is the error if the service answers with ps instead of installing the
// program.
func refused(ps []*pb.Problem) error {
	p := ps[0]
	switch problem.Code(p.Code) {
	case problem.UpdateUntrusted:
		return &serviceError{
			fmt.Sprintf("The background service does not know the signature of this program: %s. %s", printable(p.Params[problem.ParamDetail]), withSudo), ps,
		}
	case problem.UpdateNotNewer:
		return &serviceError{
			fmt.Sprintf("The background service is version %s, and takes only a later one. %s", printable(p.Params[problem.ParamVersion]), withSudo), ps,
		}
	case problem.ServiceBusy:
		return service.ErrBusy
	case problem.OtherDaemon:
		return service.ErrOtherDaemon
	}
	return &serviceError{problemText(p) + " " + withSudo, ps}
}

// notUpdated is the error if the service could not install this version. It has
// the words of the installation, which say what runs now.
func notUpdated(f *pb.FailedUpdate) error {
	if f.Detail == "" && len(f.Problems) == 0 {
		return failed(fmt.Sprintf("The update to version %s was interrupted. Run this command again to try once more.", printable(f.Version)))
	}
	var lines []string
	for line := range strings.Lines(f.Detail) {
		lines = append(lines, printable(strings.TrimSuffix(line, "\n")))
	}
	if len(lines) == 0 {
		for _, p := range f.Problems {
			lines = append(lines, problemText(p))
		}
	}
	text := strings.Join(lines, "\n")
	if len(f.Problems) == 0 {
		return failed(text)
	}
	return &serviceError{text, f.Problems}
}
