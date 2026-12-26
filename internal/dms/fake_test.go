package dms

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/K0I05/its-exercisers/internal/mib"
	"github.com/K0I05/its-exercisers/internal/snmp"
)

// fake is a small message sign that follows the standard, for the tests of
// the exerciser. A test breaks it in one way and looks whether that is found.
type fake struct {
	version int
	mib     *mib.MIB

	mu       sync.Mutex
	values   map[string]snmp.Value
	order    []snmp.OID
	clock    int64 // seconds ahead of this computer
	sets     int
	requests int

	// Ways to be broken.
	answer func(r snmp.Request, normal func() ([]snmp.Var, int64, int64)) ([]snmp.Var, int64, int64)
	packet func(n int, b []byte) []byte // changes or drops an answer
	fault  map[string]bool

	conn  net.PacketConn
	start sync.Once
}

const fakeWidth, fakeHeight = 60, 27

func newFake(t *testing.T, version int, faults ...string) *fake {
	t.Helper()
	m, err := mib.Load(fmt.Sprintf("1203v%d", version))
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{version: version, mib: m, values: map[string]snmp.Value{}, fault: map[string]bool{}}
	for _, x := range faults {
		f.fault[x] = true
	}
	f.fill()
	if f.conn, err = net.ListenPacket("udp", "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.conn.Close() })
	return f
}

// address switches the sign on. It has to be in its final state by then.
func (f *fake) address() string {
	f.start.Do(func() { go f.serve() })
	return f.conn.LocalAddr().String()
}

func (f *fake) serve() {
	buf := make([]byte, 65535)
	for n := 1; ; n++ {
		size, from, err := f.conn.ReadFrom(buf)
		if err != nil {
			return
		}
		out := snmp.Answer(buf[:size], func(r snmp.Request) ([]snmp.Var, int64, int64) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.requests++
			if r.Op == "SET" {
				f.sets++
			}
			normal := func() ([]snmp.Var, int64, int64) { return f.handle(r) }
			if f.answer != nil {
				return f.answer(r, normal)
			}
			return normal()
		})
		if f.packet != nil {
			out = f.packet(n, out)
		}
		if out != nil {
			f.conn.WriteTo(out, from)
		}
	}
}

func (f *fake) oid(name string) (snmp.OID, bool) {
	base, index, has := strings.Cut(name, ".")
	o := f.mib.Object(base)
	if o == nil {
		return nil, false
	}
	if !has {
		return o.OID.Append(0), true
	}
	i, err := snmp.ParseOID("1.0." + index)
	if err != nil {
		panic(err)
	}
	return o.OID.Append(i[2:]...), true
}

// put sets a value, unless this version does not have the object.
func (f *fake) put(name string, v snmp.Value) {
	if oid, ok := f.oid(name); ok {
		f.values[oid.String()] = v
	}
}

func (f *fake) get(name string) snmp.Value {
	oid, _ := f.oid(name)
	return f.values[oid.String()]
}

func (f *fake) number(name string) int64 { return f.get(name).Int }

func plain(o *mib.Object) snmp.Value {
	least := int64(0)
	if len(o.Ranges) > 0 {
		least = o.Ranges[0].Min
		if o.Type != "octets" && least < 0 {
			least = 0
		}
	}
	if o.Enum != nil {
		first := true
		for k := range o.Enum {
			if first || k < least {
				least, first = k, false
			}
		}
	}
	switch o.Type {
	case "octets":
		return snmp.Octets(make([]byte, least))
	case "oid":
		return snmp.Identifier(snmp.OID{0, 0})
	case "ipaddress":
		return snmp.Value{Tag: snmp.TagIPAddress, Bytes: make([]byte, 4)}
	case "counter":
		return snmp.Counter(least)
	case "gauge":
		return snmp.Value{Tag: snmp.TagGauge, Int: least}
	case "timeticks":
		return snmp.Value{Tag: snmp.TagTimeTicks, Int: least}
	case "opaque":
		return snmp.Value{Tag: snmp.TagOpaque}
	}
	return snmp.Int(least)
}

