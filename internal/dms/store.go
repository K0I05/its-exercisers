package dms

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/K0I05/its-exercisers/internal/exercise"
	"github.com/K0I05/its-exercisers/internal/snmp"
)

// slot is an empty place in the message table that the tests may use.
type slot struct{ memory, number int64 }

func (p slot) String() string { return fmt.Sprintf("%s message %d", memoryNames[p.memory], p.number) }

// owner is written in every test message, so that anyone who comes across
// one knows where it is from.
const owner = "its-exerciser test"

// empty looks for an unused message of a memory type, from the last one down.
func (s *sign) empty(memory int64) *slot {
	object := map[int64]string{changeable: "dmsMaxChangeableMsg", volatile: "dmsMaxVolatileMsg"}[memory]
	most, _ := s.Number(object)
	from, to := most, max(1, most-49)
	if s.Opt.Slot > 0 {
		from, to = int64(s.Opt.Slot), int64(s.Opt.Slot)
	}
	for n := from; n >= to && n <= most && n > 0; n-- {
		if st, ok := s.Number(at("dmsMessageStatus", memory, n)); ok && st == 1 {
			return &slot{memory, n}
		}
	}
	return nil
}

// outcome is how an attempt to store a message ended.
type outcome struct {
	status    int64 // dmsMessageStatus at the end
	validate  int64 // dmsValidateMessageError
	syntax    int64 // dmsMultiSyntaxError
	position  int64
	other     string
	stuck     string // a step of the dialog that the sign refused
	row       row
	validated time.Duration
}

func (o outcome) valid() bool { return o.stuck == "" && o.status == msgValid }

var syntaxNames = map[int64]string{1: "other", 2: "none", 3: "unsupportedTag", 4: "unsupportedTagValue", 5: "textTooBig", 6: "fontNotDefined", 7: "characterNotDefined", 8: "fieldDeviceNotExist", 9: "fieldDeviceError", 10: "flashRegionError", 11: "tagConflict", 12: "tooManyPages", 13: "fontVersionID", 14: "graphicID", 15: "graphicNotDefined"}

func (o outcome) String() string {
	switch {
	case o.stuck != "":
		return o.stuck
	case o.status == msgValid:
		return "accepted"
	}
	text := fmt.Sprintf("refused, dmsValidateMessageError %d", o.validate)
	if o.validate == 5 {
		text = fmt.Sprintf("refused with %s (%d) at position %d", syntaxNames[o.syntax], o.syntax, o.position)
	}
	if o.other != "" {
		text += fmt.Sprintf(" (%q)", o.other)
	}
	return text
}

// define goes through the steps the standard sets for storing a message.
func (s *sign) define(p slot, multi string, priority, beacon int64) (o outcome) {
	status := at("dmsMessageStatus", p.memory, p.number)
	set := func(what string, vars ...snmp.Var) bool {
		e := s.Set(vars...)
		if !e.OK() {
			o.stuck = fmt.Sprintf("the sign refused %s (%s)", what, e.Outcome())
		}
		return e.OK()
	}
	if !set("modifyReq", s.Var(status, snmp.Int(6))) {
		return
	}
	if o.status, _ = s.Number(status); o.status != 2 {
		o.stuck = fmt.Sprintf("after modifyReq the status is %d, not modifying (2)", o.status)
		return
	}
	if !set("the text, owner and priority", s.Var(at("dmsMessageMultiString", p.memory, p.number), snmp.Text(multi)),
		s.Var(at("dmsMessageOwner", p.memory, p.number), snmp.Text(owner)), s.Var(at("dmsMessageRunTimePriority", p.memory, p.number), snmp.Int(priority))) {
		return
	}
	for _, flag := range []struct {
		name  string
		value int64
	}{{"dmsMessageBeacon", beacon}, {"dmsMessagePixelService", 0}} {
		if e := s.Set(s.Var(at(flag.name, p.memory, p.number), snmp.Int(flag.value))); !e.OK() && (e.Err != nil || e.Status != snmp.NoSuchName) {
			o.stuck = fmt.Sprintf("the sign refused %s %d (%s)", flag.name, flag.value, e.Outcome())
			return
		}
	}
	began := time.Now()
	if !set("validateReq", s.Var(status, snmp.Int(7))) {
		return
	}
	for {
		o.status, _ = s.Number(status)
		o.validated = time.Since(began)
		if o.status != 3 {
			break
		}
		if o.validated > 20*time.Second {
			o.stuck = "the sign was still validating after 20 seconds"
			return
		}
		s.wait(200 * time.Millisecond)
	}
	v := s.Values("dmsValidateMessageError", "dmsMultiSyntaxError", "dmsMultiSyntaxErrorPosition", "dmsMultiOtherErrorDescription")
	o.validate, o.syntax, o.position = v["dmsValidateMessageError"].Int, v["dmsMultiSyntaxError"].Int, v["dmsMultiSyntaxErrorPosition"].Int
	if o.syntax == 1 {
		o.other = string(v["dmsMultiOtherErrorDescription"].Bytes)
	}
	o.row = s.message(p.memory, p.number)
	return
}

func (s *sign) wait(d time.Duration) {
	select {
	case <-s.Ctx.Done():
	case <-time.After(d):
	}
}

const testText = "TEST"

