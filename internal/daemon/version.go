package daemon

import "runtime/debug"

// Version returns this program's version, for the daemon and for
// `polynet version`.
//
// A build from a git checkout has a pseudo-version, which already holds
// the commit and "+dirty" for uncommitted changes, like
// v0.0.0-20261221093000-d50e61d96bd4+dirty. Builds without one, like go
// run, are "(devel)", followed by the commit if Go recorded it.
func Version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	return version(info)
}

func version(info *debug.BuildInfo) string {
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	v := "(devel)"
	var revision, modified string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value[:min(12, len(s.Value))]
		case "vcs.modified":
			modified = s.Value
		}
	}
	if revision != "" {
		v += " " + revision
		if modified == "true" {
			v += "+dirty"
		}
	}
	return v
}