// rows fills every column of the table that has an object, for each index.
func (f *fake) rows(like string, indexes ...string) {
	table := f.mib.Object(like)
	if table == nil {
		return
	}
	for _, o := range f.mib.Objects {
		if len(o.OID) != len(table.OID) || !o.OID.HasPrefix(table.OID[:len(table.OID)-1]) {
			continue
		}
		for _, index := range indexes {
			v := plain(o)
			for i, name := range o.Index {
				if name == o.Name {
					n, _ := strconv.Atoi(strings.Split(index, ".")[i])
					v = snmp.Int(int64(n))
				}
			}
			f.put(o.Name+"."+index, v)
		}
	}
}

func count(n int, format string) (out []string) {
	for i := 1; i <= n; i++ {
		out = append(out, fmt.Sprintf(format, i))
	}
	return
}

func (f *fake) fill() {
	for _, o := range f.mib.Objects {
		log := strings.HasPrefix(o.Name, "maxEvent") || o.Name == "numEvents" // it keeps no log
		if o.Scalar() && !log {
			f.put(o.Name, plain(o))
		}
	}
	for name, n := range map[string]int64{
		"dmsSignType": 6, "dmsBeaconType": 4, "dmsSignHeight": 2000, "dmsSignWidth": 5000, "vmsSignHeightPixels": fakeHeight, "vmsSignWidthPixels": fakeWidth,
		"numFonts": 2, "maxFontCharacters": 255, "fontMaxCharacterSize": 32, "defaultFont": 1, "dmsMaxNumberPages": 3, "dmsMaxMultiStringLength": 500, "dmsColorScheme": 1,
		"defaultJustificationLine": 3, "defaultJustificationPage": 3, "defaultPageOnTime": 30,
		"dmsNumPermanentMsg": 1, "dmsMaxChangeableMsg": 5, "dmsFreeChangeableMemory": 5000, "dmsMaxVolatileMsg": 2, "dmsFreeVolatileMemory": 2000,
		"dmsControlMode": 4, "dmsActivateMsgError": 2, "dmsValidateMessageError": 2, "dmsMultiSyntaxError": 2, "dmsActivateMessageState": 1, "dmsMsgSourceMode": 8,
		"dmsMessageTimeRemaining": 65535, "dmsIllumControl": 2, "dmsIllumMaxPhotocellLevel": 1023, "dmsIllumPhotocellLevelStatus": 300, "dmsIllumNumBrightLevels": 8,
		"dmsIllumBrightLevelStatus": 3, "dmsIllumBrightnessValuesError": 2, "numActionTableEntries": 4, "maxTimeBaseScheduleEntries": 4, "maxDayPlans": 3, "maxDayPlanEvents": 2,
		"dmsGraphicMaxEntries": 2, "dmsGraphicMaxSize": 1024, "dmsGraphicBlockSize": 64, "globalMaxModules": 1, "pixelTestActivation": 2,
		"dmsStatDoorOpen": 0, "pixelFailureTableNumRows": 0, "statMultiFieldRows": 0,
	} {
		f.put(name, snmp.Int(n))
	}
	f.put("availableGraphicMemory", plainLike(f, "availableGraphicMemory", 2048))
	f.put("dmsSignTechnology", snmp.Int(2)) // LED
	f.put("dmsSupportedMultiTags", snmp.Octets([]byte{0xFF, 0xFF, 0xFF, 0xFF}))
	curve := []byte{2}
	for _, n := range []uint16{100, 0, 500, 60000, 501, 1023} {
		curve = binary.BigEndian.AppendUint16(curve, n)
	}
	f.put("dmsIllumBrightnessValues", snmp.Octets(curve))
	f.rows("moduleNumber", "1")
	f.rows("fontIndex", "1", "2")
	f.rows("characterNumber", append(count(4, "1.%d"), count(4, "2.%d")...)...)
	// Four characters in each font: A, B, C and D.
	for _, o := range []string{"characterNumber", "characterWidth", "characterBitmap"} {
		for font := 1; font <= 2; font++ {
			for i := 1; i <= 4; i++ {
				at, _ := f.oid(fmt.Sprintf("%s.%d.%d", o, font, i))
				delete(f.values, at.String())
				v := snmp.Int(int64(64 + i))
				if o == "characterWidth" {
					v = snmp.Int(0)
					if font == 1 {
						v = snmp.Int(5)
					}
				} else if o == "characterBitmap" {
					v = snmp.Octets(nil)
					if font == 1 {
						v = snmp.Octets([]byte{0x74, 0x63, byte(i), 0xC6, 0x20})
					}
				}
				f.put(fmt.Sprintf("%s.%d.%d", o, font, 64+i), v)
			}
		}
	}
	f.put("fontNumber.1", snmp.Int(1))
	f.put("fontHeight.1", snmp.Int(7))
	f.put("fontCharSpacing.1", snmp.Int(1))
	f.put("fontLineSpacing.1", snmp.Int(2))
	f.put("fontStatus.1", snmp.Int(6))
	f.put("fontNumber.2", snmp.Int(2))
	f.put("fontHeight.2", snmp.Int(0))
	f.put("fontVersionID.1", snmp.Int(int64(f.font("1").version())))
	if f.fault["font version"] {
		f.put("fontVersionID.1", snmp.Int(int64(f.font("1").version()^1)))
	}
	messages := append(append([]string{"2.1", "5.1", "6.1"}, count(5, "3.%d")...), count(2, "4.%d")...)
	if f.version >= 2 {
		messages = append(messages, count(255, "7.%d")...)
	}
	f.rows("dmsMessageNumber", messages...)
	for _, m := range messages {
		f.put("dmsMessageRunTimePriority."+m, snmp.Int(255))
	}
	f.message("2.1", "HELLO", "maker", 255)
	f.message("6.1", "", "", 255)
	for i := 1; i <= 255 && f.version >= 2; i++ {
		m := fmt.Sprintf("7.%d", i)
		f.put("dmsMessageStatus."+m, snmp.Int(4))
		f.put("dmsMessageRunTimePriority."+m, snmp.Int(int64(i)))
	}
	f.show("2.1", []byte{0, 0, 0, 0}, 65535)
	f.rows("dmsGraphicIndex", "1", "2")
	f.rows("dmsGraphicBitmapIndex", "1.1", "2.1")
	f.rows("dmsActionIndex", count(4, "%d")...)
	f.rows("timeBaseScheduleNumber", count(4, "%d")...)
	for i := 1; i <= 4; i++ {
		for _, o := range []string{"Month", "Day", "Date"} {
			f.put(fmt.Sprintf("timeBaseSchedule%s.%d", o, i), snmp.Int(0))
		}
	}
	f.rows("dayPlanNumber", "1.1", "1.2", "2.1", "2.2", "3.1", "3.2")
	f.order = f.order[:0]
	for k := range f.values {
		oid, _ := snmp.ParseOID(k)
		f.order = append(f.order, oid)
	}
	slices.SortFunc(f.order, snmp.OID.Compare)
}

