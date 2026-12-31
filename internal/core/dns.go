package core

import (
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/liangbai2333/polynet/internal/dns"
	"github.com/liangbai2333/polynet/internal/problem"
)

// flushInterval is the least time between two calls of TUN.FlushDNS. Every
// program on this device has to ask for its names again after one.
const flushInterval = 5 * time.Second

// lateQueries is how long the system may still ask after SyncDNS took the
// domains back. It was about 50 ms (ADR-029).
const lateQueries = 200 * time.Millisecond

// systemDNS answers the DNS queries for names in the networks, and keeps the
// system passing those, and no others, to Polynet. The system must have none
// of the domains while nobody answers.
//
// It belongs to the forwarder's control goroutine.
type systemDNS struct {
	tun    TUN
	log    *slog.Logger
	server *dns.Server

	names *dns.Table

	started    bool           // tried to listen for the first time
	listening  bool           // server.Serve is running
	addr       netip.AddrPort // where; the zero AddrPort if it is not
	served     chan error     // gets what server.Serve returns; capacity 1
	listenErr  string         // why it is not listening
	listenings failure

	want    []string // of the last SyncDNS
	given   []string // what the system asks Polynet about, since the last success
	taken   []string // the rest of want then
	syncErr string   // of the last SyncDNS, "" after a success
	syncing failure

	stale      bool        // the system's cache may have wrong answers
	flushed    time.Time   // the last call of FlushDNS
	flushTimer *time.Timer // fires when the next one is due, if one was put off
	flushing   failure
}

func newSystemDNS(tun TUN, log *slog.Logger) *systemDNS {
	d := &systemDNS{
		tun:        tun,
		log:        log,
		server:     dns.NewServer(log),
		served:     make(chan error, 1),
		flushTimer: time.NewTimer(0),
		listenings: failure{log: log, what: "cannot answer DNS queries"},
		syncing:    failure{log: log, what: "cannot update the system's DNS settings"},
		flushing:   failure{log: log, what: "cannot empty the system's DNS cache"},
	}
	d.flushTimer.Stop()
	return d
}

// update answers from names from now on, and tells the system which domains
// they are in. With check, it makes sure that the system still has them, and
// tries to listen again if that failed.
func (d *systemDNS) update(names *dns.Table, check bool) {
	d.names = names
	if d.server.SetTable(names) {
		d.stale = true
	}
	if !d.listening && (check || !d.started) {
		d.listen()
	}
	d.sync(check)
	d.flush()
}

// listen starts answering queries.
func (d *systemDNS) listen() {
	d.started = true
	pc, l, err := d.tun.ListenDNS()
	if d.listenErr = d.listenings.set(err); err != nil {
		return
	}
	d.listening = true
	d.addr, _ = netip.ParseAddrPort(pc.LocalAddr().String())
	d.log.Info("answering DNS queries", "address", d.addr)
	go func() { d.served <- d.server.Serve(pc, l) }()
}

// stopped is called with what Serve returned before stop. It takes the
// domains back from the system. The next check listens again.
func (d *systemDNS) stopped(err error) {
	if err == nil {
		err = errors.New("the DNS server stopped")
	}
	d.listening, d.addr = false, netip.AddrPort{}
	d.listenErr = d.listenings.set(err)
	d.sync(false)
}

// sync tells the system which domains to pass to Polynet, if that changed or
// did not work the last time. Each time starts another program, so it does
// not do more than that without check.
func (d *systemDNS) sync(check bool) {
	var want []string
	if d.listening {
		want = d.names.Domains()
	}
	if d.syncErr == "" && slices.Equal(want, d.want) && (!check || len(want) == 0) {
		return
	}
	d.want = want
	taken, err := d.tun.SyncDNS(want)
	if d.syncErr = d.syncing.set(err); err != nil {
		return // the system has what it had, as far as known
	}
	given := slices.DeleteFunc(slices.Clone(want), func(domain string) bool { return slices.Contains(taken, domain) })
	if !slices.Equal(given, d.given) {
		d.log.Info("the system asks Polynet about other domains now", "domains", strings.Join(given, ","))
	}
	d.given, d.taken = given, taken
}

// flush empties the system's cache if it may have wrong answers. If it is too
// early for that, it sets flushTimer. If it fails, the next update tries
// again.
func (d *systemDNS) flush() {
	if !d.stale {
		return
	}
	if wait := flushInterval - time.Since(d.flushed); wait > 0 {
		d.flushTimer.Reset(wait)
		return
	}
	err := d.tun.FlushDNS()
	d.flushed = time.Now()
	d.stale = d.flushing.set(err) != ""
}

// problems returns a dns_conflict for each domain in names that another
// program has, then a dns_update_failed if anything else keeps the system
// from asking Polynet.
func (d *systemDNS) problems(names *dns.Table) []problem.Problem {
	var ps []problem.Problem
	for _, domain := range d.taken {
		if !slices.Contains(names.Domains(), domain) {
			continue // no network has it any more
		}
		ps = append(ps, problem.Problem{Code: problem.DNSConflict, Params: map[string]string{
			problem.ParamDomain:  domain,
			problem.ParamNetwork: names.Owner(domain),
		}})
	}
	details := slices.DeleteFunc([]string{d.listenErr, d.syncErr}, func(s string) bool { return s == "" })
	if len(details) > 0 {
		ps = append(ps, problem.Problem{Code: problem.DNSUpdateFailed, Params: map[string]string{
			problem.ParamDetail: strings.Join(details, "; "),
		}})
	}
	return ps
}

// stop takes the domains back from the system, then stops answering. Closing
// the TUN tries the former again.
func (d *systemDNS) stop() {
	if _, err := d.tun.SyncDNS(nil); err != nil {
		d.log.Error("cannot take the domains back from the system; trying again when closing the local TUN", "err", err)
	}
	if len(d.given) > 0 {
		// Keep the port. If it were free, a program of any other user could
		// take it and answer these queries.
		time.Sleep(lateQueries)
	}
	d.server.Close()
}
