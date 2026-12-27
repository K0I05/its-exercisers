package dms

import (
	"encoding/binary"
	"fmt"
	"net"
	"time"

	"github.com/K0I05/its-exercisers/internal/exercise"
	"github.com/K0I05/its-exercisers/internal/snmp"
)

const messageError = 1 << 7 // in shortErrorStatus

// shown is what the sign says about its face.
type shown struct {
	source, requester []byte
	mode, left        int64
	text              row
}

func (s *sign) face() shown {
	v := s.Values("dmsMsgTableSource", "dmsMsgRequesterID", "dmsMsgSourceMode", "dmsMessageTimeRemaining")
	return shown{v["dmsMsgTableSource"].Bytes, v["dmsMsgRequesterID"].Bytes, v["dmsMsgSourceMode"].Int, v["dmsMessageTimeRemaining"].Int, s.message(currentBuffer, 1)}
}

func (s *sign) activate(minutes, priority int64, id []byte) (*snmp.Exchange, []byte) {
	code := activation(minutes, priority, id, s.me)
	return s.Set(s.Var("dmsActivateMessage", snmp.Octets(code))), code
}

// appears waits until the sign has put a message on its face.
func (s *sign) appears(id []byte, most time.Duration) (state int64, ok bool) {
	for began := time.Now(); ; s.wait(300 * time.Millisecond) {
		v := s.Values("dmsActivateMessageState", "dmsMsgTableSource")
		state = v["dmsActivateMessageState"].Int
		if state != 4 && string(v["dmsMsgTableSource"].Bytes) == string(id) {
			return state, true
		}
		if state == 3 || time.Since(began) > most {
			return state, false
		}
	}
}