func plainLike(f *fake, name string, n int64) snmp.Value {
	o := f.mib.Object(name)
	if o == nil {
		return snmp.Int(n)
	}
	v := plain(o)
	v.Int = n
	return v
}

func (f *fake) crc(m string) int64 {
	memory, _ := strconv.Atoi(m[:1])
	return int64(messageCRC(int64(memory), f.get("dmsMessageMultiString."+m).Bytes, f.number("dmsMessageBeacon."+m), f.number("dmsMessagePixelService."+m)))
}

func (f *fake) message(m, multi, owner string, priority int64) {
	f.put("dmsMessageMultiString."+m, snmp.Text(multi))
	f.put("dmsMessageOwner."+m, snmp.Text(owner))
	f.put("dmsMessageRunTimePriority."+m, snmp.Int(priority))
	f.put("dmsMessageCRC."+m, snmp.Int(f.crc(m)))
	f.put("dmsMessageStatus."+m, snmp.Int(4))
}

// id is the message code of a message.
func (f *fake) id(m string) []byte {
	var memory, number int64
	fmt.Sscanf(m, "%d.%d", &memory, &number)
	return messageID(memory, number, uint16(f.number("dmsMessageCRC."+m)))
}

func (f *fake) show(m string, from []byte, minutes int64) {
	for _, o := range []string{"MultiString", "Owner", "CRC", "Beacon", "PixelService", "RunTimePriority"} {
		f.put("dmsMessage"+o+".5.1", f.get("dmsMessage"+o+"."+m))
	}
	f.put("dmsMessageStatus.5.1", snmp.Int(4))
	f.put("dmsMsgTableSource", snmp.Octets(f.id(m)))
	f.put("dmsMsgRequesterID", snmp.Value{Tag: tagOf(f, "dmsMsgRequesterID"), Bytes: from})
	f.put("dmsMsgSourceMode", snmp.Int(8))
	f.put("dmsMessageTimeRemaining", snmp.Int(minutes))
	f.put("dmsActivateMsgError", snmp.Int(2))
	if f.version >= 2 {
		f.put("dmsMultiSyntaxError", snmp.Int(2))
	}
	f.put("shortErrorStatus", snmp.Int(f.number("shortErrorStatus")&^(1<<7)))
}

