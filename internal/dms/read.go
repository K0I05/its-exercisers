package dms

import (
	"encoding/binary"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/K0I05/its-exercisers/internal/exercise"
	"github.com/K0I05/its-exercisers/internal/snmp"
)

// sign is what the tests share about the sign under test.
type sign struct {
	*exercise.Run
	facts    facts
	tags     int64 // dmsSupportedMultiTags, bit 0 first
	hasTags  bool
	usedSlot *slot
	me       net.IP // our own address, as the sign should see it
}

func (s *sign) v1() bool { return s.facts.version == 1 }

// identify finds out what kind of sign this is.
func (s *sign) identify() {
	names := []string{"dmsSignType", "dmsSignTechnology", "dmsBeaconType", "vmsSignWidthPixels", "vmsSignHeightPixels",
		"vmsCharacterWidthPixels", "vmsCharacterHeightPixels", "dmsSignWidth", "dmsSignHeight", "dmsColorScheme", "dmsControlMode"}
	v := s.Values(names...)
	kind, ok := v["dmsSignType"]
	if !ok {
		s.Warn("The device answers, but not for dmsSignType, which every message sign has. Is this a message sign, and is the community name right?")
	}
	s.facts.kind = kind.Int &^ 0x80
	s.facts.technology = v["dmsSignTechnology"].Int
	s.facts.beacons = v["dmsBeaconType"].Int
	fact := func(name, value string) {
		s.Report.Facts = append(s.Report.Facts, exercise.Fact{Name: name, Value: value})
	}
	show := func(name string) string {
		if x, ok := v[name]; ok {
			return s.MIB.Object(name).Show(x)
		}
		return "not given"
	}
	fact("Sign type", show("dmsSignType"))
	var tech []string
	for i, n := range []string{"other", "LED", "flip disk", "fiber optics", "shuttered", "bulb", "drum"} {
		if s.facts.bit(i) {
			tech = append(tech, n)
		}
	}
	if tech == nil {
		tech = []string{"not given"}
	}
	fact("Technology", strings.Join(tech, ", "))
	fact("Face in pixels", show("vmsSignWidthPixels")+" wide, "+show("vmsSignHeightPixels")+" high")
	fact("Face in millimeters", show("dmsSignWidth")+" wide, "+show("dmsSignHeight")+" high")
	if s.Has("dmsColorScheme") {
		fact("Colors", show("dmsColorScheme"))
	}
	fact("Beacons", show("dmsBeaconType"))
	fact("Control mode at the start", show("dmsControlMode"))
	for _, m := range s.Column("moduleMake", 4) {
		row := m.Index.String()
		w := s.Values("moduleModel."+row, "moduleVersion."+row)
		text := func(x snmp.Value) string { return strings.Trim(x.String(), `"`) }
		fact("Module "+row, strings.TrimSpace(text(m.Value)+" "+text(w["moduleModel."+row])+", version "+text(w["moduleVersion."+row])))
	}
	for need, objects := range needs {
		for _, o := range objects {
			if n, ok := s.Number(oIfHas(s, o)); ok && (n > 0 || presenceIsEnough[need]) {
				s.facts.needs[need] = true
			} else if x := s.columnHas(o); x {
				s.facts.needs[need] = true
			}
		}
	}
	if x, ok := s.Values("dmsSupportedMultiTags")["dmsSupportedMultiTags"]; ok && len(x.Bytes) == 4 {
		// Bit 0 is the lowest bit of the first octet, as in every OER bit map
		// of this standard's age.
		s.tags, s.hasTags = int64(binary.LittleEndian.Uint32(x.Bytes)), true
	}
}

func oIfHas(s *sign, name string) string {
	if o := s.MIB.Object(name); o != nil && o.Scalar() {
		return name
	}
	return "dmsSignType.99" // never there
}

func (s *sign) columnHas(name string) bool {
	o := s.MIB.Object(name)
	return o != nil && !o.Scalar() && len(s.Column(name, 1)) > 0
}

// walk reads every object the sign has.
func (s *sign) walk() {
	if s.Opt.Quick {
		s.Skip("3.4.1.3", "The walk through every object was switched off")
		return
	}
	steps, problem := s.Walk()
	switch {
	case problem != "":
		s.Fail("3.4.1.3", "Asking for one object after another stopped after %d objects: %s", steps, problem)
	case !s.Walked():
		s.Skip("3.4.1.3", "The walk was cut off after %d objects, the limit that was set. Up to there every object was further on than the one before", steps)
	default:
		s.Pass("3.4.1.3", "Read %d object instances one after another, each further on than the one before, until the sign said there are no more", steps)
	}
}

