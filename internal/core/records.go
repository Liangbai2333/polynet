package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"slices"

	"github.com/liangbai2333/polynet/internal/dns"
	"github.com/liangbai2333/polynet/internal/files"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/router"
)

// recordsName is the file in the state directory that keeps the networks'
// addresses and domains. Network names have no ".", so it is never a network's
// directory.
const recordsName = "mapping.json"

// maxRemembered is how many domains of one network are kept, and how many
// hosts. The system gets fewer domains than that, but no later network gets the
// rest either.
const maxRemembered = 1000

// writeFile writes the records. Tests replace it.
var writeFile = files.WriteFile

// records keeps in a file what addresses, domains and hosts the networks had, so
// that an address or a name does not go to another network after a restart
// (ADR-028).
type records struct {
	path   string
	now    recorded
	saved  recorded // what the file has, as far as known
	saving failure
}

// recorded is the content of the file. What it refers to is never modified.
type recorded struct {
	// Memory is for the next router.Compute. It is nil if there is none.
	// Its fields are on the top level of the file.
	*router.Memory

	// Domains has Status.DNSDomains of each network when it was last
	// connected, by its name. Networks without any are not in it.
	Domains map[string][]string `json:"domains,omitempty"`

	// Hosts has dns.HostNames of each network when it was last connected, by
	// its name.
	Hosts map[string][]string `json:"hosts,omitempty"`
}

// loadRecords reads the file at path. Without a usable one, the records start
// empty.
func loadRecords(path string, log *slog.Logger) *records {
	r := &records{path: path, saving: failure{log: log, what: "cannot save the networks' addresses and names"}}
	data, err := os.ReadFile(path)
	var saved recorded
	if err == nil {
		err = json.Unmarshal(data, &saved)
	}
	switch {
	case err == nil:
		r.now, r.saved = saved, saved
	case !errors.Is(err, fs.ErrNotExist):
		log.Warn("cannot read the networks' saved addresses and names; starting without them", "path", path, "err", err)
	}
	return r
}

// forget removes these networks from the records.
func (r *records) forget(networks []string) {
	if len(networks) == 0 {
		return
	}
	r.now.Domains, r.now.Hosts = maps.Clone(r.now.Domains), maps.Clone(r.now.Hosts)
	for _, name := range networks {
		r.now.Memory = r.now.Memory.Forget(name)
		delete(r.now.Domains, name)
		delete(r.now.Hosts, name)
	}
}

// rememberNames records the domains and the hosts of the networks in nets that
// are connected, and sets Remembered and RememberedHosts for all of them. nets
// has every network in the configuration; the names of others are dropped.
func (r *records) rememberNames(nets []dns.Net) {
	domains, hosts := make(map[string][]string, len(nets)), make(map[string][]string, len(nets))
	for i := range nets {
		n := &nets[i]
		n.Remembered, n.RememberedHosts = r.now.Domains[n.Name], r.now.Hosts[n.Name]
		// As with addresses, a network that does not have its own address
		// yet does not know the rest either. If it has only an IPv6 address,
		// nothing is forwarded to it, but its domains are still its own.
		if n.Status.State == network.Connected && len(n.Status.Self.Addrs) > 0 {
			n.Remembered = n.Status.DNSDomains[:min(len(n.Status.DNSDomains), maxRemembered)]
			names := dns.HostNames(n.Status)
			n.RememberedHosts = names[:min(len(names), maxRemembered)]
		}
		if len(n.Remembered) > 0 {
			domains[n.Name] = n.Remembered
		}
		if len(n.RememberedHosts) > 0 {
			hosts[n.Name] = n.RememberedHosts
		}
	}
	r.now.Domains, r.now.Hosts = domains, hosts
}

// save writes the file if it has something else.
func (r *records) save() {
	if r.now.Memory == r.saved.Memory && maps.EqualFunc(r.now.Domains, r.saved.Domains, slices.Equal[[]string]) &&
		maps.EqualFunc(r.now.Hosts, r.saved.Hosts, slices.Equal[[]string]) {
		return
	}
	data, err := json.Marshal(r.now)
	if err == nil {
		err = writeFile(r.path, data)
	}
	if r.saving.set(withoutPath(err)) == "" {
		r.saved = r.now
	}
}

// withoutPath returns a file system error without its path. That of
// files.WriteFile is a temporary file's, which has a new name each time, so
// that no two errors would be the same.
func withoutPath(err error) error {
	var path *fs.PathError
	var link *os.LinkError
	switch {
	case errors.As(err, &path):
		return fmt.Errorf("%s: %w", path.Op, path.Err)
	case errors.As(err, &link):
		return fmt.Errorf("%s: %w", link.Op, link.Err)
	}
	return err
}