// store checks everything about storing messages, in a place that was empty.
func (s *sign) store() {
	const key = "3.5.2.3.3.3"
	if !s.facts.is("vms") {
		return
	}
	slots := []*slot{s.empty(changeable), s.empty(volatile)}
	for _, p := range slots {
		if p != nil && s.usedSlot == nil {
			s.usedSlot = p
		}
	}
	if s.usedSlot == nil {
		s.Skip("3.4.1.2 "+strings.Join(storeKeys, " "), "There is no empty message to test with, and the exerciser does not write over messages. Clear one, or choose one with the slot setting")
		s.Warn("No empty message was found, so storing and showing messages was not tested.")
		return
	}
	for _, p := range slots {
		if p == nil {
			continue
		}
		s.Later(fmt.Sprintf("The test message (%s)", p), s.Var(at("dmsMessageStatus", p.memory, p.number), snmp.Int(8)))
		o := s.define(*p, testText, 7, 0)
		all := "3.4.1.2 " + key + " 3.6.6.1 3.6.6.3 3.6.6.4 3.6.6.7 3.6.6.2.16.1"
		if !o.valid() {
			s.Fail(all, "Storing %q in the empty %s failed: %s", testText, p, o)
			continue
		}
		m := o.row
		good := s.Check(string(m.multi) == testText, key+" 3.6.6.2.16.1", fmt.Sprintf("Stored %q in the empty %s and read it back", testText, p),
			fmt.Sprintf("Stored %q in the %s, and read back %s", testText, p, snmp.Octets(m.multi)))
		good = s.Check(string(m.owner) == owner, "3.6.6.3", "The owner was stored with the message", fmt.Sprintf("Stored the owner %q, and read back %s", owner, snmp.Octets(m.owner))) && good
		good = s.Check(m.priority == 7, "3.6.6.4", "The run-time priority was stored with the message", fmt.Sprintf("Stored run-time priority 7, and read back %d", m.priority)) && good
		good = s.Check(m.crc == m.wantCRC(), "3.5.2.3.3.4", "The CRC of a new message matches the one calculated here", fmt.Sprintf("The CRC of the new message is %04X, and its text and flags add up to %04X", m.crc, m.wantCRC())) && good
		good = s.Check(o.validate == 2, key, "After a good message dmsValidateMessageError is none", fmt.Sprintf("The message is valid, but dmsValidateMessageError is %d where none (2) belongs", o.validate)) && good
		if good {
			s.Pass("3.4.1.2 3.6.6.1", "Values written to the %s were stored", p)
		}
	}
	if s.Failed("3.6.6.1") {
		s.Skip(strings.Join(tagKeys(), " ")+" 3.6.6.2.16.2 3.6.6.5 3.6.6.6", "Storing a plain message failed, so this was not tried")
		s.usedSlot = nil
		return
	}
	p := *s.usedSlot
	// The message is valid now, so the sign has to refuse changes.
	status := at("dmsMessageStatus", p.memory, p.number)
	if e := s.Set(s.Var(at("dmsMessageRunTimePriority", p.memory, p.number), snmp.Int(9))); !e.OK() {
		s.Pass("3.6.6.7", "The sign refuses to change a valid message without modifyReq")
	} else if s.v1() {
		s.Skip("3.6.6.7", "The sign lets a valid message be changed without modifyReq")
	} else {
		s.Fail("3.6.6.7", "The sign let a valid message be changed without modifyReq")
	}
	if e := s.Set(s.Var(status, snmp.Int(4))); e.OK() {
		s.Fail("3.6.6.7", "The sign accepted the status valid (4), which only the sign itself may set")
	} else if e.Err == nil && e.Status != snmp.BadValue && !s.v1() {
		s.Fail("3.6.6.7", "Asking for the status valid (4) got %s, where the standard says badValue", e.Outcome())
	} else {
		s.Pass("3.6.6.7", "Message status goes from modifying to valid as it should, and a status that only the sign may set is refused")
	}
	if now := s.message(p.memory, p.number); now.hasBeacon {
		if o := s.define(p, testText, 7, 1); !o.valid() {
			s.Fail("3.6.6.5", "Storing a message with beacons on failed: %s", o)
		} else {
			s.Check(o.row.beacon == 1 && o.row.crc == o.row.wantCRC(), "3.6.6.5", "A message can be stored with beacons on, and the CRC covers that",
				fmt.Sprintf("Stored a message with beacons on; the flag reads %d and the CRC %04X instead of %04X", o.row.beacon, o.row.crc, o.row.wantCRC()))
		}
		if now.hasService {
			s.Pass("3.6.6.6", "The pixel service flag is stored with the message")
		}
	}
	if e := s.Set(s.Var("dmsSignType", s.mustSeen("dmsSignType"))); e.OK() {
		s.Fail("3.4.1.2", "The sign accepted a write to dmsSignType, which is read-only")
	} else if e.Err == nil {
		s.Pass("3.4.1.2", "A write to a read-only object is refused (%s)", e.Outcome())
	}
	s.refusals(p)
	s.tagTests(p)
}

func (s *sign) mustSeen(name string) snmp.Value {
	v, ok := s.Seen(name)
	if !ok {
		return snmp.Int(1)
	}
	return v
}

