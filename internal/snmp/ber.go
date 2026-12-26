// Package snmp is a small SNMPv1 manager written for testing. It keeps a
// record of everything it sends and receives, and it is strict: an answer a
// lenient manager would wave through is reported as malformed.
package snmp

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

// Tags used by SNMPv1 (RFC 1155 and RFC 1157).
const (
	TagInteger   = 0x02
	TagOctets    = 0x04
	TagNull      = 0x05
	TagOID       = 0x06
	tagSequence  = 0x30
	TagIPAddress = 0x40
	TagCounter   = 0x41
	TagGauge     = 0x42
	TagTimeTicks = 0x43
	TagOpaque    = 0x44

	pduGet      = 0xA0
	pduGetNext  = 0xA1
	pduResponse = 0xA2
	pduSet      = 0xA3
)

// OID is an object identifier.
type OID []uint32

// ParseOID reads the dotted form.
func ParseOID(s string) (OID, error) {
	parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(s), "."), ".")
	if len(parts) < 2 {
		return nil, fmt.Errorf("%q is not an object identifier", s)
	}
	out := make(OID, len(parts))
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("%q is not an object identifier", s)
		}
		out[i] = uint32(n)
	}
	if out[0] > 2 || out[0] < 2 && out[1] > 39 {
		return nil, fmt.Errorf("%q is not an object identifier", s)
	}
	return out, nil
}

func (o OID) String() string {
	var b strings.Builder
	for i, n := range o {
		if i > 0 {
			b.WriteByte('.')
		}
		b.WriteString(strconv.FormatUint(uint64(n), 10))
	}
	return b.String()
}

// Append returns a new identifier with more numbers behind it.
func (o OID) Append(n ...uint32) OID {
	out := make(OID, 0, len(o)+len(n))
	return append(append(out, o...), n...)
}

// HasPrefix reports whether o is p or something under it.
func (o OID) HasPrefix(p OID) bool {
	if len(o) < len(p) {
		return false
	}
	for i := range p {
		if o[i] != p[i] {
			return false
		}
	}
	return true
}

// Compare orders identifiers the way GetNext walks them.
func (o OID) Compare(p OID) int {
	for i := 0; i < len(o) && i < len(p); i++ {
		if o[i] != p[i] {
			if o[i] < p[i] {
				return -1
			}
			return 1
		}
	}
	return len(o) - len(p)
}

// Value is one value as it travels. Int holds the numeric types, Bytes the
// octet strings, addresses and opaque data, and OID the identifiers.
type Value struct {
	Tag   byte
	Int   int64
	Bytes []byte
	OID   OID
}

// Int, Octets, Counter and Identifier make values to send.
func Int(n int64) Value      { return Value{Tag: TagInteger, Int: n} }
func Octets(b []byte) Value  { return Value{Tag: TagOctets, Bytes: b} }
func Text(s string) Value    { return Value{Tag: TagOctets, Bytes: []byte(s)} }
func Counter(n int64) Value  { return Value{Tag: TagCounter, Int: n} }
func Identifier(o OID) Value { return Value{Tag: TagOID, OID: o} }
func Null() Value            { return Value{Tag: TagNull} }
func (v Value) IsNumber() bool {
	return v.Tag == TagInteger || v.Tag >= TagCounter && v.Tag <= TagTimeTicks
}
func (v Value) TypeName() string { return tagName(v.Tag) }

// Equal reports whether two values are the same, type included.
func (v Value) Equal(w Value) bool {
	return v.Tag == w.Tag && v.Int == w.Int && string(v.Bytes) == string(w.Bytes) && v.OID.Compare(w.OID) == 0
}

// String shows a value for people: text as text, other octets as hex.
func (v Value) String() string {
	switch v.Tag {
	case TagNull:
		return "null"
	case TagOID:
		return v.OID.String()
	case TagIPAddress:
		if len(v.Bytes) == 4 {
			return net.IP(v.Bytes).String()
		}
	case TagInteger, TagCounter, TagGauge, TagTimeTicks:
		return strconv.FormatInt(v.Int, 10)
	case TagOctets:
		text := len(v.Bytes) > 0
		for _, c := range v.Bytes {
			if c < 0x20 || c > 0x7E {
				text = false
				break
			}
		}
		if len(v.Bytes) == 0 {
			return `""`
		}
		if text {
			return `"` + string(v.Bytes) + `"`
		}
	}
	return Hex(v.Bytes)
}

