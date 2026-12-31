package view

import (
	"cmp"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
	"github.com/liangbai2333/polynet/internal/problem"
)

// serviceState is what the window and the panel say when the background service
// is why there are no networks to show (Pages/Service/ServicePage.swift). The app
// cannot install or start it, but it says what the user can do.
func (v *View) serviceState() {
	underIcon(func() {
		type page struct {
			model.ServicePage
			command string // that an administrator has to run, or ""
		}
		ui.DynamicOn(func() page {
			shown := v.Shown.Get()
			return page{shown.Service, model.CommandToAllow(shown.Err.User())}
		}, func(p page) {
			var actions func()
			switch p.ServicePage {
			case model.PageError:
				actions = func() { copyTextButton(func() string { return v.Shown.Get().Err.Error() }, text.CopyErrorMessage) }
			case model.PageNotAllowed:
				if p.command != "" {
					actions = func() { commandToCopy(p.command) }
				}
			case model.PageMisconfigured:
				actions = func() {
					copyTextButton(func() string { return mistakesReport(v.Shown.Get().Err.Problems) }, text.CopyErrorMessage)
					if v.ConfigFile != "" {
						copyTextButton(func() string { return v.ConfigFile }, text.CopyFilePath)
					}
				}
			}
			notice(func() string { return serviceTitle(p.ServicePage) }, func() string { return serviceMessage(v.Shown.Get()) }, actions)
		})
	})
}

// commandToCopy is a command for a terminal, all of it, and a button that copies
// it.
func commandToCopy(command string) {
	ui.Column().Style(s.Align(s.Center), s.Gap(14)).Children(func() {
		ui.Text(command).Style(body, paragraph, s.Font("monospace"), s.MaxWidth(440), s.Padding(7, 10), s.Background(selectedColor), s.Radius(8)).Selectable()
		copyTextButton(func() string { return command }, text.CopyCommand)
	})
}

func serviceTitle(p model.ServicePage) string {
	switch p {
	case model.PageNotInstalled:
		return text.ProblemServiceNotInstalled()
	case model.PageStopped:
		return text.ServiceStoppedTitle()
	case model.PageNotAllowed:
		return text.ServiceNotAllowedTitle()
	case model.PageOutdated:
		return text.ServiceOutdatedTitle()
	case model.PageMisconfigured:
		return text.ServiceMisconfiguredTitle()
	case model.PageError:
		return text.ServiceFailedTitle()
	}
	return ""
}

func serviceMessage(s model.Shown) string {
	switch s.Service {
	case model.PageNotInstalled, model.PageOutdated:
		return text.ServiceOutdatedMessage() // to run the installer again
	case model.PageStopped:
		return text.ServiceStoppedMessage()
	case model.PageNotAllowed:
		advice := text.ServiceNotAllowedAdvice
		if model.CommandToAllow(s.Err.User()) == "" {
			advice = text.ServiceNotAllowedOperators
		}
		return text.ServiceNotAllowedMessage() + "\n" + advice()
	case model.PageMisconfigured:
		return mistakesMessage(s.Err.Problems)
	case model.PageError:
		return errorText(s.Err)
	}
	return ""
}

// mistakesMessage is what is wrong with the configuration file, as far as there is
// room, and what happens when it is fixed.
func mistakesMessage(ps []model.Problem) string {
	const most = 3
	var lines []string
	for _, p := range ps[:min(len(ps), most)] {
		lines = append(lines, problemText(p))
	}
	if len(ps) > most {
		lines = append(lines, text.ServiceMisconfiguredMore(len(ps)-most))
	}
	return strings.Join(append(lines, text.ServiceMisconfiguredAdvice()), "\n")
}

// mistakesReport is all that is wrong with the configuration file, to copy. The
// reason says more than the text.
func mistakesReport(ps []model.Problem) string {
	var lines []string
	for _, p := range ps {
		lines = append(lines, fmt.Sprintf("%s (%s)", problemText(p), cmp.Or(p.Params[problem.ParamReason], string(p.Code))))
	}
	return strings.Join(lines, "\n")
}