// display shows test messages and puts the message back that was there.
func (s *sign) display() {
	const show, reasons = "3.5.2.3.1", "3.5.3.1.4.5"
	all := show + " " + reasons + " 3.4.1.2 3.5.2.3.6 3.6.5.1.1 3.6.5.1.2 3.6.5.1.3 3.6.5.2 3.6.5.3 3.6.5.4"
	if mode, _ := s.Number("dmsControlMode"); mode != 4 && mode != 5 {
		s.Skip(all, "The sign is not under central control (dmsControlMode is %d), so it would refuse, and someone may be working on it", mode)
		s.Warn("The tests that show messages did not run, because the sign is not under central control.")
		return
	}
	before := s.face()
	s.putBack(before)
	if s.facts.version >= 2 {
		s.blankTest()
	}
	if s.usedSlot == nil {
		s.Skip(all, "There was no test message to show")
		return
	}
	p := *s.usedSlot
	const stored, minutes = 10, 5
	o := s.define(p, testText, stored, 0)
	if !o.valid() {
		s.Skip(all, "The test message could not be stored: %s", o)
		return
	}
	id := o.row.id()
	e, _ := s.activate(minutes, 255, id)
	if !e.OK() {
		v := s.Values("dmsActivateMsgError")
		s.Fail(show+" 3.6.5.1.1", "Showing the %s got %s, and dmsActivateMsgError is %d", p, e.Outcome(), v["dmsActivateMsgError"].Int)
		s.Skip(all, "The test message could not be shown")
		return
	}
	state, ok := s.appears(id, time.Minute)
	if !ok {
		s.Fail(show+" 3.6.5.1.1", "The sign accepted the %s, but does not say it shows it after a minute (dmsMsgTableSource)", p)
		return
	}
	s.Pass(show+" 3.6.5.1.1 3.4.1.2", "The %s was shown, and the sign says so", p)
	if state != 0 {
		s.Check(state == 1 || state == 2, "3.5.2.3.6", fmt.Sprintf("dmsActivateMessageState is %d after showing a message", state), fmt.Sprintf("dmsActivateMessageState is %d after a message was shown", state))
	}
	now := s.face()
	s.Check(string(now.text.multi) == testText && now.text.crc == o.row.crc, show+" 3.5.3.2.1", "The current buffer has the text and CRC of the message shown",
		fmt.Sprintf("The current buffer has %s with CRC %04X, and the message shown is %q with CRC %04X", snmp.Octets(now.text.multi), now.text.crc, testText, o.row.crc))
	s.Check(now.text.priority == stored, "3.6.5.4 3.5.3.2.1", "The current buffer has the run-time priority of the message",
		fmt.Sprintf("The current buffer has run-time priority %d, and the message was stored with %d", now.text.priority, stored))
	s.Check(now.left == minutes || now.left == minutes-1, "3.6.5.2 3.5.3.2.1", fmt.Sprintf("Shown for %d minutes, and %d are left", minutes, now.left),
		fmt.Sprintf("The message was shown for %d minutes, and dmsMessageTimeRemaining says %d right after", minutes, now.left))
	s.Check(string(now.requester) == string(s.me.To4()), "3.6.5.3 3.5.3.2.1", "The sign gives the address that asked for the message",
		fmt.Sprintf("The message was asked for by %s, and dmsMsgRequesterID is %s", s.me, net.IP(now.requester)))
	s.Check(now.mode == 8, "3.5.3.2.1", "The sign says the message came from the center", fmt.Sprintf("dmsMsgSourceMode is %d after the center showed a message, where central (8) belongs", now.mode))
	if v := s.Values("shortErrorStatus", "dmsActivateMsgError"); len(v) == 2 {
		s.Check(v["shortErrorStatus"].Int&messageError == 0 && v["dmsActivateMsgError"].Int == 2, show+" "+reasons, "No message error is reported after a message was shown",
			fmt.Sprintf("After a message was shown, shortErrorStatus is %d and dmsActivateMsgError %d; the message bit should be off and the error none (2)", v["shortErrorStatus"].Int, v["dmsActivateMsgError"].Int))
	}

	// Requests the sign has to refuse, while the test message is on.
	refuse := func(keys, what string, priority int64, id []byte, reason ...int64) {
		e, code := s.activate(minutes, priority, id)
		keys += " " + reasons
		if e.OK() {
			s.Fail(keys, "The sign accepted %s", what)
			if e, _ := s.activate(minutes, 255, o.row.id()); e.OK() {
				s.appears(o.row.id(), 20*time.Second)
			}
			return
		}
		if e.Err != nil {
			s.Fail(keys, "%s got %s", exercise.Sentence(what), e.Outcome())
			return
		}
		bad := false
		check := func(ok bool, format string, a ...any) {
			if !ok {
				bad = true
				s.Fail(keys, "%s", fmt.Sprintf(format, a...))
			}
		}
		check(e.Status == snmp.GenErr, "%s got %s, where genErr belongs", exercise.Sentence(what), e.Outcome())
		v := s.Values("dmsActivateMsgError", "shortErrorStatus", "dmsActivateErrorMsgCode", "dmsMsgTableSource")
		got := v["dmsActivateMsgError"].Int
		check(oneOf(got, reason...), "%s is refused, but dmsActivateMsgError is %d where %d belongs", exercise.Sentence(what), got, reason[0])
		if short, ok := v["shortErrorStatus"]; ok {
			check(short.Int&messageError != 0, "%s is refused, but the message bit of shortErrorStatus is off", exercise.Sentence(what))
		}
		if x, ok := v["dmsActivateErrorMsgCode"]; ok {
			check(string(x.Bytes) == string(code), "%s is refused, but dmsActivateErrorMsgCode is %s and the request was %s", exercise.Sentence(what), x, snmp.Hex(code))
		}
		check(string(v["dmsMsgTableSource"].Bytes) == string(o.row.id()), "%s is refused, but the message on the face changed", exercise.Sentence(what))
		if !bad {
			s.Pass(keys, "%s is refused, with the right reason, and the face stays as it is", exercise.Sentence(what))
		}
	}
	refuse("3.6.5.4", fmt.Sprintf("a message with priority %d over one with run-time priority %d", stored-5, stored), stored-5, id, 3)
	refuse("3.6.5.1.2 3.6.5.1.3", "a message with a wrong CRC", 255, messageID(p.memory, p.number, uint16(o.row.crc)+1), 7)
	refuse("3.6.5.1.3", "a message of a memory type that does not exist (99)", 255, messageID(99, 1, 0), 5)
	most, _ := s.Number(map[int64]string{changeable: "dmsMaxChangeableMsg", volatile: "dmsMaxVolatileMsg"}[p.memory])
	if most < 65535 {
		refuse("3.6.5.1.3", fmt.Sprintf("a %s message with a number that is too high (%d)", memoryNames[p.memory], most+1), 255, messageID(p.memory, most+1, 0), 6)
	}
	for n := most; n > max(0, most-50); n-- {
		if st, ok := s.Number(at("dmsMessageStatus", p.memory, n)); ok && st == 1 && n != p.number {
			codes := []int64{4}
			if s.v1() {
				codes = append(codes, 6, 7) // it only names messages under validation
			}
			refuse("3.6.5.1.3", fmt.Sprintf("an empty message (%s %d)", memoryNames[p.memory], n), 255, messageID(p.memory, n, 0), codes...)
			break
		}
	}
	// A good message after all that has to clear the error.
	if e, _ := s.activate(minutes, 255, id); e.OK() {
		s.appears(id, 20*time.Second)
		if short, ok := s.Number("shortErrorStatus"); ok {
			s.Check(short&messageError == 0, reasons, "Showing a good message clears the message error", fmt.Sprintf("After a good message shortErrorStatus is still %d, with the message bit on", short))
		}
	}
}

