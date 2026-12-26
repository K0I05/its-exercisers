// Package dms holds the checks for dynamic message signs, NTCIP 1203
// versions 1, 2 and 3.
package dms

import (
	"encoding/binary"
	"fmt"
	"net"
	"sort"

	"github.com/K0I05/its-exercisers/internal/snmp"
)

// Message memory types.
const (
	permanent     = 2
	changeable    = 3
	volatile      = 4
	currentBuffer = 5
	schedule      = 6
	blank         = 7
)

var memoryNames = map[int64]string{permanent: "permanent", changeable: "changeable", volatile: "volatile", currentBuffer: "current buffer", schedule: "schedule", blank: "blank"}

// crc16 is the CRC of ISO/IEC 13239 (the HDLC one) that the standard uses for
// messages, fonts and graphics.
func crc16(b []byte) uint16 {
	crc := uint16(0xFFFF)
	for _, c := range b {
		crc ^= uint16(c)
		for range 8 {
			if crc&1 != 0 {
				crc = crc>>1 ^ 0x8408
			} else {
				crc >>= 1
			}
		}
	}
	return ^crc
}

// checksum is that CRC as the standard's objects hold it: the octet that is
// sent first on a line comes first in the number.
func checksum(b []byte) uint16 {
	c := crc16(b)
	return c<<8 | c>>8
}

// messageCRC covers the text and the two flags. Blank messages have 0.
func messageCRC(memory int64, multi []byte, beacon, pixelService int64) uint16 {
	if memory == blank {
		return 0
	}
	return checksum(append(append([]byte{}, multi...), byte(beacon), byte(pixelService)))
}

// messageID is what other objects use to point at a message.
func messageID(memory, number int64, crc uint16) []byte {
	b := []byte{byte(memory)}
	b = binary.BigEndian.AppendUint16(b, uint16(number))
	return binary.BigEndian.AppendUint16(b, crc)
}

func parseMessageID(b []byte) (memory, number int64, crc uint16, err error) {
	if len(b) != 5 {
		return 0, 0, 0, fmt.Errorf("a message code has 5 octets, this has %d", len(b))
	}
	return int64(b[0]), int64(binary.BigEndian.Uint16(b[1:])), binary.BigEndian.Uint16(b[3:]), nil
}

// activation is the value that asks a sign to show a message.
func activation(minutes, priority int64, id []byte, source net.IP) []byte {
	b := binary.BigEndian.AppendUint16(nil, uint16(minutes))
	b = append(b, byte(priority))
	b = append(b, id...)
	ip := source.To4()
	if ip == nil {
		ip = net.IPv4(127, 0, 0, 1).To4()
	}
	return append(b, ip...)
}

type character struct {
	number, width int64
	bitmap        []byte
}

type font struct {
	number, height, charSpacing, lineSpacing int64
	characters                               []character
}

// length is the length octets of the encoding the standard uses (OER).
func length(b []byte, n int) []byte {
	switch {
	case n < 0x80:
		return append(b, byte(n))
	case n < 0x100:
		return append(b, 0x81, byte(n))
	}
	return append(b, 0x82, byte(n>>8), byte(n))
}

// encode writes a font the way fontVersionID is calculated from.
func (f font) encode() []byte {
	b := []byte{byte(f.number), byte(f.height), byte(f.charSpacing), byte(f.lineSpacing)}
	chars := make([]character, 0, len(f.characters))
	for _, c := range f.characters {
		if c.width > 0 {
			chars = append(chars, c)
		}
	}
	sort.Slice(chars, func(i, j int) bool { return chars[i].number < chars[j].number })
	if n := len(chars); n < 0x100 {
		b = append(b, 1, byte(n))
	} else {
		b = append(b, 2, byte(n>>8), byte(n))
	}
	for _, c := range chars {
		b = append(b, byte(c.number>>8), byte(c.number), byte(c.width))
		b = append(length(b, len(c.bitmap)), c.bitmap...)
	}
	return b
}

func (f font) version() uint16 { return checksum(f.encode()) }

type graphic struct {
	number, height, width, kind, transparent int64
	color                                    []byte
	bitmap                                   []byte
}

// size is how many octets the picture takes, 0 when the type is unknown.
func (g graphic) size() int64 {
	switch g.kind {
	case 1:
		return (g.height*g.width + 7) / 8
	case 2, 3:
		return g.height * g.width
	case 4:
		return 3 * g.height * g.width
	}
	return 0
}

// encode writes a graphic the way dmsGraphicID is calculated from.
func (g graphic) encode() []byte {
	b := []byte{byte(g.number), byte(g.height >> 8), byte(g.height), byte(g.width >> 8), byte(g.width), byte(g.kind), byte(g.transparent)}
	color := [3]byte{}
	copy(color[:], g.color)
	return append(append(b, color[:]...), g.bitmap...)
}

func (g graphic) id() uint16 { return checksum(g.encode()) }

func num(v snmp.Value) int64 { return v.Int }