// refusals stores messages that a sign must not accept.
func (s *sign) refusals(p slot) {
	refuse := func(key, what, multi string, position int, codes ...int64) {
		if most, ok := s.Number(oIfHas(s, "dmsMaxMultiStringLength")); ok && int64(len(multi)) > most {
			s.Skip(key, "A message with %s would be longer than the sign accepts, so this was not tried", what)
			return
		}
		o := s.define(p, multi, 7, 0)
		switch {
		case o.valid():
			s.Fail(key, "The sign accepted a message with %s", what)
		case o.stuck != "":
			s.Skip(key, "A message with %s got this far: %s", what, o.stuck)
		case o.status != 5:
			s.Fail(key, "After a message with %s the status is %d, where error (5) belongs", what, o.status)
		case o.validate != 5:
			s.Fail(key, "The sign refused a message with %s, but dmsValidateMessageError is %d where syntaxMULTI (5) belongs", what, o.validate)
		case !oneOf(o.syntax, codes...):
			s.Fail(key, "The sign refused a message with %s, but gives the reason %s (%d) where %s (%d) belongs", what, syntaxNames[o.syntax], o.syntax, syntaxNames[codes[0]], codes[0])
		case position >= 0 && (o.position < int64(position) || o.position > int64(len(multi))):
			s.Fail(key, "The sign refused a message with %s, but puts the error at position %d; it is at %d", what, o.position, position)
		default:
			s.Pass(key, "A message with %s is refused with the reason %s", what, syntaxNames[o.syntax])
		}
	}
	refuse("3.5.2.3.3.3", "a tag that does not exist", "TEST [zz9]", 5, 3)
	width, _ := s.Number("vmsSignWidthPixels")
	refuse("3.6.6.2.16.2", "a line that is too long for the face", strings.Repeat("W", int(min(max(width, 60), 1400))+1), -1, 5)
	numbers := map[int64]bool{}
	for _, f := range s.Column("fontNumber", 0) {
		numbers[f.Value.Int] = true
	}
	for n := int64(255); n > 0 && len(numbers) > 0; n-- {
		if !numbers[n] {
			refuse("3.5.2.3.3.3", fmt.Sprintf("a font that does not exist (%d)", n), fmt.Sprintf("[fo%d]TEST", n), 0, 6, 3, 4)
			break
		}
	}
	if pages, ok := s.Number(oIfHas(s, "dmsMaxNumberPages")); ok && pages < 255 && s.declared(11) != no {
		refuse("3.5.2.3.3.3", fmt.Sprintf("%d pages where the sign takes %d", pages+1, pages), "A"+strings.Repeat("[np]A", int(pages)), -1, 12)
	}
}

func oneOf(n int64, all ...int64) bool {
	for _, x := range all {
		if n == x {
			return true
		}
	}
	return false
}

type answer int

const (
	unknown answer = iota
	yes
	no
)

// declared tells whether dmsSupportedMultiTags lists a tag. The standard does
// not say plainly which octet holds bit 0, so the answer only counts when both
// ways of reading agree.
func (s *sign) declared(bit int) answer {
	if !s.hasTags || bit < 0 {
		return unknown
	}
	one := s.tags>>bit&1 == 1
	other := s.tags>>((3-bit/8)*8+bit%8)&1 == 1
	if one != other {
		return unknown
	}
	if one {
		return yes
	}
	return no
}

// tag is one use of a MULTI tag, and the requirements it shows.
type tag struct {
	keys  string
	bit   int // in dmsSupportedMultiTags, -1 when it has none
	since int // first version of the standard with this form
	what  string
	multi string // %-verbs are filled in by fill
}

// FONT, FONT2, FORE, BACK, WIDTH and HEIGHT stand for values of the sign.
var tags = []tag{
	{"3.6.6.2.1", 11, 1, "two pages", "A[np]B"},
	{"3.6.6.2.3", 10, 1, "two lines", "A[nl]B"},
	{"3.6.6.2.3", 10, 1, "two lines with the space between them given", "A[nl1]B"},
	{"3.6.6.2.2.1 3.6.12.1", 7, 1, "text at the top", "[jp2]A"},
	{"3.6.6.2.2.1 3.6.12.2", 7, 1, "text in the middle", "[jp3]A"},
	{"3.6.6.2.2.1 3.6.12.3", 7, 1, "text at the bottom", "[jp4]A"},
	{"3.6.6.2.2.2", 7, 2, "each page justified in its own way", "[jp2]A[np][jp4]B"},
	{"3.6.6.2.4.1 3.6.13.1", 6, 1, "text on the left", "[jl2]A"},
	{"3.6.6.2.4.1 3.6.13.2", 6, 1, "text in the center", "[jl3]A"},
	{"3.6.6.2.4.1 3.6.13.3", 6, 1, "text on the right", "[jl4]A"},
	{"3.6.13.4", 6, 1, "text spread over the full line", "[jl5]A B"},
	{"3.6.6.2.4.2", 6, 2, "lines justified in another way on each page", "[jl2]A[np][jl4]B"},
	{"3.6.6.2.4.3", 6, 1, "each line justified in its own way", "[jl2]A[nl][jl4]B"},
	{"3.6.6.2.5.1", 1, 1, "a text color", "[cfFORE]A"},
	{"3.6.6.2.5.2", 29, 2, "colors on each page", "[pbBACK][cfFORE]A[np][pbBACK][cfFORE]B"},
	{"3.6.6.2.5.3", 1, 2, "a color for each character", "[cfFORE]A[cfFORE]B"},
	{"3.6.6.2.5.4", 28, 2, "a color rectangle", "[cr1,1,WIDTH,HEIGHT,BACK]A"},
	{"3.6.6.2.6.1", 3, 1, "a font", "[foFONT]A"},
	{"3.6.6.2.6.2", 3, 2, "a font on each page", "[foFONT]A[np][foFONT2]B"},
	{"3.6.6.2.6.3", 3, 2, "a font for each character", "[foFONT]A[foFONT2]B"},
	{"3.6.6.2.7", 9, 1, "text moving round to the left", "[mvclWIDTH,1,1,TEST]"},
	{"3.6.6.2.7", 9, 1, "text moving round to the right", "[mvcrWIDTH,1,1,TEST]"},
	{"3.6.6.2.7", 9, 1, "text moving once to the left", "[mvllWIDTH,1,1,TEST]"},
	{"3.6.6.2.7", 9, 1, "text moving once to the right", "[mvlrWIDTH,1,1,TEST]"},
	{"3.6.6.2.8", 13, 1, "space between characters", "[sc2]AB[/sc]C"},
	{"3.6.6.2.9", 12, 1, "page times", "[pt20o5]A"},
	{"3.6.6.2.10.1", 2, 1, "one flashing character", "A[fl]B[/fl]C"},
	{"3.6.6.2.10.2", 2, 2, "one flashing line", "[fl]A[/fl][nl]B"},
	{"3.6.6.2.10.3", 2, 2, "one flashing page", "[fl]A[/fl][np]B"},
	{"3.6.6.2.11", 2, 1, "flashing times, on first", "[flt5o5]A[/fl]"},
	{"3.6.6.2.11", 2, 1, "flashing times, off first", "[flo5t5]A[/fl]"},
	{"3.6.6.2.12", 5, 1, "a character by its number", "[hc41]"},
	{"3.6.6.2.13.1", 14, 1, "the time, 12 hours", "[f1,1]"},
	{"3.6.6.2.13.1", 15, 1, "the time, 24 hours", "[f2,1]"},
	{"3.6.6.2.13.2", 25, 2, "the time with AM or PM", "[f12,1]"},
	{"3.6.6.2.13.3", 26, 2, "the time with am or pm", "[f13,1]"},
	{"3.6.6.2.13.4", 16, 1, "the temperature in Celsius", "[f3,1]"},
	{"3.6.6.2.13.4", 17, 1, "the temperature in Fahrenheit", "[f4,1]"},
	{"3.6.6.2.13.5", 18, 1, "the speed in km/h", "[f5,1]"},
	{"3.6.6.2.13.5", 19, 1, "the speed in mph", "[f6,1]"},
	{"3.6.6.2.13.6", 20, 1, "the day of the week", "[f7,1]"},
	{"3.6.6.2.13.7", 21, 1, "the day of the month", "[f8,1]"},
	{"3.6.6.2.13.8", 22, 1, "the month", "[f9,1]"},
	{"3.6.6.2.13.9", 23, 1, "the year in 2 digits", "[f10,1]"},
	{"3.6.6.2.13.9", 24, 1, "the year in 4 digits", "[f11,1]"},
	{"3.6.6.2.13.10", -1, 2, "a field of the user", "[f50,1]"},
	{"3.6.6.2.15", 27, 2, "text in a rectangle", "[tr1,1,WIDTH,HEIGHT]A"},
}