func (s *sign) blankTest() {
	const keys = "3.5.2.3.1"
	id := messageID(blank, 1, 0)
	e, _ := s.activate(5, 255, id)
	if !e.OK() {
		s.Fail(keys, "Blanking the sign with blank message 1 got %s", e.Outcome())
		return
	}
	if _, ok := s.appears(id, time.Minute); !ok {
		s.Fail(keys, "The sign accepted a blank message, but does not say it shows it")
		return
	}
	now := s.face()
	s.Check(len(now.text.multi) == 0, keys, "The sign can be blanked with a blank message", fmt.Sprintf("After blanking the sign the current buffer has %s", snmp.Octets(now.text.multi)))
}

// putBack arranges for the message that is on now to return at the end.
func (s *sign) putBack(before shown) {
	memory, number, crc, err := parseMessageID(before.source)
	if err != nil || memory == currentBuffer {
		s.Warn("The sign did not say which message it was showing, so the test could not put it back.")
		return
	}
	minutes := before.left
	if minutes == 0 {
		minutes = 1
	}
	if before.mode == 9 { // the scheduler; give the sign back to it
		if v, ok := s.Number("dmsMessageCRC.6.1"); ok {
			memory, number, crc, minutes = schedule, 1, uint16(v), 65535
		}
	}
	source := s.message(memory, number)
	if source.present && (source.status != msgValid || memory != schedule && source.crc != int64(crc)) {
		s.Warn("The message on the sign at the start (%s, %s) was changed or deleted in the message table since it was shown, so the test could not put it back.", source, snmp.Octets(before.text.multi))
		return
	}
	s.Later("The message on the sign at the start ("+source.String()+")", s.Var("dmsActivateMessage", snmp.Octets(activation(minutes, 255, messageID(memory, number, crc), s.me))))
	if before.left != 65535 && before.left > 0 {
		s.Warn("The message on the sign at the start had %d minutes left. It was put back with that time, so it may stay a few minutes longer.", before.left)
	}
}

// brighten tries the ways to set brightness by hand.
func (s *sign) brighten() {
	const direct, indexed, switching = "3.5.2.5.3", "3.5.2.5.4", "3.5.2.5.6"
	old := s.Values("dmsIllumControl", "dmsIllumManLevel", "dmsIllumNumBrightLevels", "dmsIllumBrightLevelStatus", "dmsIllumBrightnessValues")
	control, ok := old["dmsIllumControl"]
	if !ok || !s.facts.is("light") && old["dmsIllumNumBrightLevels"].Int == 0 {
		return
	}
	manual := oneOf(control.Int, 4, 5, 6)
	back := []snmp.Var{s.Var("dmsIllumControl", control)}
	if manual {
		back = append(back, s.Var("dmsIllumManLevel", old["dmsIllumManLevel"]))
	}
	for i := range back {
		s.Later("Brightness ("+s.MIB.Name(back[len(back)-1-i].OID)+")", back[len(back)-1-i])
	}
	levels := old["dmsIllumNumBrightLevels"].Int
	modes := []struct {
		key  string
		mode int64
		name string
		most int64
	}{{direct, 5, "manualDirect", levels}, {indexed, 6, "manualIndexed", levels}}
	if rows, err := parseCurve(old["dmsIllumBrightnessValues"].Bytes); err == nil && len(rows) > 0 {
		modes[1].most = int64(len(rows))
	}
	if s.v1() {
		modes = modes[1:]
		modes[0].mode, modes[0].name, modes[0].most = 4, "manual", levels
	}
	worked := 0
	for _, m := range modes {
		// Leave manual control first, so that the switch is a real one.
		if !manual {
			s.Set(s.Var("dmsIllumControl", control))
		}
		was, _ := s.Number("dmsIllumBrightLevelStatus")
		if e := s.Set(s.Var("dmsIllumControl", snmp.Int(m.mode))); !e.OK() {
			s.Reject(m.key, "The sign does not take dmsIllumControl %s (%s)", m.name, e.Outcome())
			continue
		}
		v := s.Values("dmsIllumControl", "dmsIllumManLevel")
		if v["dmsIllumControl"].Int != m.mode {
			s.Fail(m.key+" "+switching, "Set dmsIllumControl to %s without an error, but it reads %d", m.name, v["dmsIllumControl"].Int)
			continue
		}
		worked++
		if !manual && m.mode != 6 {
			s.Check(v["dmsIllumManLevel"].Int == was, m.key, "Switching to manual control keeps the brightness level",
				fmt.Sprintf("Switching to manual control at level %d put dmsIllumManLevel at %d", was, v["dmsIllumManLevel"].Int))
		}
		target := m.most
		if target == v["dmsIllumManLevel"].Int {
			target = max(1, target/2)
		}
		if e := s.Set(s.Var("dmsIllumManLevel", snmp.Int(target))); !e.OK() {
			s.Fail(m.key, "In mode %s the sign refuses level %d of %d (%s)", m.name, target, m.most, e.Outcome())
			continue
		}
		var got int64
		for range 20 {
			if got, _ = s.Number("dmsIllumBrightLevelStatus"); got == target {
				break
			}
			s.wait(250 * time.Millisecond)
		}
		got2, _ := s.Number("dmsIllumManLevel")
		if got2 != target {
			s.Fail(m.key, "Set dmsIllumManLevel to %d without an error, but it reads %d", target, got2)
		} else if got == target || m.mode == 6 {
			s.Pass(m.key, "In mode %s the brightness was set to level %d; the sign reports level %d", m.name, target, got)
		} else {
			s.Fail(m.key, "In mode %s the brightness was set to level %d, but dmsIllumBrightLevelStatus stays at %d", m.name, target, got)
		}
		if e := s.Set(s.Var("dmsIllumManLevel", snmp.Int(m.most+1))); e.OK() && m.most < 255 {
			s.Fail(m.key, "In mode %s the sign accepted level %d, above its highest level %d", m.name, m.most+1, m.most)
		}
	}
	if worked > 0 {
		s.Pass(switching, "The way brightness is controlled can be switched")
	} else {
		s.Fail(switching, "The sign takes none of the ways to set brightness by hand, and the standard asks for one")
	}
	s.Undo(len(back))
	s.curve(old["dmsIllumBrightnessValues"], levels)
}

