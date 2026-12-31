package cli

import (
	"context"
	"errors"
	"strings"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/service"
)

// serviceError is an error of a command that changes the service, for people
// and for the app.
type serviceError struct {
	text     string
	problems []*pb.Problem
}

func (e *serviceError) Error() string { return e.text }

// serviceProblems says for the app why a command that changes the service
// returned err.
func serviceProblems(err error) []*pb.Problem {
	if e, ok := errors.AsType[*serviceError](err); ok {
		return e.problems
	}
	if ps := problemsIn(err); len(ps) > 0 { // of the configuration file
		return ps
	}
	code, params := problem.ServiceFailed, map[string]string{problem.ParamDetail: err.Error()}
	older, isOlder := errors.AsType[*service.OlderError](err)
	refused, isRefused := errors.AsType[*service.RefusedError](err)
	start, isStart := errors.AsType[*service.StartError](err)
	switch {
	case isOlder:
		code, params = problem.OlderVersion, map[string]string{problem.ParamVersion: older.Installed}
	case isRefused:
		code, params[problem.ParamDetail] = problem.ServiceRefused, refused.Error()
	case isStart && len(start.Problems) > 0:
		return newProblems(start.Problems)
	case isStart:
		code, params[problem.ParamDetail] = problem.ServiceStartFailed, start.Error()
		if start.Version != "" {
			params[problem.ParamVersion] = start.Version
		}
	case errors.Is(err, service.ErrBusy):
		code, params = problem.ServiceBusy, nil
	case errors.Is(err, service.ErrNotInstalled):
		code, params = problem.ServiceNotInstalled, nil
	case errors.Is(err, service.ErrOtherDaemon):
		code, params = problem.OtherDaemon, nil
	}
	return []*pb.Problem{newProblem(code, params)}
}

var serviceStates = map[service.State]pb.ServiceState{
	service.NotInstalled: pb.ServiceState_SERVICE_STATE_NOT_INSTALLED,
	service.Stopped:      pb.ServiceState_SERVICE_STATE_STOPPED,
	service.Running:      pb.ServiceState_SERVICE_STATE_RUNNING,
	service.Failing:      pb.ServiceState_SERVICE_STATE_FAILING,
}

// printResult is what --json is for: it prints a ServiceResult for the command,
// which returned err, on one line. The app gets nothing else to read.
func (c *serviceCommand) printResult(err error) error {
	res := &pb.ServiceResult{Ok: err == nil, Warnings: c.warnings}
	if err != nil {
		res.Problems = serviceProblems(err)
		// What there would be without --json.
		(&options{}).printError(c.cmd.Context(), &c.intro, err)
		res.Detail = strings.TrimSuffix(c.intro.String(), "\n")
	}
	res.Service, res.Version = c.serviceState()

	// JSON can only have valid UTF-8, which paths and what other programs say
	// need not be.
	res.Detail = strings.ToValidUTF8(res.Detail, "\uFFFD")
	for _, ps := range [][]*pb.Problem{res.Problems, res.Warnings} {
		for _, p := range ps {
			for name, value := range p.Params {
				p.Params[name] = strings.ToValidUTF8(value, "\uFFFD")
			}
		}
	}
	// An error is no reason to fail: see say.
	_ = writeJSON(c.cmd.OutOrStdout(), res)
	if err != nil {
		return errReported
	}
	return nil
}

// serviceState asks what the service does now, and which version of it answers.
// It does not take longer than statusTimeout, and does not mind if the command
// was cancelled.
func (c *serviceCommand) serviceState() (pb.ServiceState, string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.cmd.Context()), statusTimeout)
	defer cancel()
	state := c.host.status(ctx)
	if state != service.Running {
		return serviceStates[state], ""
	}
	// While the service's daemon runs, no other can.
	version, _ := c.answering(ctx)
	return serviceStates[state], version
}
