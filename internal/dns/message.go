package dns

import (
	"golang.org/x/net/dns/dnsmessage"
)

const (
	minUDP = 512  // what every client takes over UDP (RFC 1035)
	maxUDP = 1232 // larger packets may be split up on the way
	maxTCP = 65535
)

// rcodeBadVersion says that the query has an unknown version of EDNS (RFC
// 6891).
const rcodeBadVersion dnsmessage.RCode = 16

// query is a query, or as much of it as could be parsed.
type query struct {
	header    dnsmessage.Header
	questions []dnsmessage.Question // the only one, or none if rcode is not success

	// rcode is not success if there is no question to answer.
	rcode dnsmessage.RCode

	// What an OPT record says about the client (RFC 6891).
	edns     bool
	udpSize  int
	dnssecOK bool
}

// parseQuery parses a query. It reports false for messages that must not be
// answered at all.
func parseQuery(raw []byte) (q query, ok bool) {
	var p dnsmessage.Parser
	var err error
	if q.header, err = p.Start(raw); err != nil || q.header.Response {
		return query{}, false
	}
	q.rcode = dnsmessage.RCodeFormatError
	question, err := p.Question()
	if err == nil {
		// Servers do not answer several questions at once (RFC 9619).
		if _, err := p.Question(); err == dnsmessage.ErrSectionDone {
			q.questions = []dnsmessage.Question{question}
		}
	}
	if q.header.OpCode != 0 {
		q.rcode = dnsmessage.RCodeNotImplemented
		return q, true
	}
	if q.questions == nil || p.SkipAllAnswers() != nil || p.SkipAllAuthorities() != nil {
		return q, true
	}
	version := uint32(0)
	for {
		h, err := p.AdditionalHeader()
		if err == dnsmessage.ErrSectionDone {
			break
		}
		if err != nil || p.SkipAdditional() != nil {
			return q, true
		}
		if h.Type != dnsmessage.TypeOPT {
			continue
		}
		if q.edns {
			return q, true
		}
		q.edns = true
		q.udpSize = int(h.Class)
		version = h.TTL >> 16 & 0xff
		q.dnssecOK = h.TTL&0x8000 != 0
	}
	q.rcode = dnsmessage.RCodeSuccess
	if version != 0 {
		q.rcode = rcodeBadVersion
	}
	return q, true
}

// response returns the response to q that says a. If it does not fit, it
// says so instead.
func (q *query) response(a answer, udp bool) []byte {
	m := dnsmessage.Message{
		Header: dnsmessage.Header{
			ID:               q.header.ID,
			Response:         true,
			OpCode:           q.header.OpCode,
			Truncated:        a.truncated,
			RecursionDesired: q.header.RecursionDesired,
			// Clients take an empty answer without this for a mistake.
			RecursionAvailable: true,
			RCode:              a.rcode & 0xf,
		},
		Questions:   q.questions,
		Answers:     a.answers,
		Authorities: a.authorities,
	}
	if q.edns {
		opt := dnsmessage.Resource{Body: &dnsmessage.OPTResource{}}
		opt.Header.SetEDNS0(maxUDP, a.rcode, q.dnssecOK) // never fails
		m.Additionals = []dnsmessage.Resource{opt}
	}
	size := maxTCP
	if udp {
		size = min(max(q.udpSize, minUDP), maxUDP)
	}
	raw, err := m.Pack()
	if err == nil && len(raw) <= size {
		return raw
	}
	m.Answers, m.Authorities = nil, nil
	if err == nil && udp {
		m.Truncated = true // the client asks again over TCP
	} else {
		m.RCode = dnsmessage.RCodeServerFailure
	}
	if raw, err = m.Pack(); err != nil {
		return nil
	}
	return raw
}
