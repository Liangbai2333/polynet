package view

import (
	"errors"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
	"github.com/liangbai2333/polynet/internal/problem"
)

// errorText is what to tell the user (Components/ErrorText.swift).
func errorText(err *model.DaemonError) string {
	switch err.Kind {
	case model.Unreachable:
		return text.ErrorUnreachable()
	case model.NotAllowed:
		return text.ErrorNotAllowed()
	case model.Outdated:
		return text.ErrorOutdated()
	case model.Refused, model.Misconfigured:
		if len(err.Problems) > 0 {
			return problemText(err.Problems[0])
		}
	}
	return text.ErrorUnknown(err.Text)
}

// lookUpText is what to say when a name could not be looked up. It helps to know
// that its network is not connected. Anything else can be over in a moment.
func lookUpText(err error) string {
	if e, ok := errors.AsType[*model.DaemonError](err); ok && e.Kind == model.Refused && len(e.Problems) > 0 {
		switch p := e.Problems[0]; p.Code {
		case problem.NetworkPaused, problem.NetworkNotConnected:
			return problemText(p)
		}
	}
	return text.SearchFailedMessage()
}

// problemText is what to tell the user, for the codes that a request can fail
// with. One that this version of the app does not know is shown as it is.
func problemText(p model.Problem) string {
	network, detail := p.Params[problem.ParamNetwork], p.Params[problem.ParamDetail]
	switch p.Code {
	case problem.PermissionDenied:
		return text.ErrorNotAllowed()
	case problem.NetworkNotFound:
		return text.ProblemNetworkNotFound(network)
	case problem.NetworkExists:
		return text.ProblemNetworkExists(network)
	case problem.NetworkPaused:
		return text.ProblemNetworkPaused(network)
	case problem.NetworkNotConnected:
		return text.ProblemNetworkNotConnected(network)
	case problem.NetworkStartFailed:
		return text.ProblemStartFailed{Network: network, Detail: detail}.String()
	case problem.LoginFailed:
		return text.ProblemLoginFailed()
	case problem.LoginNotSupported:
		return text.ProblemLoginNotSupported(network)
	case problem.InvalidConfig:
		// A mistake that the user did not make in a form, but by editing the file.
		field := p.Params[problem.ParamField]
		switch p.Params[problem.ParamReason] {
		case problem.ReasonSyntax:
			return text.ProblemConfigSyntax(detail)
		case problem.ReasonMissing:
			return text.ProblemConfigMissing(field)
		case problem.ReasonUnknownField:
			return text.ProblemConfigUnknownField(field)
		case problem.ReasonWrongType, problem.ReasonInvalid:
			return text.ProblemConfigInvalid(field)
		case problem.ReasonDuplicate:
			return text.ProblemConfigDuplicate(field)
		case problem.ReasonReservedName, problem.ReasonHasServer:
			return text.ProblemConfigName(field)
		case problem.ReasonKindCount, problem.ReasonOtherKind:
			return text.ProblemConfigKind(field)
		}
	}
	return text.ErrorUnknown(p.String())
}
