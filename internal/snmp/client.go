package snmp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"
)

// ErrNoAnswer means nothing usable came back within the time allowed.
var ErrNoAnswer = errors.New("no answer")

// Error codes of SNMPv1.
const (
	NoError    = 0
	TooBig     = 1
	NoSuchName = 2
	BadValue   = 3
	ReadOnly   = 4
	GenErr     = 5
)

// StatusName is the name the protocol gives an error code.
func StatusName(n int64) string {
	names := []string{"noError", "tooBig", "noSuchName", "badValue", "readOnly", "genErr"}
	if n >= 0 && int(n) < len(names) {
		return names[n]
	}
	return fmt.Sprintf("error %d", n)
}

// Exchange is one request and what came back.
type Exchange struct {
	Number   int
	Time     time.Time
	Test     string // what the exerciser was doing
	Op       string // GET, GETNEXT or SET
	Sent     []Var
	Received []Var
	Status   int64
	Index    int64
	Duration time.Duration
	Attempts int
	Err      error // nothing came back, or what came back could not be read
}

// OK reports whether the device answered without an error.
func (e *Exchange) OK() bool { return e.Err == nil && e.Status == NoError }

// Outcome is the result in a few words.
func (e *Exchange) Outcome() string {
	switch {
	case e.Err != nil:
		return e.Err.Error()
	case e.Status != NoError && e.Index > 0:
		return fmt.Sprintf("%s for item %d", StatusName(e.Status), e.Index)
	}
	return StatusName(e.Status)
}

// Client talks to one device.
type Client struct {
	Community string // used for reading
	WriteName string // used for SET; empty means the same as Community
	Timeout   time.Duration
	Retries   int           // extra attempts for reads; a SET is sent once
	Pause     time.Duration // rest between requests, for slow links
	Record    func(*Exchange)
	Test      string // written in every exchange

	mu     sync.Mutex
	conn   net.Conn
	nextID int64
	count  int
}

// Dial opens a socket for a device. Nothing is sent yet.
func Dial(address string) (*Client, error) {
	conn, err := net.Dial("udp", address)
	if err != nil {
		return nil, err
	}
	return &Client{
		Community: "public", Timeout: 3 * time.Second, Retries: 2,
		conn: conn, nextID: time.Now().UnixNano() & 0xFFFFFF,
	}, nil
}

// Close gives the socket back.
func (c *Client) Close() error { return c.conn.Close() }

// LocalIP is the address requests are sent from.
func (c *Client) LocalIP() net.IP {
	if a, ok := c.conn.LocalAddr().(*net.UDPAddr); ok {
		return a.IP
	}
	return net.IPv4zero
}

// Get reads object instances, all in one request.
func (c *Client) Get(ctx context.Context, names ...OID) *Exchange {
	return c.do(ctx, pduGet, "GET", names2vars(names))
}

// Next asks for whatever follows each name.
func (c *Client) Next(ctx context.Context, names ...OID) *Exchange {
	return c.do(ctx, pduGetNext, "GETNEXT", names2vars(names))
}

// Set writes values, all in one request.
func (c *Client) Set(ctx context.Context, vars ...Var) *Exchange {
	return c.do(ctx, pduSet, "SET", vars)
}

func names2vars(names []OID) []Var {
	out := make([]Var, len(names))
	for i, n := range names {
		out[i] = Var{n, Null()}
	}
	return out
}

func (c *Client) do(ctx context.Context, pdu byte, op string, vars []Var) *Exchange {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.count++
	e := &Exchange{Number: c.count, Time: time.Now(), Test: c.Test, Op: op, Sent: vars}
	community, tries := c.Community, 1+c.Retries
	if pdu == pduSet {
		tries = 1
		if c.WriteName != "" {
			community = c.WriteName
		}
	}
	for e.Attempts < tries {
		e.Attempts++
		e.Err = c.once(ctx, e, message{community: community, pdu: pdu, vars: vars})
		if !errors.Is(e.Err, ErrNoAnswer) || ctx.Err() != nil {
			break
		}
	}
	if ctx.Err() != nil && e.Err != nil {
		e.Err = ctx.Err()
	}
	if c.Record != nil {
		c.Record(e)
	}
	if c.Pause > 0 {
		select {
		case <-ctx.Done():
		case <-time.After(c.Pause):
		}
	}
	return e
}

func (c *Client) once(ctx context.Context, e *Exchange, m message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.nextID++
	m.requestID = c.nextID & 0x7FFFFFFF
	start := time.Now()
	deadline := start.Add(c.Timeout)
	stop := context.AfterFunc(ctx, func() { c.conn.SetReadDeadline(time.Unix(1, 0)) })
	defer stop()
	c.conn.SetReadDeadline(deadline)
	if _, err := c.conn.Write(m.encode()); err != nil {
		return fmt.Errorf("%w: %v", ErrNoAnswer, err)
	}
	var refused error
	buf := make([]byte, 65535)
	for {
		n, err := c.conn.Read(buf)
		if err != nil {
			var timeout net.Error
			if errors.As(err, &timeout) && timeout.Timeout() {
				if refused != nil {
					return refused
				}
				return fmt.Errorf("%w within %s", ErrNoAnswer, c.Timeout)
			}
			// "Connection refused" comes from the device's computer when
			// nothing listens on the port.
			return fmt.Errorf("%w: %v", ErrNoAnswer, err)
		}
		got, err := decode(buf[:n])
		if err != nil {
			// It may be a stray packet, so go on listening, but remember.
			refused = fmt.Errorf("malformed answer: %w", err)
			continue
		}
		if got.requestID != m.requestID {
			continue // a late answer to an earlier attempt
		}
		e.Duration = time.Since(start)
		e.Status, e.Index, e.Received = got.status, got.index, got.vars
		return check(m, got)
	}
}

// check compares an answer with its request as RFC 1157 asks: the same
// community, the same objects in the same order, and for an error a valid
// index.
func check(sent, got message) error {
	bad := func(format string, a ...any) error { return fmt.Errorf("malformed answer: "+format, a...) }
	switch {
	case got.pdu != pduResponse:
		return bad("PDU type 0x%02X instead of a GetResponse", got.pdu)
	case got.community != sent.community:
		return bad("a different community name")
	case len(got.vars) != len(sent.vars):
		return bad("%d objects where %d were asked for", len(got.vars), len(sent.vars))
	case got.index < 0 || got.index > int64(len(sent.vars)):
		return bad("error index %d for %d objects", got.index, len(sent.vars))
	}
	if sent.pdu == pduGetNext && got.status == NoError {
		return nil
	}
	for i := range sent.vars {
		if got.vars[i].OID.Compare(sent.vars[i].OID) != 0 {
			return bad("%s where %s was asked for", got.vars[i].OID, sent.vars[i].OID)
		}
	}
	return nil
}