// scalarsInWalk checks that whatever answers to its name also turns up in
// the walk.
func (s *sign) scalarsInWalk() {
	if !s.Walked() {
		return
	}
	var names, hidden []string
	for _, o := range s.MIB.Objects {
		if o.Scalar() {
			names = append(names, o.Name)
		}
	}
	for n := range s.Values(names...) {
		if len(s.Column(n, 1)) == 0 {
			hidden = append(hidden, n)
		}
	}
	slices.Sort(hidden)
	if len(hidden) > 0 {
		s.Fail("3.4.1.3", "The walk skipped objects that can be read by name: %s", list(hidden))
	}
}

// protocol checks how the sign deals with requests in general.
func (s *sign) protocol() {
	const key = "3.4.1.1"
	unknown := s.MIB.Object("dmsSignType").OID[:9].Append(3, 250, 1, 0)
	known := s.OID("dmsSignType")
	e := s.Client.Get(s.Ctx, known, unknown)
	switch {
	case e.Err != nil:
		s.Fail(key, "A request for an object that does not exist got %s", e.Outcome())
	case e.Status == snmp.NoSuchName && e.Index == 2:
		s.Pass(key, "An object that does not exist is refused with noSuchName, and the error points at the right one")
	case e.Status == snmp.NoError:
		s.Fail(key, "The sign gave a value (%s) for an object that does not exist", e.Received[1].Value)
	default:
		s.Fail(key, "An object that does not exist got %s, where SNMP asks for noSuchName for item 2", e.Outcome())
	}
	// Values that stay the same, asked for one by one, together, and
	// together in the opposite order.
	var names []string
	single := s.Values("dmsSignType", "dmsBeaconType", "dmsSignHeight", "dmsSignWidth", "vmsSignHeightPixels", "numFonts", "dmsNumPermanentMsg", "dmsMaxChangeableMsg", "globalMaxModules")
	for n := range single {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, how := range []string{"together", "in the opposite order"} {
		e := s.Get(names...)
		if !e.OK() {
			s.Fail(key, "Reading %d objects %s got %s, though each can be read by itself", len(names), how, e.Outcome())
			break
		}
		for i, n := range names {
			if !e.Received[i].Value.Equal(single[n]) {
				s.Fail(key, "%s is %s when read %s, and %s by itself", n, e.Received[i].Value, how, single[n])
			}
		}
		slices.Reverse(names)
	}
	if !s.Failed(key) {
		s.Pass(key, "%d objects from different parts of the standard give the same values one by one, together, and in the opposite order", len(names))
	}
}

// speed looks back at how fast every answer came. The standard asks for one
// second.
func (s *sign) speed() {
	var slow, answered, again int
	var worst, total time.Duration
	for _, e := range s.Report.Exchanges {
		if e.Err != nil {
			continue
		}
		answered++
		total += e.Duration
		worst = max(worst, e.Duration)
		if e.Attempts > 1 {
			again++
		}
		if e.Duration > time.Second {
			slow++
		}
	}
	if answered == 0 {
		return
	}
	text := fmt.Sprintf("%d requests, answered in %d ms on average and %d ms at most", answered, (total / time.Duration(answered)).Milliseconds(), worst.Milliseconds())
	s.Report.Facts = append(s.Report.Facts, exercise.Fact{Name: "Response time", Value: text})
	if again > 0 {
		s.Report.Facts = append(s.Report.Facts, exercise.Fact{Name: "Asked again", Value: fmt.Sprintf("%d requests got no answer the first time", again)})
	}
	if slow > 0 {
		s.Fail("3.4.1.1", "%d of %d answers took longer than the 1 second the standard allows, the slowest %d ms. A slow connection counts in this too", slow, answered, worst.Milliseconds())
	} else {
		s.Pass("3.4.1.1", "Every answer came within the 1 second the standard allows, the slowest in %d ms", worst.Milliseconds())
	}
}

func (s *sign) minimum(key, object string, least int64, what string) {
	n, ok := s.Number(object)
	if !ok {
		return // the missing object is reported already
	}
	s.Check(n >= least, key, fmt.Sprintf("The sign has %d %s", n, what),
		fmt.Sprintf("The sign has %d %s, and the standard asks for at least %d unless the specification says otherwise", n, what, least))
}

// counts checks the smallest numbers the standard accepts when a
// specification does not give any.
func (s *sign) counts() {
	if s.facts.is("@fonts") {
		s.minimum("3.6.1.1", "numFonts", 1, "places for fonts")
	}
	if s.facts.is("light") {
		s.minimum("3.6.2.1", "dmsIllumNumBrightLevels", 1, "brightness levels")
	}
	if s.facts.is("@autobright") {
		s.minimum("3.6.3.3", "dmsIllumMaxPhotocellLevel", 3, "light sensor levels")
	}
	if s.facts.is("@schedule") {
		s.minimum("3.6.10.1", "numActionTableEntries", 2, "places for scheduled actions")
	}
	if s.facts.is("@graphics") {
		s.minimum("3.6.11.1", "dmsGraphicMaxEntries", 1, "places for graphics")
	}
	if s.facts.is("vms") {
		s.minimum("3.5.1.2.3.1", "dmsMaxNumberPages", 1, "pages in a message at most")
	}
	kinds := []struct{ key, count, free, what string }{
		{"3.6.7.2", "dmsMaxChangeableMsg", "dmsFreeChangeableMemory", "changeable messages"},
		{"3.6.7.3", "dmsMaxVolatileMsg", "dmsFreeVolatileMemory", "volatile messages"},
	}
	total := int64(0)
	for _, k := range kinds {
		n, _ := s.Number(k.count)
		total += n
		if n == 0 {
			s.Reject(k.key, "The sign has no room for %s", k.what)
			continue
		}
		// Messages that are there already use some of the memory, so less
		// than 100 octets each is only wrong with nothing stored.
		free, _ := s.Number(k.free)
		stored, _ := s.Number(map[string]string{"dmsMaxChangeableMsg": "dmsNumChangeableMsg", "dmsMaxVolatileMsg": "dmsNumVolatileMsg"}[k.count])
		switch {
		case free >= 100*(n-stored):
			s.Pass(k.key, "The sign has room for %d %s, with %d octets free", n, k.what, free)
		case stored == 0:
			s.Fail(k.key, "The sign has room for %d %s but only %d octets free, and the standard asks for 100 octets for each unless the specification says otherwise", n, k.what, free)
		default:
			s.Skip(k.key, "The sign has room for %d %s with %d octets free. Whether that is enough can only be told when none are stored; there are %d", n, k.what, free, stored)
		}
	}
	if s.facts.is("vms") && total == 0 {
		s.Fail("3.6.7.2 3.6.7.3 3.5.2.3.3.1", "The sign can store neither changeable nor volatile messages, and one of the two is required")
	}
	if n, ok := s.Number("dmsNumPermanentMsg"); ok {
		if n == 0 {
			s.Reject("3.6.7.1", "The sign has no permanent messages")
		} else {
			s.Pass("3.6.7.1", "The sign has %d permanent messages", n)
		}
	}
	scheme, ok := s.Number(oIfHas(s, "dmsColorScheme"))
	if !ok {
		return
	}
	name := s.MIB.Object("dmsColorScheme").Enum[scheme]
	for value, key := range map[int64]string{2: "3.6.8.1", 3: "3.6.8.2", 4: "3.6.8.3", 1: "3.6.8.4"} {
		switch {
		case scheme == value:
			s.Pass(key, "The sign reports the color scheme %s", name)
		case value == 1 && s.facts.version >= 3:
			s.Pass(key, "The sign reports the color scheme %s, with which one color can be shown as well", name)
		default:
			s.Reject(key, "The sign reports the color scheme %s", name)
		}
	}
}

// fontRow reads a font out of the sign.
func (s *sign) fontRow(index string) (f font, version int64, status int64, ok bool) {
	names := []string{"fontNumber." + index, "fontHeight." + index, "fontCharSpacing." + index, "fontLineSpacing." + index, "fontVersionID." + index}
	if s.Has("fontStatus") {
		names = append(names, "fontStatus."+index)
	}
	v := s.Values(names...)
	if len(v) < len(names) {
		return f, 0, 0, false
	}
	f = font{number: num(v[names[0]]), height: num(v[names[1]]), charSpacing: num(v[names[2]]), lineSpacing: num(v[names[3]])}
	if len(names) > 5 {
		status = num(v[names[5]])
	}
	return f, num(v[names[4]]), status, true
}

func (s *sign) characters(index snmp.OID) []character {
	bitmaps := map[string][]byte{}
	for _, row := range s.ColumnUnder("characterBitmap", index) {
		bitmaps[row.Index.String()] = row.Value.Bytes
	}
	var out []character
	for _, row := range s.ColumnUnder("characterWidth", index) {
		if len(row.Index) == 2 {
			out = append(out, character{int64(row.Index[1]), row.Value.Int, bitmaps[row.Index.String()]})
		}
	}
	return out
}

const (
	stNotUsed     = 1
	stModifying   = 2
	stCalculating = 3
	stReady       = 4
	stInUse       = 5
	stPermanent   = 6
	stModifyReq   = 7
	stReadyReq    = 8
	stNotUsedReq  = 9
	stUnmanaged   = 11
)

// fonts reads every font and calculates its version number again.
func (s *sign) fonts() {
	if !s.facts.is("@fonts") {
		return
	}
	const read, id = "3.5.1.3.4", "3.5.1.3.7"
	limit := 0
	if s.Opt.Quick {
		limit = 2
	}
	most, _ := s.Number("maxFontCharacters")
	largest, hasLargest := s.Number(oIfHas(s, "fontMaxCharacterSize"))
	numbers := map[int64]string{}
	usable, right := 0, 0
	for _, row := range s.Column("fontNumber", limit) {
		index := row.Index.String()
		f, version, status, ok := s.fontRow(index)
		if !ok {
			s.Fail(read, "Font %s cannot be read in full", index)
			continue
		}
		used := status == stReady || status == stInUse || status == stPermanent || status == stUnmanaged || s.v1() && f.height > 0
		if !used {
			continue
		}
		if other := numbers[f.number]; other != "" {
			s.Fail(read, "Fonts in rows %s and %s have the same number %d", other, index, f.number)
		}
		numbers[f.number] = index
		f.characters = s.characters(row.Index)
		shown := 0
		for _, c := range f.characters {
			if c.width == 0 {
				continue
			}
			shown++
			if want := (f.height*c.width + 7) / 8; int64(len(c.bitmap)) != want {
				s.Fail(read, "Character %d of font %d is %d by %d pixels, which takes %d octets, but its bitmap has %d", c.number, f.number, c.width, f.height, want, len(c.bitmap))
				break
			}
			if hasLargest && int64(len(c.bitmap)) > largest {
				s.Fail(read+" 3.5.1.3.2", "Character %d of font %d takes %d octets, and fontMaxCharacterSize says %d at most", c.number, f.number, len(c.bitmap), largest)
				break
			}
		}
		if shown == 0 {
			continue
		}
		usable++
		if int64(shown) > most {
			s.Fail(read+" 3.5.1.3.3", "Font %d has %d characters, and maxFontCharacters says %d at most", f.number, shown, most)
		}
		switch want := int64(f.version()); {
		case version == want:
			right++
		case s.v1():
			s.Skip(id, "Font %d gives version %d, and this program calculates %d. Version 1 of the standard does not say exactly how the number is made, so this is not counted as a failure", f.number, version, want)
		default:
			s.Fail(id, "Font %d gives version %04X, and its characters and settings add up to %04X", f.number, version, want)
		}
	}
	if usable == 0 {
		s.Skip(read+" "+id, "No font has any characters to read")
		return
	}
	if !s.Failed(read) {
		s.Pass(read, "Read %d fonts with all their characters; every bitmap has the right size", usable)
	}
	if right > 0 {
		s.Pass(id, "The version number of %d of %d fonts matches one calculated from the font itself", right, usable)
	}
}

// graphicRow reads a graphic, with its picture.
func (s *sign) graphicRow(index string) (g graphic, id, status int64, ok bool) {
	names := []string{"dmsGraphicNumber", "dmsGraphicHeight", "dmsGraphicWidth", "dmsGraphicType", "dmsGraphicTransparentEnabled", "dmsGraphicTransparentColor", "dmsGraphicID", "dmsGraphicStatus"}
	for i := range names {
		names[i] += "." + index
	}
	v := s.Values(names...)
	g = graphic{number: num(v[names[0]]), height: num(v[names[1]]), width: num(v[names[2]]), kind: num(v[names[3]]), transparent: num(v[names[4]]), color: v[names[5]].Bytes}
	return g, num(v[names[6]]), num(v[names[7]]), len(v) == len(names)
}

func (s *sign) picture(g *graphic, index string) error {
	block, _ := s.Number("dmsGraphicBlockSize")
	if block <= 0 {
		return fmt.Errorf("dmsGraphicBlockSize is %d", block)
	}
	for n := int64(1); int64(len(g.bitmap)) < g.size(); n++ {
		name := fmt.Sprintf("dmsGraphicBlockBitmap.%s.%d", index, n)
		v, ok := s.Values(name)[name]
		if !ok || len(v.Bytes) == 0 {
			return fmt.Errorf("block %d is missing: %d of %d octets came", n, len(g.bitmap), g.size())
		}
		g.bitmap = append(g.bitmap, v.Bytes...)
	}
	// The last block may be filled up to the block size.
	g.bitmap = g.bitmap[:g.size()]
	return nil
}

func (s *sign) graphics() {
	if !s.facts.is("@graphics") {
		return
	}
	const read, id = "3.5.1.4.4", "3.5.1.4.7"
	largest, _ := s.Number("dmsGraphicMaxSize")
	block, _ := s.Number("dmsGraphicBlockSize")
	if block > 0 && largest%block != 0 {
		s.Fail("3.5.1.4.2", "dmsGraphicMaxSize (%d) is not a multiple of dmsGraphicBlockSize (%d)", largest, block)
	}
	n, right, limit := 0, 0, 0
	if s.Opt.Quick {
		limit = 5
	}
	for _, row := range s.Column("dmsGraphicStatus", limit) {
		if st := row.Value.Int; st != stReady && st != stInUse && st != stPermanent {
			continue
		}
		index := row.Index.String()
		g, code, _, ok := s.graphicRow(index)
		if !ok {
			s.Fail(read, "Graphic %s cannot be read in full", index)
			continue
		}
		if err := s.picture(&g, index); err != nil {
			s.Fail(read, "The picture of graphic %d cannot be read: %s", g.number, err)
			continue
		}
		n++
		if want := int64(g.id()); code == want {
			right++
		} else {
			s.Fail(id, "Graphic %d gives the code %04X, and its picture and settings add up to %04X", g.number, code, want)
		}
	}
	if stored, ok := s.Number("dmsGraphicNumEntries"); ok && s.Walked() && !s.Failed(read) && stored != int64(n) {
		s.Fail("3.5.1.4.1", "dmsGraphicNumEntries says %d graphics are stored, and %d can be read", stored, n)
	}
	if n == 0 {
		s.Skip(read+" "+id, "The sign had no graphics of its own to read")
		return
	}
	if !s.Failed(read) {
		s.Pass(read, "Read %d graphics with their pictures", n)
	}
	if right > 0 {
		s.Pass(id, "The code of %d of %d graphics matches one calculated from the picture itself", right, n)
	}
}

// row is a message as the sign has it.
type row struct {
	memory, number                           int64
	multi, owner                             []byte
	crc, beacon, service, priority, status   int64
	hasBeacon, hasService, complete, present bool
}

func at(name string, memory, number int64) string {
	return fmt.Sprintf("%s.%d.%d", name, memory, number)
}

func (s *sign) message(memory, number int64) row {
	names := []string{"dmsMessageMultiString", "dmsMessageOwner", "dmsMessageCRC", "dmsMessageRunTimePriority", "dmsMessageStatus", "dmsMessageBeacon", "dmsMessagePixelService"}
	for i := range names {
		names[i] = at(names[i], memory, number)
	}
	v := s.Values(names...)
	m := row{memory: memory, number: number, multi: v[names[0]].Bytes, owner: v[names[1]].Bytes, crc: num(v[names[2]]), priority: num(v[names[3]]),
		status: num(v[names[4]]), beacon: num(v[names[5]]), service: num(v[names[6]]), present: len(v) > 0}
	_, m.hasBeacon = v[names[5]]
	_, m.hasService = v[names[6]]
	m.complete = true
	for _, n := range names[:5] {
		if _, ok := v[n]; !ok {
			m.complete = false
		}
	}
	return m
}

func (m row) wantCRC() int64 { return int64(messageCRC(m.memory, m.multi, m.beacon, m.service)) }
func (m row) id() []byte     { return messageID(m.memory, m.number, uint16(m.crc)) }
func (m row) String() string { return fmt.Sprintf("%s message %d", memoryNames[m.memory], m.number) }

const msgValid = 4

// messages reads the message table and calculates every CRC again.
func (s *sign) messages() {
	const read, id = "3.5.2.3.3.5", "3.5.2.3.3.4"
	limit := int64(65535)
	if !s.Walked() {
		limit = 3
	}
	read1, right := 0, 0
	for _, k := range []struct {
		memory     int64
		most, held string
		key        string
	}{
		{permanent, "dmsNumPermanentMsg", "dmsNumPermanentMsg", "3.5.2.3.3.1"},
		{changeable, "dmsMaxChangeableMsg", "dmsNumChangeableMsg", "3.5.2.3.3.2"},
		{volatile, "dmsMaxVolatileMsg", "dmsNumVolatileMsg", "3.5.2.3.3.2"},
	} {
		most, _ := s.Number(k.most)
		valid := int64(0)
		var numbers []int64
		if s.Walked() {
			rows := s.ColumnUnder("dmsMessageStatus", snmp.OID{uint32(k.memory)})
			if int64(len(rows)) != most && k.memory != permanent {
				s.Fail("3.5.2.3.3.1", "%s says %d, and the message table has %d %s rows", k.most, most, len(rows), memoryNames[k.memory])
			}
			for _, x := range rows {
				if x.Value.Int == msgValid && len(x.Index) == 2 {
					valid++
					numbers = append(numbers, int64(x.Index[1]))
				}
			}
			if held, ok := s.Number(k.held); ok && held != valid {
				text := fmt.Sprintf("%s says %d, and %d %s messages are valid", k.held, held, valid, memoryNames[k.memory])
				if s.v1() {
					s.Skip(k.key, "%s. Version 1 does not say whether messages that are not valid count", text)
				} else {
					s.Fail(k.key, "%s", text)
				}
			}
		} else {
			for n := int64(1); n <= min(most, limit); n++ {
				numbers = append(numbers, n)
			}
		}
		for i, n := range numbers {
			if i >= 100 {
				break
			}
			m := s.message(k.memory, n)
			if !m.complete {
				s.Fail(read, "The %s cannot be read in full", m)
				continue
			}
			if m.status != msgValid {
				continue
			}
			read1++
			if m.crc == m.wantCRC() {
				right++
			} else {
				s.Fail(id, "The %s gives the CRC %04X, and its text and flags add up to %04X", m, m.crc, m.wantCRC())
			}
		}
	}
	if s.facts.version >= 2 {
		wrong := false
		for _, n := range []int64{1, 128, 255} {
			m := s.message(blank, n)
			switch {
			case !m.complete:
				s.Fail(read, "The blank message with priority %d cannot be read in full", n)
			case len(m.multi) > 0 || m.crc != 0 || m.priority != n || m.status != msgValid:
				s.Fail(read, "Blank message %d has text %s, CRC %04X, priority %d and status %d; it should have no text, CRC 0, priority %d and status valid (4)", n, snmp.Octets(m.multi), m.crc, m.priority, m.status, n)
			default:
				continue
			}
			wrong = true
		}
		if !wrong {
			s.Pass(read, "Blank messages are there, with no text, CRC 0 and the priority of their number")
		}
	}
	if read1 == 0 {
		s.Skip(read+" "+id, "No message is stored that can be read")
		return
	}
	if !s.Failed(read) {
		s.Pass(read, "Read %d valid messages", read1)
	}
	if right > 0 {
		s.Pass(id, "The CRC of %d of %d messages matches one calculated from the message itself", right, read1)
	}
}

// current checks that the sign's account of what it shows holds together.
func (s *sign) current() {
	const key = "3.5.3.2.1"
	v, ok := s.Values("dmsMsgTableSource")["dmsMsgTableSource"]
	if !ok {
		return
	}
	memory, number, crc, err := parseMessageID(v.Bytes)
	if err != nil {
		return // the wrong length is reported with the object
	}
	now := s.message(currentBuffer, 1)
	if !now.complete {
		s.Fail(key, "The message on the face (current buffer 5.1) cannot be read in full")
		return
	}
	s.Report.Facts = append(s.Report.Facts, exercise.Fact{Name: "Message at the start", Value: fmt.Sprintf("%s, from %s message %d", snmp.Octets(now.multi), memoryNames[memory], number)})
	source := s.message(memory, number)
	bad := false
	fail := func(format string, a ...any) { bad = true; s.Fail(key, format, a...) }
	if !source.present {
		fail("dmsMsgTableSource names %s message %d, which does not exist", memoryNames[memory], number)
		return
	}
	// The stored message may have been changed since it was put on the face,
	// which its CRC then shows.
	if source.crc == int64(crc) && string(source.multi) != string(now.multi) && memory != schedule {
		fail("The face shows %s, and the message it says it comes from is %s", snmp.Octets(now.multi), snmp.Octets(source.multi))
	}
	if now.crc != now.wantCRC() && !(memory == blank && now.crc == 0) {
		fail("The message on the face gives the CRC %04X, and its text and flags add up to %04X", now.crc, now.wantCRC())
	}
	if !bad {
		s.Pass(key, "The sign says it shows %s message %d, and the text and CRC on the face agree with that", memoryNames[memory], number)
	}
}

// errors compares the short error status with the details behind it.
func (s *sign) errors() {
	const key = "3.5.3.1.2"
	type detail struct {
		bit    int
		object string
		key    string
	}
	all := []detail{{2, "dmsPowerFailureStatusMap", "3.5.3.1.3.1"}, {4, "lampFailureStuckOn", "3.5.3.1.3.2"}, {4, "lampFailureStuckOff", "3.5.3.1.3.2"},
		{5, "pixelFailureTableNumRows", "3.5.3.1.3.3"}, {6, "dmsLightSensorStatusMap", "3.5.3.1.3.4"}, {8, "controllerErrorStatus", "3.5.3.1.3.5"},
		{9, "tempSensorWarningMap", "3.5.3.1.3.7"}, {10, "dmsClimateCtrlStatusMap", "3.5.3.1.3.6"}, {11, "tempSensorCriticalTempMap", "3.5.3.1.3.7"},
		{12, "dmsDrumStatusMap", "3.5.3.1.3.9"}, {13, "dmsStatDoorOpen", "3.5.3.1.3.10"}, {14, "dmsHumiditySensorStatusMap", "3.5.3.1.3.8"}}
	if s.v1() {
		all = []detail{{4, "lampFailureStuckOn", key}, {4, "lampFailureStuckOff", key}, {5, "pixelFailureTableNumRows", key}, {8, "controllerErrorStatus", key}}
	}
	names := []string{"shortErrorStatus"}
	for _, d := range all {
		names = append(names, d.object)
	}
	v := s.Values(names...)
	short, ok := v["shortErrorStatus"]
	if !ok {
		return
	}
	labels := []string{"reserved", "communications", "power", "attached device", "lamp", "pixel", "light sensor", "message", "controller", "temperature warning", "climate control", "critical temperature", "drum rotor", "door", "humidity"}
	var on []string
	for i, n := range labels {
		if short.Int>>i&1 == 1 {
			on = append(on, n)
		}
	}
	state := "none"
	if on != nil {
		state = strings.Join(on, ", ")
	}
	s.Report.Facts = append(s.Report.Facts, exercise.Fact{Name: "Errors the sign reported at the start", Value: state})
	bad := false
	for _, d := range all {
		x, ok := v[d.object]
		if !ok {
			continue
		}
		active := x.Int > 0
		for _, b := range x.Bytes {
			active = active || b != 0
		}
		if active && short.Int>>d.bit&1 == 0 {
			bad = true
			s.Fail(key+" "+d.key, "%s shows an error (%s), but the %s bit of shortErrorStatus is not set", d.object, x, labels[d.bit])
		}
	}
	if !bad {
		s.Pass(key, "The short error status agrees with the details behind it (errors now: %s)", state)
	}
}

// brightness checks the light readings against each other.
func (s *sign) brightness() {
	v := s.Values("dmsIllumNumBrightLevels", "dmsIllumBrightLevelStatus", "dmsIllumMaxPhotocellLevel", "dmsIllumPhotocellLevelStatus", "dmsIllumBrightnessValues")
	levels, ok1 := v["dmsIllumNumBrightLevels"]
	now, ok2 := v["dmsIllumBrightLevelStatus"]
	if ok1 && ok2 {
		s.Check(now.Int <= levels.Int, "3.5.2.5.1", fmt.Sprintf("Brightness is at level %d of %d", now.Int, levels.Int),
			fmt.Sprintf("Brightness is at level %d, above the highest level %d", now.Int, levels.Int))
	}
	most, ok1 := v["dmsIllumMaxPhotocellLevel"]
	light, ok2 := v["dmsIllumPhotocellLevelStatus"]
	if ok1 && ok2 && s.facts.is("@autobright") {
		s.Check(light.Int <= most.Int, "3.5.2.5.2", fmt.Sprintf("The light sensor reads %d of %d", light.Int, most.Int),
			fmt.Sprintf("The light sensor reads %d, above its highest level %d", light.Int, most.Int))
	}
	table, ok := v["dmsIllumBrightnessValues"]
	if !ok {
		return
	}
	const key = "3.5.1.5.3"
	rows, err := parseCurve(table.Bytes)
	switch {
	case err != nil:
		s.Fail(key, "dmsIllumBrightnessValues cannot be read: %s", err)
	case len(rows) == 0:
		s.Skip(key, "The brightness table has no rows")
	default:
		if problem := checkCurve(rows, levels.Int, most.Int); problem != "" {
			s.Fail(key, "The brightness table is wrong: %s", problem)
		} else {
			s.Pass(key, "The brightness table has %d rows, without gaps", len(rows))
		}
	}
}

type curveRow struct{ light, down, up int64 }

func parseCurve(b []byte) ([]curveRow, error) {
	if len(b) == 0 {
		return nil, fmt.Errorf("it is empty, and should start with the number of rows")
	}
	if want := 1 + 6*int(b[0]); len(b) != want {
		return nil, fmt.Errorf("it says it has %d rows, which take %d octets, but it has %d", b[0], want, len(b))
	}
	var out []curveRow
	for b = b[1:]; len(b) > 0; b = b[6:] {
		n := func(i int) int64 { return int64(binary.BigEndian.Uint16(b[i:])) }
		out = append(out, curveRow{n(0), n(2), n(4)})
	}
	return out, nil
}

func checkCurve(rows []curveRow, levels, most int64) string {
	if int64(len(rows)) > levels {
		return fmt.Sprintf("%d rows for %d brightness levels", len(rows), levels)
	}
	for i, x := range rows {
		if x.up < x.down {
			return fmt.Sprintf("row %d ends (%d) before it starts (%d)", i+1, x.up, x.down)
		}
		if most > 0 && x.up > most {
			return fmt.Sprintf("row %d goes up to light level %d, above the highest level %d", i+1, x.up, most)
		}
		if i > 0 && x.light < rows[i-1].light {
			return fmt.Sprintf("row %d is darker than the row before it", i+1)
		}
		if i > 0 && x.down > rows[i-1].up+1 {
			return fmt.Sprintf("no row covers light levels %d to %d", rows[i-1].up+1, x.down-1)
		}
	}
	return ""
}

// clock checks that time runs, and compares it with this computer.
func (s *sign) clock() {
	const key = "H.2.2.4"
	first, ok := s.Number("globalTime")
	if !ok {
		return
	}
	began := time.Now()
	select {
	case <-s.Ctx.Done():
	case <-time.After(3 * time.Second):
	}
	second, _ := s.Number("globalTime")
	passed := time.Since(began).Seconds()
	s.Check(abs(second-first-int64(passed)) <= 1, key, fmt.Sprintf("The clock went %d seconds further in %.0f seconds", second-first, passed),
		fmt.Sprintf("The clock went %d seconds further in %.0f seconds", second-first, passed))
	off := time.Until(time.Unix(second, 0)).Round(time.Second)
	s.Report.Facts = append(s.Report.Facts, exercise.Fact{Name: "Clock", Value: fmt.Sprintf("%s UTC, %s away from the clock of the computer that ran the test", time.Unix(second, 0).UTC().Format("2006-01-02 15:04:05"), max(off, -off))})
	v := s.Values("globalTime", "controllerLocalTime", "controllerStandardTimeZone")
	local, ok := v["controllerLocalTime"]
	if !ok {
		return
	}
	apart := local.Int - v["globalTime"].Int
	zone := v["controllerStandardTimeZone"].Int
	s.Check(abs(apart-zone) <= 1 || abs(abs(apart-zone)-3600) <= 1, key, fmt.Sprintf("Local time is %+.2f hours from UTC, which fits the time zone setting", float64(apart)/3600),
		fmt.Sprintf("Local time is %+.2f hours from UTC, and the time zone setting is %+.2f hours", float64(apart)/3600, float64(zone)/3600))
}

func abs(n int64) int64 { return max(n, -n) }
