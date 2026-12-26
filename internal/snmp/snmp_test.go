package snmp

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A request written out by hand from RFC 1157 and the encoding rules.
func TestEncoding(t *testing.T) {
	oid, err := ParseOID("1.3.6.1.4.1.1206.4.2.3.1.2.0")
	if err != nil {
		t.Fatal(err)
	}
	got := message{community: "public", pdu: pduGet, requestID: 300, vars: []Var{{oid, Null()}}}.encode()
	want := strings.ReplaceAll("302c 020100 04067075626c6963 a01f 0202012c 020100 020100 "+
		"3013 3011 060d 2b060104018936040203010200 0500", " ", "")
	if hex.EncodeToString(got) != want {
		t.Errorf("got  %x\nwant %s", got, want)
	}
	back, err := decode(got)
	if err != nil || back.requestID != 300 || back.vars[0].OID.Compare(oid) != 0 {
		t.Errorf("read back %+v, %v", back, err)
	}
}

func TestNumbers(t *testing.T) {
	for n, want := range map[int64]string{0: "00", 127: "7f", 128: "0080", 255: "00ff", 256: "0100", -1: "ff", -128: "80", -129: "ff7f", 2147483647: "7fffffff", 4294967295: "00ffffffff"} {
		if got := hex.EncodeToString(intBody(n)); got != want {
			t.Errorf("%d is written %s, not %s", n, got, want)
		}
		if back, err := parseInt(intBody(n), true); err != nil || back != n {
			t.Errorf("%d came back as %d, %v", n, back, err)
		}
	}
	// A counter without its leading zero is still not negative.
	if v, err := parseValue(TagCounter, []byte{0xFF, 0xFF, 0xFF, 0xFF}); err != nil || v.Int != 4294967295 {
		t.Errorf("counter %v, %v", v, err)
	}
}

func TestOrder(t *testing.T) {
	for _, x := range [][2]string{{"1.3.6", "1.3.6.1"}, {"1.3.6.2", "1.3.6.10"}, {"1.3.6.1.9", "1.3.6.2"}} {
		a, _ := ParseOID(x[0])
		b, _ := ParseOID(x[1])
		if a.Compare(b) >= 0 || b.Compare(a) <= 0 || a.Compare(a) != 0 {
			t.Errorf("%s has to come before %s", x[0], x[1])
		}
	}
	for _, bad := range []string{"", "1", "1.x", "3.1", "1.40", "1.3.4294967296"} {
		if _, err := ParseOID(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

// Whatever a device sends, reading it gives an error and nothing worse.
func FuzzDecode(f *testing.F) {
	oid, _ := ParseOID("1.3.6.1.4.1.1206.4.2.3.1.2.0")
	good := message{community: "public", pdu: pduResponse, requestID: 1, vars: []Var{{oid, Int(6)}, {oid, Text("x")}, {oid, Identifier(oid)}}}.encode()
	f.Add(good)
	for i := range good {
		f.Add(good[:i])
	}
	f.Add([]byte{0x30, 0x84, 0xFF, 0xFF, 0xFF, 0xFF})
	f.Add([]byte{0x30, 0x80, 0, 0})
	f.Fuzz(func(t *testing.T, b []byte) {
		if m, err := decode(b); err == nil {
			for _, v := range m.vars {
				_ = v.OID.String() + v.Value.String()
			}
		}
	})
}

func device(t *testing.T, answer func(n int, b []byte) []byte) *Client {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	go func() {
		buf := make([]byte, 65535)
		for n := 1; ; n++ {
			size, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			if out := answer(n, bytes.Clone(buf[:size])); out != nil {
				conn.WriteTo(out, from)
			}
		}
	}()
	c, err := Dial(conn.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.Timeout = 50 * time.Millisecond
	return c
}

func echo(v Value) func(Request) ([]Var, int64, int64) {
	return func(r Request) ([]Var, int64, int64) {
		out := append([]Var{}, r.Vars...)
		for i := range out {
			out[i].Value = v
		}
		return out, 0, 0
	}
}

// A read is sent again when it gets lost. A write is not, because the device
// may have carried it out.
func TestSendAgain(t *testing.T) {
	oid := OID{1, 3, 6, 1}
	c := device(t, func(n int, b []byte) []byte {
		if n == 1 {
			return nil
		}
		return Answer(b, echo(Int(5)))
	})
	if e := c.Get(context.Background(), oid); !e.OK() || e.Attempts != 2 {
		t.Errorf("GET: %s after %d attempts", e.Outcome(), e.Attempts)
	}
	var seen atomic.Int32
	c = device(t, func(n int, b []byte) []byte { seen.Add(1); return nil })
	if e := c.Set(context.Background(), Var{oid, Int(1)}); !errors.Is(e.Err, ErrNoAnswer) || e.Attempts != 1 {
		t.Errorf("SET: %s after %d attempts", e.Outcome(), e.Attempts)
	}
	if time.Sleep(20 * time.Millisecond); seen.Load() != 1 {
		t.Errorf("a SET was sent %d times", seen.Load())
	}
}

func TestMalformedAnswers(t *testing.T) {
	change := func(do func(m *message)) func(int, []byte) []byte {
		return func(_ int, b []byte) []byte {
			m, _ := decode(b)
			m.pdu = pduResponse
			m.vars[0].Value = Int(1)
			do(&m)
			return m.encode()
		}
	}
	for name, x := range map[string]func(int, []byte) []byte{
		"another object":         change(func(m *message) { m.vars[0].OID = OID{1, 3, 6, 9} }),
		"one object too many":    change(func(m *message) { m.vars = append(m.vars, m.vars[0]) }),
		"another community name": change(func(m *message) { m.community = "other" }),
		"an error index of 7":    change(func(m *message) { m.status, m.index = NoSuchName, 7 }),
		"a request, not answer":  change(func(m *message) { m.pdu = pduGet }),
		"half a packet":          func(_ int, b []byte) []byte { return b[:len(b)/2] },
	} {
		c := device(t, x)
		c.Retries = 0
		if e := c.Get(context.Background(), OID{1, 3, 6, 1}); e.Err == nil || !strings.Contains(e.Err.Error(), "malformed") {
			t.Errorf("%s: %s", name, e.Outcome())
		}
	}
}