// Hex shows octets the way the standard writes them.
func Hex(b []byte) string { return strings.TrimSpace(fmt.Sprintf("% X", b)) }

func tagName(t byte) string {
	switch t {
	case TagInteger:
		return "INTEGER"
	case TagOctets:
		return "OCTET STRING"
	case TagNull:
		return "NULL"
	case TagOID:
		return "OBJECT IDENTIFIER"
	case TagIPAddress:
		return "IpAddress"
	case TagCounter:
		return "Counter"
	case TagGauge:
		return "Gauge"
	case TagTimeTicks:
		return "TimeTicks"
	case TagOpaque:
		return "Opaque"
	}
	return fmt.Sprintf("type 0x%02X", t)
}

// Var is one object instance and its value.
type Var struct {
	OID   OID
	Value Value
}

func appendTLV(b []byte, tag byte, body []byte) []byte {
	b = append(b, tag)
	switch n := len(body); {
	case n < 0x80:
		b = append(b, byte(n))
	case n < 0x100:
		b = append(b, 0x81, byte(n))
	default:
		b = append(b, 0x82, byte(n>>8), byte(n))
	}
	return append(b, body...)
}

func intBody(n int64) []byte {
	var b []byte
	for i := 56; i > 0; i -= 8 {
		// Leave out octets that only repeat the sign.
		top, next := byte(n>>i), byte(n>>(i-8))
		if len(b) == 0 && (top == 0 && next < 0x80 || top == 0xFF && next >= 0x80) {
			continue
		}
		b = append(b, top)
	}
	return append(b, byte(n))
}

func oidBody(o OID) []byte {
	if len(o) < 2 {
		return []byte{0} // 0.0, what the "null" identifier is sent as
	}
	var b []byte
	put := func(n uint64) {
		var t [10]byte
		i := len(t) - 1
		t[i] = byte(n & 0x7F)
		for n >>= 7; n > 0; n >>= 7 {
			i--
			t[i] = byte(n&0x7F) | 0x80
		}
		b = append(b, t[i:]...)
	}
	put(uint64(o[0])*40 + uint64(o[1]))
	for _, n := range o[2:] {
		put(uint64(n))
	}
	return b
}

func appendValue(b []byte, v Value) []byte {
	switch v.Tag {
	case TagInteger, TagCounter, TagGauge, TagTimeTicks:
		return appendTLV(b, v.Tag, intBody(v.Int))
	case TagOID:
		return appendTLV(b, v.Tag, oidBody(v.OID))
	case TagNull:
		return append(b, TagNull, 0)
	}
	return appendTLV(b, v.Tag, v.Bytes)
}

type message struct {
	community string
	pdu       byte
	requestID int64
	status    int64
	index     int64
	vars      []Var
}

func (m message) encode() []byte {
	var list []byte
	for _, v := range m.vars {
		one := appendTLV(nil, TagOID, oidBody(v.OID))
		list = appendTLV(list, tagSequence, appendValue(one, v.Value))
	}
	var pdu []byte
	for _, n := range []int64{m.requestID, m.status, m.index} {
		pdu = appendTLV(pdu, TagInteger, intBody(n))
	}
	pdu = appendTLV(pdu, tagSequence, list)
	body := appendTLV(nil, TagInteger, []byte{0}) // version-1
	body = appendTLV(body, TagOctets, []byte(m.community))
	body = appendTLV(body, m.pdu, pdu)
	return appendTLV(nil, tagSequence, body)
}

var errShort = errors.New("the answer ends in the middle of a value")

type reader struct{ b []byte }

func (r *reader) next() (tag byte, body []byte, err error) {
	if len(r.b) < 2 {
		return 0, nil, errShort
	}
	tag, n, head := r.b[0], int(r.b[1]), 2
	if n&0x80 != 0 {
		count := n & 0x7F
		if count == 0 || count > 4 {
			return 0, nil, fmt.Errorf("a length written in a form SNMP does not allow (0x%02X)", n)
		}
		if len(r.b) < 2+count {
			return 0, nil, errShort
		}
		n = 0
		for _, c := range r.b[2 : 2+count] {
			n = n<<8 | int(c)
		}
		head += count
	}
	if n < 0 || n > len(r.b)-head {
		return 0, nil, errShort
	}
	body, r.b = r.b[head:head+n], r.b[head+n:]
	return tag, body, nil
}

