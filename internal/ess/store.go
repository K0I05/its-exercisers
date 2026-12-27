package ess

import (
	"fmt"

	"github.com/K0I05/its-exercisers/internal/exercise"
	"github.com/K0I05/its-exercisers/internal/snmp"
)

func testText(old snmp.Value) snmp.Value {
	if string(old.Bytes) == "Exerciser test" {
		return snmp.Text("Exerciser test 2")
	}
	return snmp.Text("Exerciser test")
}

// settings changes what the standard lets a center change, each for a
// moment.
func (s *station) settings() {
	s.change("description", "essNtcipSiteDescription", testText)
	s.change("setclock", "globalDaylightSaving", exercise.Same) // it could move the local time
	s.change("setclock", "globalLocalTimeDifferential", exercise.Same)
	for _, row := range s.ends("essPavementSensorIndex") {
		s.change("pavementsettings", "essPavementSensorLocation"+row, testText)
		s.change("pavementsettings", "essPavementType"+row, exercise.Either(3, 5))
		s.change("pavementsettings", "essPavementExposure"+row, exercise.Up(100))
	}
	for _, row := range s.ends("essSubSurfaceSensorIndex") {
		s.change("subsurfacesettings", "essSubSurfaceSensorLocation"+row, testText)
		s.change("subsurfacesettings", "essSubSurfaceType"+row, exercise.Either(4, 3))
		s.change("subsurfacesettings", "essSubSurfaceSensorDepth"+row, exercise.Up(1000))
	}
}

// change tries a setting. One that cannot be set is a failure: the standard
// gives these objects read-write access, which is the least a device offers.
func (s *station) change(key, name string, next func(snmp.Value) snmp.Value) {
	if o, _ := s.MIB.Find(s.OID(name)); !o.Writable {
		return
	}
	before := len(s.Findings(key))
	s.Change(key, name, next)
	for _, f := range s.Findings(key)[before:] {
		if f.Verdict == exercise.NotSupported {
			s.Fail(key, "%s has to be writable. Check that the community name for writing is right", name)
		}
	}
}

// ends gives the first and the last row of a table.
func (s *station) ends(column string) []string {
	var all []string
	s.rows(column, func(row string) { all = append(all, row) })
	if len(all) > 2 {
		return []string{all[0], all[len(all)-1]}
	}
	return all
}

// refusals sends a value that is not allowed, alone and together with one
// that is. SNMP wants both requests refused, and nothing changed.
func (s *station) refusals() {
	const key, wrong, right = "refuse", "globalDaylightSaving", "essNtcipSiteDescription"
	v := s.Values(wrong, right)
	mode, ok := v[wrong]
	if !ok {
		s.Skip(key, "There is no %s to try this with", wrong)
		return
	}
	if !s.Set(s.Var(wrong, mode)).OK() {
		s.Skip(key, "The station does not let %s be set at all, so there is nothing to refuse", wrong)
		return
	}
	const value = 99
	try := func(what string, item int64, vars ...snmp.Var) {
		e := s.Set(vars...)
		switch {
		case e.Err != nil:
			s.Fail(key, "%s got %s", what, e.Outcome())
		case e.OK():
			s.Fail(key, "%s was accepted, though the standard knows only 1, 2 and 3", what)
		case e.Status != snmp.BadValue:
			s.Fail(key, "%s was refused with %s, where badValue belongs", what, e.Outcome())
		case e.Index != item:
			s.Fail(key, "%s was refused, but the error points at item %d and not %d", what, e.Index, item)
		default:
			s.Pass(key, "%s was refused with badValue for item %d", what, item)
		}
	}
	s.Later(wrong, s.Var(wrong, mode))
	try(fmt.Sprintf("Setting %s to %d", wrong, value), 1, s.Var(wrong, snmp.Int(value)))
	undo := 1
	if text, ok := v[right]; ok && s.Set(s.Var(right, text)).OK() {
		s.Later(right, s.Var(right, text))
		undo++
		try(fmt.Sprintf("Setting %s to %d together with a good value for %s", wrong, value, right), 2, s.Var(right, testText(text)), s.Var(wrong, snmp.Int(value)))
		now := s.Values(right)[right]
		s.Check(now.Equal(text), key, "The good value next to it was not stored either, as SNMP asks", fmt.Sprintf("The request was refused, yet %s changed to %s", right, now))
	}
	now := s.Values(wrong)[wrong]
	s.Check(now.Equal(mode), key, wrong+" kept its value", fmt.Sprintf("%s was %s and is now %s", wrong, mode, now))
	s.Undo(undo)
}