func tagOf(f *fake, name string) byte { return plain(f.mib.Object(name)).Tag }

func (f *fake) font(row string) (x font) {
	x = font{number: f.number("fontNumber." + row), height: f.number("fontHeight." + row), charSpacing: f.number("fontCharSpacing." + row), lineSpacing: f.number("fontLineSpacing." + row)}
	for c := int64(65); c <= 68; c++ {
		at := fmt.Sprintf(".%s.%d", row, c)
		x.characters = append(x.characters, character{c, f.number("characterWidth" + at), f.get("characterBitmap" + at).Bytes})
	}
	return
}

func (f *fake) handle(r snmp.Request) (out []snmp.Var, status, index int64) {
	now := snmp.Counter(time.Now().Unix() + f.clock)
	f.put("globalTime", now)
	f.put("controllerLocalTime", now)
	switch r.Op {
	case "GET":
		for i, v := range r.Vars {
			x, ok := f.values[v.OID.String()]
			if !ok {
				return nil, snmp.NoSuchName, int64(i + 1)
			}
			out = append(out, snmp.Var{OID: v.OID, Value: x})
		}
	case "GETNEXT":
		for i, v := range r.Vars {
			n, found := slices.BinarySearchFunc(f.order, v.OID, snmp.OID.Compare)
			if found {
				n++
			}
			if n == len(f.order) {
				return nil, snmp.NoSuchName, int64(i + 1)
			}
			out = append(out, snmp.Var{OID: f.order[n], Value: f.values[f.order[n].String()]})
		}
	case "SET":
		for i, v := range r.Vars {
			if _, ok := f.values[v.OID.String()]; !ok {
				return nil, snmp.NoSuchName, int64(i + 1)
			}
			o, at := f.mib.Find(v.OID)
			if !o.Writable {
				return nil, snmp.NoSuchName, int64(i + 1)
			}
			if o.Check(v.Value) != nil {
				return nil, snmp.BadValue, int64(i + 1)
			}
			if status := f.set(o.Name, at.String(), v.Value); status != 0 {
				return nil, status, int64(i + 1)
			}
		}
		out = r.Vars
	}
	return
}

func (f *fake) set(name, index string, v snmp.Value) int64 {
	at := name + "." + index
	switch {
	case name == "dmsControlMode" && f.version >= 2 && !f.fault["control mode"]:
		return snmp.BadValue
	case name == "globalTime":
		f.clock = v.Int - time.Now().Unix()
		return 0
	case name == "dmsMessageStatus":
		return f.messageStatus(index, v.Int)
	case strings.HasPrefix(name, "dmsMessage") && strings.Contains(index, "."):
		if f.number("dmsMessageStatus."+index) != 2 {
			return snmp.GenErr
		}
	case name == "dmsActivateMessage":
		return f.activate(v.Bytes)
	case name == "fontStatus" || name == "dmsGraphicStatus":
		return f.storeStatus(name, index, v.Int)
	case strings.HasPrefix(name, "font") || strings.HasPrefix(name, "character"):
		if f.version >= 2 && f.number("fontStatus."+index[:1]) != 2 {
			return snmp.GenErr
		}
	case strings.HasPrefix(name, "dmsGraphic"):
		if f.number("dmsGraphicStatus."+index[:1]) != 2 {
			return snmp.GenErr
		}
	case name == "pixelTestActivation":
		return 0 // over at once
	case name == "dmsIllumControl":
		modes := map[int][]int64{1: {2, 3, 4}}[f.version]
		if modes == nil {
			modes = []int64{2, 3, 5, 6}
		}
		if !slices.Contains(modes, v.Int) {
			return snmp.BadValue
		}
		if v.Int == 6 {
			f.put("dmsIllumManLevel", snmp.Int(1))
		} else if v.Int > 3 {
			f.put("dmsIllumManLevel", f.get("dmsIllumBrightLevelStatus"))
		}
	case name == "dmsIllumManLevel":
		most := f.number("dmsIllumNumBrightLevels")
		if f.number("dmsIllumControl") == 6 {
			most = 2
		}
		if v.Int > most {
			return snmp.BadValue
		}
		if f.number("dmsIllumControl") > 3 && !f.fault["brightness stuck"] {
			f.put("dmsIllumBrightLevelStatus", v)
		}
	case name == "dmsIllumBrightnessValues":
		rows, err := parseCurve(v.Bytes)
		if err != nil {
			return snmp.GenErr
		}
		if checkCurve(rows, 8, 1023) != "" && !f.fault["brightness gap"] {
			f.put("dmsIllumBrightnessValuesError", snmp.Int(3))
			return snmp.GenErr
		}
		f.put("dmsIllumBrightnessValuesError", snmp.Int(2))
	}
	if f.fault["forgets"] && name == "defaultFlashOn" {
		return 0
	}
	f.put(at, v)
	return 0
}

