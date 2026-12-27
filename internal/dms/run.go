package dms

import (
	"context"
	"fmt"
	"time"

	"github.com/K0I05/its-exercisers/internal/exercise"
	"github.com/K0I05/its-exercisers/internal/mib"
)

// Standards names the versions the exerciser can test.
var Standards = map[int]string{1: "NTCIP 1203:1997 (version 1)", 2: "NTCIP 1203 version 02", 3: "NTCIP 1203 version 03"}

var notes = []string{
	"Numbers such as 3.5.1.1.1 are requirement numbers of the standard, and numbers such as C.3.1.1 its own test cases. Version 1 has no numbered requirements; there the number is the section of its conformance group. The test cases are those of version 03, also for the older versions, which have none of their own.",
}

var limits = []string{
	"It sees what the sign says, not what the sign does. Whether the right pixels light up, whether values match the real size of the sign, and whether faults are noticed needs a person.",
	"A choice in the standard, such as one of several ways to color text, is reported way by way. Whether the sign offers enough of them is for your specification to say.",
}

// Test runs the exerciser against a message sign.
func Test(ctx context.Context, opt exercise.Options, progress func(string)) (*exercise.Report, error) {
	standard, ok := Standards[opt.Version]
	if !ok {
		return nil, fmt.Errorf("there is no version %d of the message sign standard here; choose 1, 2 or 3", opt.Version)
	}
	objects, err := mib.Load(fmt.Sprintf("1203v%d", opt.Version))
	if err != nil {
		return nil, err
	}
	all, err := requirements(opt.Version)
	if err != nil {
		return nil, err
	}
	cases, err := standardCases()
	if err != nil {
		return nil, err
	}
	required, err := parseRequired(opt.Require, all)
	if err != nil {
		return nil, err
	}
	if err := exercise.CheckExpectations(objects, standard, opt.Expect); err != nil {
		return nil, err
	}
	run, err := exercise.Start(ctx, objects, opt, progress)
	if err != nil {
		return nil, err
	}
	defer run.Client.Close()
	run.RowCounts = countOf
	s := &sign{Run: run, facts: facts{version: opt.Version, needs: map[string]bool{}, required: required}, me: run.Client.LocalIP()}
	run.Report.Title, run.Report.Noun, run.Report.Standard = "Message sign", "sign", standard
	run.Report.Credit = []string{
		"Based on NTCIP 1203 PRL or RTM. Used by permission. Original text © AASHTO / ITE / NEMA.",
		"Based on NTCIP 1203 TRF. Used by permission. Original text © AASHTO / ITE / NEMA. The logical flow of the test procedures was changed: steps were combined, reordered, left out and added.",
		"Object definitions derived from NTCIP 1201 and NTCIP 1203. Used by permission of AASHTO / ITE / NEMA.",
	}

	run.Report.Notes, run.Report.Limits = notes, limits
	if err := run.Contact("dmsSignType"); err != nil {
		return nil, err
	}

	run.Do("Reading what kind of sign this is", s.identify)
	run.Do("Reading every object", func() { run.WalkAll("3.4.1.3") })
	run.Do("Reading every object by name", func() { run.ScalarsInWalk("3.4.1.3") })
	states := run.Look(all)
	run.Do("Checking how requests are answered", func() {
		run.Protocol("3.4.1.1", objects.Object("dmsSignType").OID[:9].Append(3, 250, 1, 0),
			"dmsSignType", "dmsBeaconType", "dmsSignHeight", "dmsSignWidth", "vmsSignHeightPixels", "numFonts", "dmsNumPermanentMsg", "dmsMaxChangeableMsg", "globalMaxModules")
	})
	run.Do("Checking numbers and sizes", s.counts)
	run.Do("Checking fonts", s.fonts)
	run.Do("Checking graphics", s.graphics)
	run.Do("Checking stored messages", s.messages)
	run.Do("Checking the message on the face", s.current)
	run.Do("Checking error reports", s.errors)
	run.Do("Checking brightness readings", s.brightness)
	run.Do("Checking the clock", s.clock)
	run.Do("Checking access settings", s.access)
	expected := run.Expected()
	if opt.Level >= exercise.Store {
		run.Do("Storing test messages", s.store)
		run.Do("Storing a test font and graphic", s.uploads)
		run.Do("Changing settings and putting them back", s.settings)
		run.Do("Setting the clock", s.setClock)
		run.Do("Storing a test schedule", s.scheduleTest)
	}
	if opt.Level >= exercise.Display {
		run.Do("Showing test messages", s.display)
		run.Do("Changing the brightness", s.brighten)
		run.Do("Running the sign's own tests", s.selfTests)
	}
	if opt.Level >= exercise.Store {
		// Whatever is on the face goes back first, so that the test message
		// is not deleted while it is shown. This also runs after a stop.
		last, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		run.Restore(last)
		cancel()
		run.Do("Deleting the test message", s.release)
	}
	run.Do("Looking back at the response times", func() { run.Speed("3.4.1.1") })

	report := run.Results(all, states, s.facts.need, cases)
	report.Results = append(expected, report.Results...)
	return report, nil
}

// parseRequired reads requirement numbers and the names of user needs.
func parseRequired(names []string, all []exercise.Requirement) (map[string]bool, error) {
	out := map[string]bool{}
	for _, n := range names {
		known := needs[n] != nil
		for _, q := range all {
			known = known || q.Number == n
		}
		if !known {
			return nil, fmt.Errorf("%q is not a requirement number of this version, nor one of the names in the manual", n)
		}
		out[n] = true
	}
	return out, nil
}

// access looks at the community name settings, which only the administrator's
// community name gives access to.
func (s *sign) access() {
	const key = "3.4.4.1"
	if s.Opt.AdminCommunity != "" {
		was := s.Client.Community
		s.Client.Community = s.Opt.AdminCommunity
		defer func() { s.Client.Community = was }()
	}
	v := s.Values("communityNamesMax", "communityNameAdmin")
	n, ok := v["communityNamesMax"]
	switch {
	case ok:
		s.Pass(key, "The sign keeps up to %d community names", n.Int)
	case s.Opt.AdminCommunity == "":
		s.Skip(key, "The sign does not show its access settings with this community name, which is right unless it is the administrator's. Give that one to test this")
	default:
		s.Fail(key, "The sign does not give communityNamesMax, even with the administrator's community name")
	}
}