func tagKeys() []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range tags {
		for _, k := range strings.Fields(t.keys) {
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	return append(out, "3.6.6.2.17", "3.6.6.2.14")
}

var storeKeys = append(tagKeys(), "3.5.2.3.3.3", "3.6.6.1", "3.6.6.3", "3.6.6.4", "3.6.6.5", "3.6.6.6", "3.6.6.7", "3.6.6.2.16.1", "3.6.6.2.16.2")

// color writes a default color the way a tag wants it, so that the sign is
// sure to have it.
func (s *sign) color(which string) string {
	if v, ok := s.Values("default" + which + "RGB")["default"+which+"RGB"]; ok && len(v.Bytes) > 0 {
		parts := make([]string, len(v.Bytes))
		for i, b := range v.Bytes {
			parts[i] = fmt.Sprint(b)
		}
		return strings.Join(parts, ",")
	}
	n, _ := s.Number("default" + which + "Color")
	return fmt.Sprint(n)
}

// tagTests stores one message for every use of a tag.
func (s *sign) tagTests(p slot) {
	width, _ := s.Number("vmsSignWidthPixels")
	height, _ := s.Number("vmsSignHeightPixels")
	first, ok := s.Number("defaultFont")
	var second int64
	for _, f := range s.Column("fontNumber", 0) {
		n := f.Value.Int
		if n == 0 || n == first || s.fontUnusable(f.Index.String()) {
			continue
		}
		if second = n; !ok {
			first = n
		}
		break
	}
	if second == 0 {
		second = first
	}
	fill := strings.NewReplacer("FONT2", fmt.Sprint(second), "FONT", fmt.Sprint(first), "FORE", s.color("Foreground"), "BACK", s.color("Background"),
		"WIDTH", fmt.Sprint(width), "HEIGHT", fmt.Sprint(height))
	for _, t := range tags {
		if t.since > s.facts.version {
			continue
		}
		multi := fill.Replace(t.multi)
		s.tagTest(p, t, multi)
	}
	s.Skip("3.6.6.2.17", "What the manufacturer's own tags are is in the manufacturer's documents")
	if s.v1() {
		return
	}
	// A font can be named together with its version number, and the sign has
	// to refuse a number that is wrong.
	for _, f := range s.Column("fontNumber", 0) {
		if f.Value.Int != first || first == 0 {
			continue
		}
		version, ok := s.Number("fontVersionID." + f.Index.String())
		if !ok || s.declared(3) == no {
			break
		}
		s.identity(p, "3.6.6.2.6.1", "a font", fmt.Sprintf("[fo%d,%%04X]A", first), version, 13)
	}
}

func (s *sign) fontUnusable(index string) bool {
	if !s.Has("fontStatus") {
		return false
	}
	st, ok := s.Number("fontStatus." + index)
	return !ok || !oneOf(st, stReady, stInUse, stPermanent, stUnmanaged)
}

// identity stores a message that names a font or graphic with the right code,
// and then with a wrong one.
func (s *sign) identity(p slot, key, what, multi string, code, reason int64) {
	if o := s.define(p, fmt.Sprintf(multi, code), 7, 0); o.valid() {
		s.Pass(key, "%s can be named together with its code", sentence(what))
	} else {
		s.Fail(key, "%s named together with its own code %04X is %s", sentence(what), code, o)
		return
	}
	switch o := s.define(p, fmt.Sprintf(multi, code^0x5555), 7, 0); {
	case o.valid():
		s.Fail(key, "The sign accepted %s named with a wrong code", what)
	case o.syntax != reason:
		s.Fail(key, "The sign refused %s named with a wrong code, but with the reason %s (%d) where %s (%d) belongs", what, syntaxNames[o.syntax], o.syntax, syntaxNames[reason], reason)
	default:
		s.Pass(key, "%s named with a wrong code is refused", sentence(what))
	}
}

func (s *sign) tagTest(p slot, t tag, multi string) {
	o := s.define(p, multi, 7, 0)
	declared := s.declared(t.bit)
	switch {
	case o.valid():
		if string(o.row.multi) != multi {
			s.Fail(t.keys, "Stored %s, and read back %s", multi, snmp.Octets(o.row.multi))
			return
		}
		s.Pass(t.keys, "The sign accepts %s: %s", t.what, multi)
		if declared == no {
			s.Fail("3.5.1.2.3.4", "The sign accepts %s, and dmsSupportedMultiTags does not list that tag", multi)
		}
	case o.stuck != "":
		s.Fail(t.keys, "Storing %s (%s) went wrong: %s", t.what, multi, o.stuck)
	case o.syntax == 5 || o.syntax == 12 || o.syntax == 7:
		s.Skip(t.keys, "%s does not fit on this sign (%s): %s", sentence(t.what), syntaxNames[o.syntax], multi)
	case o.syntax == 8:
		s.Reject(t.keys, "%s needs a device this sign does not have: %s", sentence(t.what), multi)
	case declared == yes && o.syntax == 3:
		s.Fail(t.keys+" 3.5.1.2.3.4", "dmsSupportedMultiTags lists the tag, but %s (%s) is %s", t.what, multi, o)
	default:
		s.Reject(t.keys, "%s is %s: %s", sentence(t.what), o, multi)
	}
}

// release gives the test message's place back.
func (s *sign) release() {
	p := s.usedSlot
	if p == nil {
		return
	}
	st, _ := s.Number(at("dmsMessageStatus", p.memory, p.number))
	s.Check(st == 1, "3.5.2.3.3.3", "A message can be deleted, after which its place is empty again",
		fmt.Sprintf("After notUsedReq the test message has status %d, where notUsed (1) belongs", st))
}

// change writes a new value, reads it back, and puts the old one back.
func (s *sign) change(keys, name string, next func(old snmp.Value) snmp.Value) {
	old, ok := s.Values(name)[name]
	if !ok {
		return
	}
	value := next(old)
	how := "Changed"
	if value.Equal(old) {
		how = "Wrote the same value to"
	}
	o := s.MIB.Object(strings.SplitN(name, ".", 2)[0])
	s.Later(name, s.Var(name, old))
	if e := s.Set(s.Var(name, value)); !e.OK() {
		s.Drop()
		s.Reject(keys, "The sign does not let %s be set to %s (%s)", name, o.Show(value), e.Outcome())
		return
	}
	now, _ := s.Values(name)[name]
	if now.Equal(value) {
		s.Pass(keys, "%s %s (%s to %s), read it back, and put the old value back", how, name, o.Show(old), o.Show(value))
	} else {
		s.Fail(keys, "Set %s to %s without an error, but it reads %s", name, o.Show(value), o.Show(now))
	}
	s.Set(s.Var(name, old))
	if back, _ := s.Values(name)[name]; back.Equal(old) {
		s.Drop()
	}
}

func same(v snmp.Value) snmp.Value { return v }

func up(most int64) func(snmp.Value) snmp.Value {
	return func(v snmp.Value) snmp.Value {
		if v.Int < most {
			return snmp.Int(v.Int + 1)
		}
		return snmp.Int(v.Int - 1)
	}
}

func either(a, b int64) func(snmp.Value) snmp.Value {
	return func(v snmp.Value) snmp.Value {
		if v.Int == a {
			return snmp.Int(b)
		}
		return snmp.Int(a)
	}
}

// settings changes settings that do not alter what the sign shows, each for
// a moment.
func (s *sign) settings() {
	const base = "3.5.2.3.2."
	if s.facts.is("vms") {
		if s.v1() {
			s.change(base+"2", "defaultBackgroundColor", same)
			s.change(base+"2", "defaultForegroundColor", same)
		} else {
			s.change(base+"2", "defaultBackgroundRGB", same)
			s.change(base+"2", "defaultForegroundRGB", same)
		}
		s.change(base+"3", "defaultFlashOn", up(20))
		s.change(base+"3", "defaultFlashOff", up(20))
		s.change(base+"4", "defaultFont", func(old snmp.Value) snmp.Value {
			for _, f := range s.Column("fontNumber", 0) {
				if n := f.Value.Int; n > 0 && n != old.Int && !s.fontUnusable(f.Index.String()) {
					return snmp.Int(n)
				}
			}
			return old
		})
		s.change(base+"5", "defaultJustificationLine", either(3, 2))
		s.change(base+"6", "defaultJustificationPage", either(2, 3))
		s.change(base+"7", "defaultPageOnTime", up(100))
		s.change(base+"7", "defaultPageOffTime", up(100))
		s.change(base+"8", "defaultCharacterSet", same)
	}
	s.change("3.5.1.6", "dmsCurrentSpeedLimit", same) // it may be on the face
	s.change("3.5.1.7", "lowFuelThreshold", up(90))
	s.change("3.5.2.6", "vmsPixelServiceDuration", up(100))
	s.change("3.5.2.6", "vmsPixelServiceFrequency", up(1440))
	s.change("3.5.2.6", "vmsPixelServiceTime", up(1440))
	const event = "3.5.2.3.5.1."
	minutes := func(v snmp.Value) snmp.Value { return snmp.Int(max(v.Int, 59) + 1) }
	s.change(event+"1 "+event+"2", "dmsShortPowerLossTime", up(65535))
	s.change(event+"5", "dmsTimeCommLoss", minutes)
	if p := s.usedSlot; p != nil {
		if o := s.define(*p, testText, 7, 0); o.valid() {
			code := func(snmp.Value) snmp.Value { return snmp.Octets(o.row.id()) }
			for i, name := range []string{"dmsShortPowerRecoveryMessage", "dmsLongPowerRecoveryMessage", "dmsPowerLossMessage", "dmsResetMessage", "dmsCommunicationsLossMessage", "dmsEndDurationMessage"} {
				s.change(fmt.Sprintf("%s%d", event, i+1), name, code)
			}
		}
	} else {
		s.Skip(event+"3 "+event+"4 "+event+"6", "There was no test message to point at")
	}
	switch mode, _ := s.Number("dmsControlMode"); mode {
	case 4:
		s.controlMode()
	case 2:
		s.Skip("3.5.2.1 3.6.4.1", "The sign is switched to local control, which the exerciser leaves alone")
	default:
		s.Skip("3.5.2.1 3.6.4.1", "The control mode is %d, which the exerciser leaves alone", mode)
	}
}

// controlMode asks for central control of a sign that is under it already.
// Any other mode is left alone, since a sign that wrongly took it could stop
// listening to the center.
func (s *sign) controlMode() {
	const keys = "3.5.2.1 3.6.4.1"
	e := s.Set(s.Var("dmsControlMode", snmp.Int(4)))
	switch {
	case s.v1() && e.OK():
		s.Pass(keys, "The sign is under central control, and takes a request for it")
	case s.v1():
		s.Skip(keys, "The sign is under central control and refuses a request for the same (%s). Version 1 does not say whether it may", e.Outcome())
	case e.Err == nil && e.Status == snmp.BadValue:
		s.Pass(keys, "The sign is under central control, and refuses a request to change dmsControlMode with badValue, as section 4.3.3.1 asks")
	default:
		s.Fail(keys, "Under central control every request to change dmsControlMode has to be refused with badValue (section 4.3.3.1), and this one got %s", e.Outcome())
	}
}

// setClock writes the time the sign has, so that nothing changes.
func (s *sign) setClock() {
	const key = "H.2.2.1"
	was, ok := s.Number("globalTime")
	if !ok {
		return
	}
	e := s.Set(s.Var("globalTime", snmp.Counter(was)))
	if !e.OK() {
		s.Fail(key, "Setting the clock to the time it already has got %s", e.Outcome())
		return
	}
	now, _ := s.Number("globalTime")
	s.Check(now >= was && now <= was+3, key, "The clock can be set (to the time it already had)", fmt.Sprintf("The clock was set to %d, and reads %d right after", was, now))
	s.change("H.2.2.2", oIfHas(s, "controllerStandardTimeZone"), same)
}

// scheduleTest stores a schedule for a month half a year away in rows that
// are not in use, and empties them again.
func (s *sign) scheduleTest() {
	const key = "3.5.2.3.4.2"
	if !s.facts.is("@schedule") {
		return
	}
	if s.usedSlot == nil {
		s.Skip(key, "There was no test message to schedule")
		return
	}
	o := s.define(*s.usedSlot, testText, 7, 0)
	entry, plan, action := s.freeSchedule()
	if entry == 0 || plan == 0 || action == 0 || !o.valid() {
		s.Skip(key, "The sign has no unused schedule entry, day plan and action together, and the exerciser does not write over a schedule")
		return
	}
	month := (int(time.Now().Month())+5)%12 + 1
	n := func(format string, a ...any) string { return fmt.Sprintf(format, a...) }
	groups := [][]snmp.Var{
		{s.Var(n("dmsActionMsgCode.%d", action), snmp.Octets(o.row.id()))},
		{s.Var(n("dayPlanHour.%d.1", plan), snmp.Int(3)), s.Var(n("dayPlanMinute.%d.1", plan), snmp.Int(17)),
			s.Var(n("dayPlanActionNumberOID.%d.1", plan), snmp.Identifier(s.OID(n("dmsActionIndex.%d", action))))},
		{s.Var(n("timeBaseScheduleMonth.%d", entry), snmp.Int(1<<month)), s.Var(n("timeBaseScheduleDay.%d", entry), snmp.Int(0xFE)),
			s.Var(n("timeBaseScheduleDate.%d", entry), snmp.Int(1<<15)), s.Var(n("timeBaseScheduleDayPlan.%d", entry), snmp.Int(plan))},
	}
	for _, g := range groups {
		names := make([]string, len(g))
		for i, v := range g {
			names[i] = s.MIB.Name(v.OID)
		}
		old := s.Get(names...)
		if !old.OK() {
			s.Fail(key, "%s cannot be read together: %s", list(names), old.Outcome())
			return
		}
		s.Later(list(names), old.Received...)
		if e := s.Set(g...); !e.OK() {
			s.Fail(key, "Writing %s got %s", list(names), e.Outcome())
			return
		}
		now := s.Get(names...)
		for i := range g {
			if !now.OK() || !now.Received[i].Value.Equal(g[i].Value) {
				s.Fail(key, "Wrote %s to %s, and read back something else", g[i].Value, names[i])
				return
			}
		}
	}
	s.Pass(key, "Stored a schedule (entry %d, day plan %d, action %d) for a month half a year away, read it back, and removed it", entry, plan, action)
	s.Undo(3)
}

func (s *sign) freeSchedule() (entry, plan, action int64) {
	most, _ := s.Number("maxTimeBaseScheduleEntries")
	for n := most; n > max(0, most-20) && entry == 0; n-- {
		names := []string{fmt.Sprintf("timeBaseScheduleMonth.%d", n), fmt.Sprintf("timeBaseScheduleDay.%d", n), fmt.Sprintf("timeBaseScheduleDate.%d", n)}
		if e := s.Get(names...); e.OK() && e.Received[0].Value.Int == 0 && e.Received[1].Value.Int == 0 && e.Received[2].Value.Int == 0 {
			entry = n
		}
	}
	used := map[string]bool{}
	for _, x := range s.Column("timeBaseScheduleDayPlan", 0) {
		used[fmt.Sprint(x.Value.Int)] = true
	}
	usedAction := map[string]bool{}
	for _, x := range s.Column("dayPlanActionNumberOID", 0) {
		if len(x.Value.OID) > 2 && x.Value.OID.Compare(snmp.OID{0, 0}) != 0 {
			used[fmt.Sprint(x.Index[0])] = true
			usedAction[x.Value.OID.String()] = true
		}
	}
	plans, _ := s.Number("maxDayPlans")
	for n := plans; n > 0 && plan == 0; n-- {
		if !used[fmt.Sprint(n)] {
			plan = n
		}
	}
	actions, _ := s.Number("numActionTableEntries")
	for n := actions; n > 0 && action == 0; n-- {
		name := fmt.Sprintf("dmsActionMsgCode.%d", n)
		if v, ok := s.Values(name)[name]; ok && len(bytes.Trim(v.Bytes, "\x00")) == 0 && !usedAction[s.OID(fmt.Sprintf("dmsActionIndex.%d", n)).String()] && !usedAction[s.OID(name).String()] {
			action = n
		}
	}
	return
}

// uploads stores a font and a graphic in places that are empty, tries them in
// a message, and deletes them.
func (s *sign) uploads() {
	if s.v1() {
		return
	}
	if s.facts.is("@fonts") {
		s.fontUpload()
	}
	if s.facts.is("@graphics") {
		s.graphicUpload()
	}
}

// freeRow finds a row whose status is notUsed, and a number no other row has.
func (s *sign) freeRow(statusName, numberName string) (index string, number int64) {
	used := map[int64]bool{0: true}
	for _, x := range s.Column(numberName, 0) {
		used[x.Value.Int] = true
	}
	for number = 255; used[number] && number > 0; number-- {
	}
	for _, x := range s.Column(statusName, 0) {
		if n, ok := s.Number(statusName + "." + x.Index.String()); ok && n == stNotUsed {
			index = x.Index.String()
		}
	}
	return
}

func (s *sign) settle(name string) int64 {
	for range 100 {
		if st, _ := s.Number(name); st != stCalculating {
			return st
		}
		s.wait(200 * time.Millisecond)
	}
	return stCalculating
}

func (s *sign) fontUpload() {
	const set, del, id = "3.5.1.3.5", "3.5.1.3.6", "3.5.1.3.7"
	index, number := s.freeRow("fontStatus", "fontNumber")
	if index == "" {
		s.Skip(set+" "+del, "There is no empty place for a font, and the exerciser does not replace one")
		return
	}
	f := font{number: number, height: 7, charSpacing: 1, lineSpacing: 3, characters: []character{
		{'A', 5, []byte{0x74, 0x63, 0x1F, 0xC6, 0x20}}, {'B', 5, []byte{0xF4, 0x63, 0xE8, 0xC7, 0xC0}},
	}}
	status := "fontStatus." + index
	s.Later("The test font in row "+index, s.Var(status, snmp.Int(stNotUsedReq)))
	write := func(what string, vars ...snmp.Var) bool {
		e := s.Set(vars...)
		if !e.OK() {
			s.Reject(set, "The sign refused %s (%s)", what, e.Outcome())
		}
		return e.OK()
	}
	if !write("to open an empty font for changes", s.Var(status, snmp.Int(stModifyReq))) {
		s.Skip(del, "No font could be stored to delete")
		return
	}
	ok := write("a font height", s.Var("fontHeight."+index, snmp.Int(f.height))) &&
		write("the font settings", s.Var("fontNumber."+index, snmp.Int(f.number)), s.Var("fontName."+index, snmp.Text(owner)),
			s.Var("fontCharSpacing."+index, snmp.Int(f.charSpacing)), s.Var("fontLineSpacing."+index, snmp.Int(f.lineSpacing)))
	for _, c := range f.characters {
		ok = ok && write("a character", s.Var(fmt.Sprintf("characterWidth.%s.%d", index, c.number), snmp.Int(c.width)),
			s.Var(fmt.Sprintf("characterBitmap.%s.%d", index, c.number), snmp.Octets(c.bitmap)))
	}
	if ok = ok && write("to finish the font", s.Var(status, snmp.Int(stReadyReq))); ok {
		st := s.settle(status)
		version, _ := s.Number("fontVersionID." + index)
		if s.Check(st == stReady, set, fmt.Sprintf("Stored a font with 2 characters as number %d in the empty row %s", number, index), fmt.Sprintf("After storing a font its status is %d, where readyForUse (4) belongs", st)) {
			s.Check(version == int64(f.version()), id, "The version number of a font stored by the test matches the one calculated here",
				fmt.Sprintf("The font stored by the test gives version %04X, and it adds up to %04X", version, f.version()))
			got := s.characters(s.OID("fontStatus." + index)[len(s.MIB.Object("fontStatus").OID):])
			if !s.Walked() {
				s.Check(len(got) >= 2, set, "The characters can be read back", "The characters cannot be read back")
			}
			if p := s.usedSlot; p != nil {
				o := s.define(*p, fmt.Sprintf("[fo%d]AB", number), 7, 0)
				s.Check(o.valid(), set, "A message can use the new font", fmt.Sprintf("A message that uses the new font is %s", o))
				s.define(*p, testText, 7, 0)
			}
		}
	}
	e := s.Set(s.Var(status, snmp.Int(stNotUsedReq)))
	st, _ := s.Number(status)
	if s.Check(e.OK() && st == stNotUsed, del, "The test font was deleted, and its row is empty again", fmt.Sprintf("Deleting the test font got %s, and the status is %d where notUsed (1) belongs", e.Outcome(), st)) {
		s.Drop()
	}
}

func (s *sign) graphicUpload() {
	const set, del, id, use = "3.5.1.4.5", "3.5.1.4.6", "3.5.1.4.7", "3.6.6.2.14"
	index, number := s.freeRow("dmsGraphicStatus", "dmsGraphicNumber")
	if index == "" {
		s.Skip(set+" "+del, "There is no empty place for a graphic, and the exerciser does not replace one")
		s.Skip(use, "There was no place to store a graphic to show")
		return
	}
	kind, ok := s.Number("dmsColorScheme")
	if !ok {
		kind = 1
	}
	g := graphic{number: number, height: 8, width: 8, kind: kind, color: []byte{0}}
	if kind == 4 {
		g.color = []byte{0, 0, 0}
	}
	for i := int64(0); i < g.size(); i++ {
		g.bitmap = append(g.bitmap, map[bool]byte{true: 1, false: 0}[i%3 == 0])
	}
	if kind == 1 {
		g.bitmap = []byte{0xFF, 0x81, 0xBD, 0xA5, 0xA5, 0xBD, 0x81, 0xFF}
	}
	status := "dmsGraphicStatus." + index
	s.Later("The test graphic in row "+index, s.Var(status, snmp.Int(stNotUsedReq)))
	write := func(what string, vars ...snmp.Var) bool {
		e := s.Set(vars...)
		if !e.OK() {
			s.Reject(set, "The sign refused %s (%s)", what, e.Outcome())
		}
		return e.OK()
	}
	if !write("to open an empty graphic for changes", s.Var(status, snmp.Int(stModifyReq))) {
		s.Skip(del+" "+use, "No graphic could be stored")
		return
	}
	v := func(name string, x snmp.Value) snmp.Var { return s.Var(name+"."+index, x) }
	block, _ := s.Number("dmsGraphicBlockSize")
	body := g.bitmap
	if pad := block - int64(len(body)); pad > 0 {
		body = append(bytes.Clone(body), make([]byte, pad)...)
	}
	ok = write("the settings of a graphic", v("dmsGraphicNumber", snmp.Int(g.number)), v("dmsGraphicName", snmp.Text(owner)), v("dmsGraphicHeight", snmp.Int(g.height)),
		v("dmsGraphicWidth", snmp.Int(g.width)), v("dmsGraphicType", snmp.Int(g.kind)), v("dmsGraphicTransparentEnabled", snmp.Int(0)), v("dmsGraphicTransparentColor", snmp.Octets(g.color)))
	for n := int64(1); ok && block > 0 && (n-1)*block < int64(len(body)); n++ {
		ok = write("the picture", s.Var(fmt.Sprintf("dmsGraphicBlockBitmap.%s.%d", index, n), snmp.Octets(body[(n-1)*block:min(n*block, int64(len(body)))])))
	}
	if ok = ok && write("to finish the graphic", s.Var(status, snmp.Int(stReadyReq))); ok {
		st := s.settle(status)
		code, _ := s.Number("dmsGraphicID." + index)
		if s.Check(st == stReady, set, fmt.Sprintf("Stored an 8 by 8 graphic as number %d in the empty row %s", number, index), fmt.Sprintf("After storing a graphic its status is %d, where readyForUse (4) belongs", st)) {
			s.Check(code == int64(g.id()), id, "The code of a graphic stored by the test matches the one calculated here", fmt.Sprintf("The graphic stored by the test gives the code %04X, and it adds up to %04X", code, g.id()))
			if p := s.usedSlot; p != nil {
				s.tagTest(*p, tag{use, 4, 2, "a graphic", ""}, fmt.Sprintf("[g%d]", number))
				s.tagTest(*p, tag{use + " 3.6.6.2.15", 4, 2, "a graphic at a given place", ""}, fmt.Sprintf("[g%d,1,1]", number))
				if len(s.Findings(use)) > 0 && s.Findings(use)[0].Verdict == exercise.Pass {
					s.identity(*p, use, "a graphic", fmt.Sprintf("[g%d,1,1,%%04X]", number), code, 14)
				}
				s.define(*p, testText, 7, 0)
			} else {
				s.Skip(use, "There was no test message to put a graphic in")
			}
		}
	}
	e := s.Set(s.Var(status, snmp.Int(stNotUsedReq)))
	st, _ := s.Number(status)
	if s.Check(e.OK() && st == stNotUsed, del, "The test graphic was deleted, and its row is empty again", fmt.Sprintf("Deleting the test graphic got %s, and the status is %d where notUsed (1) belongs", e.Outcome(), st)) {
		s.Drop()
	}
}
