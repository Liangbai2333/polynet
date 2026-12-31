package easytier

import (
	"context"
	"encoding/binary"
	"hash/maphash"
	"log/slog"
	"sync"
	"time"

	"github.com/liangbai2333/polynet/internal/network"
)

const (
	// maxSend is the longest packet that Send takes, the MTU of the local
	// TUN.
	maxSend = 1280

	// sendLanes is how many goroutines send a network's packets. SendPacket
	// takes about 20 µs, but concurrent calls get done together.
	sendLanes = 4

	// laneLen is how many packets wait in each lane. Send drops the rest.
	laneLen = 256
)

// outbound takes the packets for a running instance from Send. Each of its
// goroutines has a queue of its own, a lane, and all packets of a connection
// go through the same one, which keeps them in order. Only fragments can go
// through another one than the connection's other packets.
type outbound struct {
	lanes  [sendLanes]chan outPacket
	errors errorLog
}

type outPacket struct {
	buf *[maxSend]byte // from buffers
	len int
}

// buffers holds *[maxSend]byte for the packets in all networks' lanes.
var buffers = sync.Pool{New: func() any { return new([maxSend]byte) }}

// packetSender is what outbound needs of *corehost.Instance.
type packetSender interface {
	// SendPacket returns once it no longer uses packet, even if ctx ends
	// before.
	SendPacket(ctx context.Context, packet []byte) error
}

// newOutbound returns an outbound that logs errors to log, after redacting
// them.
func newOutbound(log *slog.Logger, r *redactor) *outbound {
	o := &outbound{errors: errorLog{log: log, redact: r, what: "EasyTier did not take a packet"}}
	for i := range o.lanes {
		o.lanes[i] = make(chan outPacket, laneLen)
	}
	return o
}

// send queues a copy of pkt. It never blocks. It reports false if it dropped
// pkt: the lane is full, or pkt is not an IPv4 packet of at most maxSend
// bytes.
func (o *outbound) send(pkt []byte) bool {
	if len(pkt) < 20 || len(pkt) > maxSend || pkt[0]>>4 != 4 {
		return false
	}
	buf := buffers.Get().(*[maxSend]byte)
	select {
	case o.lanes[laneOf(pkt)] <- outPacket{buf, copy(buf[:], pkt)}:
		return true
	default:
		buffers.Put(buf)
		return false
	}
}

// run passes the packets in one lane to inst until ctx ends.
func (o *outbound) run(ctx context.Context, lane <-chan outPacket, inst packetSender) {
	done := ctx.Done()
	for {
		select {
		case <-done:
			return
		case p := <-lane:
			// Cancellation may have been ready too. Do not feed queued
			// packets to the retiring instance.
			select {
			case <-done:
				buffers.Put(p.buf)
				return
			default:
			}
			err := inst.SendPacket(ctx, p.buf[:p.len])
			buffers.Put(p.buf)
			if err != nil && ctx.Err() == nil {
				o.errors.add(err)
			}
		}
	}
}

var laneSeed = maphash.MakeSeed()

// laneOf returns the lane for pkt, which has at least 20 bytes. It depends on
// the protocol and the addresses, and with TCP and UDP also on the ports.
// Fragments have no ports, except for the first one of a packet. That one
// must not go elsewhere than the others, so its ports do not count.
func laneOf(pkt []byte) int {
	const (
		tcp = 6
		udp = 17
	)
	var key [13]byte
	key[0] = pkt[9]
	copy(key[1:], pkt[12:20])
	fragment := binary.BigEndian.Uint16(pkt[6:])&0x3fff != 0 // more to come, or an offset
	if ports := int(pkt[0]&15) * 4; !fragment && (key[0] == tcp || key[0] == udp) && len(pkt) >= ports+4 {
		copy(key[9:], pkt[ports:ports+4])
	}
	return int(maphash.Bytes(laneSeed, key[:]) % sendLanes)
}

// packetSource is what receivePackets needs of *corehost.Instance.
type packetSource interface {
	ReceivePacket(ctx context.Context) ([]byte, error)
}

// receivePackets passes what inst receives to receive, one packet at a time,
// until ctx ends or inst is closed.
func receivePackets(ctx context.Context, inst packetSource, receive network.Receiver) {
	var bufs [1][]byte
	buf := make([]byte, network.ReceiveHeadroom, 2048) // grows if a packet needs more
	for {
		pkt, err := inst.ReceivePacket(ctx)
		if err != nil {
			return
		}
		buf = append(buf[:network.ReceiveHeadroom], pkt...)
		bufs[0] = buf
		receive(bufs[:], network.ReceiveHeadroom)
	}
}

// errorLog logs errors that can come with every packet, at debug level. An
// error like the last one is logged again only after a minute. Safe for
// concurrent use.
type errorLog struct {
	log    *slog.Logger
	redact *redactor
	what   string

	mu   sync.Mutex
	last string
	at   time.Time
}

func (l *errorLog) add(err error) {
	text := l.redact.redact(err.Error())
	l.mu.Lock()
	defer l.mu.Unlock()
	if now := time.Now(); text != l.last || now.Sub(l.at) >= time.Minute {
		l.last, l.at = text, now
		l.log.Debug(l.what, "err", text)
	}
}