func (r *reader) want(tag byte, what string) ([]byte, error) {
	got, body, err := r.next()
	if err != nil {
		return nil, err
	}
	if got != tag {
		return nil, fmt.Errorf("%s has type 0x%02X where 0x%02X belongs", what, got, tag)
	}
	return body, nil
}

func (r *reader) integer(what string) (int64, error) {
	body, err := r.want(TagInteger, what)
	if err != nil {
		return 0, err
	}
	return parseInt(body, true)
}

func parseInt(b []byte, signed bool) (int64, error) {
	if len(b) == 0 || len(b) > 5 {
		return 0, fmt.Errorf("a number of %d octets", len(b))
	}
	var n int64
	if signed && b[0]&0x80 != 0 {
		n = -1
	}
	for _, c := range b {
		n = n<<8 | int64(c)
	}
	return n, nil
}

func parseOID(b []byte) (OID, error) {
	if len(b) == 0 {
		return nil, errors.New("an empty object identifier")
	}
	if b[len(b)-1]&0x80 != 0 {
		return nil, errors.New("an object identifier that ends in the middle of a number")
	}
	var out OID
	var n uint64
	for _, c := range b {
		n = n<<7 | uint64(c&0x7F)
		if n > 0xFFFFFFFF+80 {
			return nil, errors.New("an object identifier with a number that is too large")
		}
		if c&0x80 != 0 {
			continue
		}
		if out == nil {
			first := min(n/40, 2)
			out = OID{uint32(first), uint32(n - first*40)}
		} else {
			out = append(out, uint32(n))
		}
		n = 0
	}
	return out, nil
}

func parseValue(tag byte, b []byte) (Value, error) {
	v := Value{Tag: tag}
	var err error
	switch tag {
	case TagInteger:
		v.Int, err = parseInt(b, true)
	case TagCounter, TagGauge, TagTimeTicks:
		// These are never negative. A device that leaves out the leading
		// zero octet means the unsigned number.
		v.Int, err = parseInt(b, false)
	case TagOID:
		v.OID, err = parseOID(b)
	case TagNull:
		if len(b) != 0 {
			err = errors.New("a NULL that is not empty")
		}
	case TagIPAddress:
		if len(b) != 4 {
			err = fmt.Errorf("an IpAddress of %d octets", len(b))
		}
		v.Bytes = append([]byte{}, b...)
	case TagOctets, TagOpaque:
		v.Bytes = append([]byte{}, b...)
	default:
		err = fmt.Errorf("a value of type 0x%02X, which SNMPv1 does not have", tag)
	}
	return v, err
}

func decode(b []byte) (message, error) {
	var m message
	r := &reader{b}
	body, err := r.want(tagSequence, "the message")
	if err != nil {
		return m, err
	}
	if len(r.b) > 0 {
		return m, fmt.Errorf("%d octets behind the message", len(r.b))
	}
	r = &reader{body}
	version, err := r.integer("the version")
	if err != nil {
		return m, err
	}
	if version != 0 {
		return m, fmt.Errorf("SNMP version field %d where SNMPv1 has 0", version)
	}
	community, err := r.want(TagOctets, "the community name")
	if err != nil {
		return m, err
	}
	m.community = string(community)
	var pdu []byte
	if m.pdu, pdu, err = r.next(); err != nil {
		return m, err
	}
	r = &reader{pdu}
	for _, f := range []struct {
		to   *int64
		what string
	}{{&m.requestID, "the request number"}, {&m.status, "the error status"}, {&m.index, "the error index"}} {
		if *f.to, err = r.integer(f.what); err != nil {
			return m, err
		}
	}
	list, err := r.want(tagSequence, "the variable list")
	if err != nil {
		return m, err
	}
	for r = (&reader{list}); len(r.b) > 0; {
		one, err := r.want(tagSequence, "a variable")
		if err != nil {
			return m, err
		}
		in := &reader{one}
		name, err := in.want(TagOID, "an object name")
		if err != nil {
			return m, err
		}
		var v Var
		if v.OID, err = parseOID(name); err != nil {
			return m, err
		}
		tag, body, err := in.next()
		if err != nil {
			return m, err
		}
		if v.Value, err = parseValue(tag, body); err != nil {
			return m, fmt.Errorf("%s: %w", v.OID, err)
		}
		m.vars = append(m.vars, v)
	}
	return m, nil
}
