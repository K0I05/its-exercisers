package dms

import (
	"encoding/hex"
	"net"
	"strings"
	"testing"

	"github.com/K0I05/its-exercisers/internal/snmp"
)

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The worked examples of NTCIP 1203 v03.
func TestStandardExamples(t *testing.T) {
	id := messageID(volatile, 5, messageCRC(volatile, []byte("[jp3]TEST [fl]Flashing[/fl]"), 0, 0))
	if got := snmp.Hex(id); got != "04 00 05 95 F9" {
		t.Errorf("message code %s", got)
	}
	if got := snmp.Hex(activation(267, 55, id, net.IPv4(103, 8, 9, 10))); got != "01 0B 37 04 00 05 95 F9 67 08 09 0A" {
		t.Errorf("activation %s", got)
	}
	f := font{number: 2, height: 7, charSpacing: 1, lineSpacing: 3, characters: []character{
		{0x41, 6, unhex(t, "7B 3C FF CF 3C C0")},
		{0x42, 0, nil},
		{0x34, 7, unhex(t, "1C 59 34 6F E1 83 00")},
	}}
	if got := snmp.Hex(f.encode()); got != "02 07 01 03 01 02 00 34 07 07 1C 59 34 6F E1 83 00 00 41 06 06 7B 3C FF CF 3C C0" {
		t.Errorf("font encoded as %s", got)
	}
	if f.version() != 0xED52 {
		t.Errorf("font version %04X", f.version())
	}
	for _, c := range []struct {
		g    graphic
		data string
		want uint16
	}{
		{graphic{number: 3, height: 6, width: 10, kind: 1, color: []byte{1}}, "84 92 63 08 C2 48 A1 70", 0xB95A},
		{graphic{number: 5, height: 4, width: 4, kind: 3, transparent: 1, color: []byte{7}}, "01 01 01 01 07 07 01 07 07 01 07 07 01 01 01 01", 0x8FE0},
		{graphic{number: 7, height: 2, width: 2, kind: 4, transparent: 1, color: []byte{0, 0xFF, 0}}, "FFFFFF FF00FF 00FF00 FF00FF", 0x078D},
	} {
		c.g.bitmap = unhex(t, c.data)
		if c.g.id() != c.want {
			t.Errorf("graphic %d: %04X, want %04X (%s)", c.g.number, c.g.id(), c.want, snmp.Hex(c.g.encode()))
		}
		if c.g.size() != int64(len(c.g.bitmap)) {
			t.Errorf("graphic %d: size %d", c.g.number, c.g.size())
		}
	}
}
