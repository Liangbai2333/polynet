package tailscale

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"tailscale.com/envknob"
	"tailscale.com/logtail"
	"tailscale.com/net/netns"
	"tailscale.com/types/logger"
)

// logf returns a tsnet logger that writes to log at level.
func logf(log *slog.Logger, level slog.Level) logger.Logf {
	return func(format string, args ...any) {
		ctx := context.Background()
		if !log.Enabled(ctx, level) {
			return
		}
		log.Log(ctx, level, strings.TrimSuffix(fmt.Sprintf(format, args...), "\n"))
	}
}

// skipRepeats returns logf without messages that are the same as the one
// before. While a tailnet waits for the login, tsnet repeats the login link
// every five seconds, for as long as it takes.
func skipRepeats(logf logger.Logf) logger.Logf {
	var mu sync.Mutex
	var last string
	return func(format string, args ...any) {
		message := fmt.Sprintf(format, args...)
		mu.Lock()
		defer mu.Unlock()
		if message == last {
			return
		}
		last = message
		logf("%s", message)
	}
}

// keepBound returns logf, with a tsnet logger's additional job: when a control
// server turns off that sockets are bound to the physical interface, it turns
// that on again.
//
// Control servers have two node capabilities for this, meant for debugging. The
// switches are the whole process's (net/netns), so one tailnet could make the
// packets of all of them go into the TUN, and connect to devices in another
// network. tsnet flips a switch when it gets a network map, says so in the log
// at once, and has no other hook. TestKeepBound fails if it stops saying so.
func keepBound(log *slog.Logger, logf logger.Logf) logger.Logf {
	return func(format string, args ...any) {
		logf(format, args...)
		if strings.HasPrefix(format, "netns: ") && strings.Contains(format, "changed to") {
			restored := false
			note := func(string, ...any) { restored = true } // called if the switch was on
			netns.SetBindToInterfaceByRoute(note, false)
			netns.SetDisableBindConnToInterface(note, false)
			netns.SetDisableBindConnToInterfaceAppleExt(note, false)
			if restored {
				log.Warn("tailscale: the control server wants sockets not to be bound to the physical interface; not doing that, because it would affect every network")
			}
		}
	}
}

// disableLogUpload turns off Tailscale's log upload (log.tailscale.com) for
// the whole process. Neither switch can be undone.
//
// tsnet starts a logtail uploader in every Server and does not read
// TS_NO_LOGS_NO_SUPPORT itself (tailscale.com v1.106.7, tsnet.startLogger),
// so both switches are needed:
//
//   - logtail.Disable stops every logtail.Logger from buffering or uploading.
//   - envknob.SetNoLogsNoSupport is what tailscaled --no-logs-no-support
//     does: it sets TS_NO_LOGS_NO_SUPPORT=true, which makes logtail's HTTP
//     transport a no-op, turns off network flow logs, and tells the control
//     server through Hostinfo.NoLogsNoSupport.
func disableLogUpload() {
	logtail.Disable()
	envknob.SetNoLogsNoSupport()
}