func (f *fake) messageStatus(m string, want int64) int64 {
	status := "dmsMessageStatus." + m
	now := f.number(status)
	if m[0] != '3' && m[0] != '4' {
		return snmp.GenErr
	}
	switch {
	case want == 6:
		f.put(status, snmp.Int(2))
	case want == 7 && now == 2:
		problem, position := f.syntax(string(f.get("dmsMessageMultiString." + m).Bytes))
		if f.fault["wrong reason"] && problem != 2 {
			problem = 1
		}
		if f.fault["accepts all"] {
			problem = 2
		}
		f.put("dmsMultiSyntaxError", snmp.Int(problem))
		f.put("dmsMultiSyntaxErrorPosition", snmp.Int(position))
		crc := f.crc(m)
		if f.fault["message crc"] {
			crc = crc>>8 | crc&0xFF<<8
		}
		f.put("dmsMessageCRC."+m, snmp.Int(crc))
		if problem == 2 {
			f.put("dmsValidateMessageError", snmp.Int(2))
			f.put(status, snmp.Int(4))
		} else {
			f.put("dmsValidateMessageError", snmp.Int(5))
			f.put(status, snmp.Int(5))
		}
	case want == 8:
		if f.fault["no delete"] {
			break
		}
		for _, o := range []string{"MultiString", "Owner", "CRC", "Beacon", "PixelService"} {
			if x := f.mib.Object("dmsMessage" + o); x != nil {
				f.put(x.Name+"."+m, plain(x))
			}
		}
		f.put("dmsMessageRunTimePriority."+m, snmp.Int(255))
		f.put(status, snmp.Int(1))
	case want <= 5:
		return snmp.BadValue
	default:
		return snmp.GenErr
	}
	f.countMessages()
	return 0
}

func (f *fake) countMessages() {
	for memory, name := range map[byte]string{'3': "dmsNumChangeableMsg", '4': "dmsNumVolatileMsg"} {
		n := int64(0)
		for i := 1; i <= 5; i++ {
			if f.number(fmt.Sprintf("dmsMessageStatus.%c.%d", memory, i)) == 4 {
				n++
			}
		}
		f.put(name, snmp.Int(n))
	}
}

// syntax finds the first mistake in a MULTI string: the reason and its place.
func (f *fake) syntax(multi string) (reason, position int64) {
	pages, line := 1, 0
	for i := 0; i < len(multi); {
		if multi[i] != '[' {
			if line++; line*6 > fakeWidth {
				return 5, int64(i)
			}
			i++
			continue
		}
		end := strings.IndexByte(multi[i:], ']')
		if end < 0 {
			return 3, int64(i)
		}
		body := multi[i+1 : i+end]
		name := strings.TrimRight(strings.SplitN(body, ",", 2)[0], "0123456789")
		var args []string
		if rest := body[len(name):]; rest != "" {
			args = strings.Split(rest, ",")
		}
		switch name {
		case "np":
			line = 0
			if pages++; pages > 3 {
				return 12, int64(i)
			}
		case "nl":
			line = 0
		case "fo":
			row := ""
			for _, r := range []string{"1", "2"} {
				if len(args) > 0 && strconv.FormatInt(f.number("fontNumber."+r), 10) == args[0] && (f.version == 1 || f.number("fontStatus."+r) >= 4) {
					row = r
				}
			}
			if row == "" {
				return 6, int64(i)
			}
			if len(args) == 2 && args[1] != fmt.Sprintf("%04X", f.number("fontVersionID."+row)) {
				return 13, int64(i)
			}
		case "g":
			row := ""
			for _, r := range []string{"1", "2"} {
				if len(args) > 0 && strconv.FormatInt(f.number("dmsGraphicNumber."+r), 10) == args[0] && f.number("dmsGraphicStatus."+r) >= 4 {
					row = r
				}
			}
			if row == "" {
				return 15, int64(i)
			}
			if len(args) == 4 && args[3] != fmt.Sprintf("%04X", f.number("dmsGraphicID."+row)) {
				return 14, int64(i)
			}
		case "f":
			if n, _ := strconv.Atoi(args[0]); n > 13 {
				return 3, int64(i)
			}
		case "jp", "jl", "cf", "pb", "cr", "tr", "sc", "/sc", "fl", "/fl", "flt", "flo", "hc", "pt", "mvcl", "mvcr", "mvll", "mvlr":
		default:
			if !regexp.MustCompile(`^(pt\d+o|flt\d+o|flo\d+t)$`).MatchString(name) {
				return 3, int64(i)
			}
		}
		i += end + 1
	}
	return 2, 0
}