// curve writes the brightness table: the same one, and one with a gap that
// the sign has to refuse.
func (s *sign) curve(old snmp.Value, levels int64) {
	const key = "3.5.1.5.2"
	rows, err := parseCurve(old.Bytes)
	if err != nil || len(rows) == 0 || !s.facts.is("@autobright") {
		return
	}
	if e := s.Set(s.Var("dmsIllumBrightnessValues", old)); !e.OK() {
		s.Reject(key, "The sign does not take its own brightness table back (%s)", e.Outcome())
		return
	}
	s.Pass(key, "The sign takes its own brightness table back")
	if len(rows) < 2 || rows[1].up <= rows[0].up+2 {
		return
	}
	gap := append([]byte{}, old.Bytes...)
	binary.BigEndian.PutUint16(gap[1+6+2:], uint16(rows[0].up+2)) // row 2 starts too late
	s.Later("The brightness table", s.Var("dmsIllumBrightnessValues", old))
	e := s.Set(s.Var("dmsIllumBrightnessValues", snmp.Octets(gap)))
	reason, _ := s.Number("dmsIllumBrightnessValuesError")
	switch {
	case e.OK():
		s.Fail(key, "The sign accepted a brightness table with a gap between light levels")
	case !s.v1() && reason != 3:
		s.Fail(key, "The sign refused a brightness table with a gap, but dmsIllumBrightnessValuesError is %d where photocellGap (3) belongs", reason)
	default:
		s.Pass(key, "The sign refuses a brightness table with a gap between light levels")
	}
	s.Undo(1)
}

// selfTests runs the pixel and lamp tests built into the sign.
func (s *sign) selfTests() {
	for _, x := range []struct{ key, object, what, is string }{
		{"3.5.3.1.1.2", "pixelTestActivation", "pixel", "pixeltest"}, {"3.5.3.1.1.1", "lampTestActivation", "lamp", "lamptest"},
	} {
		if !s.facts.is(x.is) {
			continue
		}
		if _, ok := s.Number(x.object); !ok {
			continue // the missing object is reported already
		}
		if e := s.Set(s.Var(x.object, snmp.Int(3))); !e.OK() {
			s.Fail(x.key, "Starting the %s test got %s", x.what, e.Outcome())
			continue
		}
		began := time.Now()
		var state int64
		for state, _ = s.Number(x.object); state == 3 && time.Since(began) < 5*time.Minute; state, _ = s.Number(x.object) {
			s.wait(time.Second)
		}
		took := time.Since(began).Round(time.Second)
		if !s.Check(state == 2, x.key, fmt.Sprintf("The %s test ran, and was over after %s", x.what, took), fmt.Sprintf("%s after the %s test started, %s is %d where noTest (2) belongs", took, x.what, x.object, state)) {
			continue
		}
		if x.what == "pixel" {
			n, ok := s.Number("pixelFailureTableNumRows")
			short, _ := s.Number("shortErrorStatus")
			if ok {
				s.Check(n == 0 || short&(1<<5) != 0, x.key+" 3.5.3.1.3.3", fmt.Sprintf("After the test the sign reports %d failed pixels", n),
					fmt.Sprintf("After the test the sign reports %d failed pixels, but the pixel bit of shortErrorStatus is off", n))
			}
		}
	}
}