func (f *fake) activate(b []byte) int64 {
	m := fmt.Sprintf("%d.%d", b[3], binary.BigEndian.Uint16(b[4:]))
	refuse := func(reason int64) int64 {
		if f.fault["error code"] {
			reason = 1
		}
		f.put("dmsActivateMsgError", snmp.Int(reason))
		f.put("dmsActivateErrorMsgCode", snmp.Octets(b))
		if !f.fault["silent"] {
			f.put("shortErrorStatus", snmp.Int(f.number("shortErrorStatus")|1<<7))
		}
		return snmp.GenErr
	}
	oid, _ := f.oid("dmsMessageStatus." + m)
	status, ok := f.values[oid.String()]
	switch {
	case b[3] < 2 || b[3] > 7:
		return refuse(5)
	case !ok:
		return refuse(6)
	case status.Int != 4:
		return refuse(4)
	case !bytes.Equal(f.id(m), b[3:8]) && !f.fault["any crc"]:
		return refuse(7)
	case int64(b[2]) < f.number("dmsMessageRunTimePriority.5.1") && !f.fault["no priority"]:
		return refuse(3)
	}
	f.show(m, b[8:12], int64(binary.BigEndian.Uint16(b)))
	if f.fault["wrong text"] {
		f.put("dmsMessageMultiString.5.1", snmp.Text("OTHER"))
	}
	return 0
}

func (f *fake) storeStatus(name, row string, want int64) int64 {
	status := name + "." + row
	now := f.number(status)
	switch {
	case want == 7 && (now == 1 || now == 4 || now == 2):
		f.put(status, snmp.Int(2))
	case want == 8 && now == 2 && name == "fontStatus":
		f.put("fontVersionID."+row, snmp.Int(int64(f.font(row).version())))
		f.put(status, snmp.Int(4))
	case want == 8 && now == 2:
		g := graphic{number: f.number("dmsGraphicNumber." + row), height: f.number("dmsGraphicHeight." + row), width: f.number("dmsGraphicWidth." + row),
			kind: f.number("dmsGraphicType." + row), transparent: f.number("dmsGraphicTransparentEnabled." + row), color: f.get("dmsGraphicTransparentColor." + row).Bytes}
		g.bitmap = f.get("dmsGraphicBlockBitmap." + row + ".1").Bytes[:g.size()]
		f.put("dmsGraphicID."+row, snmp.Int(int64(g.id())))
		f.put(status, snmp.Int(4))
	case want == 9 && now != 6:
		f.put(status, snmp.Int(1))
	default:
		return snmp.GenErr
	}
	return 0
}

// face is the text on the sign.
func (f *fake) face() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return string(f.get("dmsMessageMultiString.5.1").Bytes)
}

// lasting gives every value a run must leave as it was.
func (f *fake) lasting() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for k, v := range f.values {
		oid, _ := snmp.ParseOID(k)
		o, index := f.mib.Find(oid)
		row := strings.HasPrefix(o.Name, "font") || strings.HasPrefix(o.Name, "character") || strings.HasPrefix(o.Name, "dmsGraphic")
		manual := o.Name == "dmsIllumManLevel" // means nothing under automatic control
		if !o.Writable || manual || o.Name == "globalTime" || o.Name == "dmsActivateMessage" || row && strings.HasPrefix(index.String(), "2") && !strings.HasSuffix(o.Name, "Status") {
			continue // what an empty row still holds does not matter
		}
		out[o.Name+"."+index.String()] = v.String()
	}
	return out
}
