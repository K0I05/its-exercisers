// Package ess tests environmental sensor stations, the weather stations
// beside a road, against NTCIP 1204 version 1.
package ess

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/K0I05/its-exercisers/internal/exercise"
	"github.com/K0I05/its-exercisers/internal/mib"
	"github.com/K0I05/its-exercisers/internal/snmp"
)

//go:embed data/*.tsv
var data embed.FS

const standard = "NTCIP 1204:1998 (version 1)"

// rowCounts says which object holds the number of rows of a table.
var rowCounts = map[string]string{
	"essTemperatureSensorIndex": "essNumTemperatureSensors", "essPavementSensorIndex": "numEssPavementSensors",
	"essSubSurfaceSensorIndex": "numEssSubSurfaceSensors", "essPavementTreatmentIndex": "numEssTreatments",
	"moduleNumber": "globalMaxModules", "timeBaseScheduleNumber": "maxTimeBaseScheduleEntries", "dayPlanNumber": "maxDayPlans",
	"eventConfigID": "maxEventLogConfigs", "eventClassNumber": "maxEventClasses",
}

// station is what the tests share about the station under test.
type station struct {
	*exercise.Run
	mobile, staffed bool
	measured        map[string]bool     // objects that hold what a sensor says
	speaks          map[string]bool     // those of them with a reading
	silent          map[string][]string // the instances without one
	required        map[string]bool     // what the person requires
}

// Test runs the exerciser against a weather station.
func Test(ctx context.Context, opt exercise.Options, progress func(string)) (*exercise.Report, error) {
	if opt.Version != 1 {
		return nil, fmt.Errorf("for weather stations there is only version 1 of the standard here, not version %d", opt.Version)
	}
	if opt.Level > exercise.Store {
		return nil, errors.New("a weather station shows nothing to drivers, so the test goes no further than storing settings")
	}
	all, err := requirements()
	if err != nil {
		return nil, err
	}
	s := &station{measured: map[string]bool{}, speaks: map[string]bool{}, silent: map[string][]string{}, required: map[string]bool{}}
	for _, n := range opt.Require {
		if !slices.ContainsFunc(all, func(q exercise.Requirement) bool { return q.Number == n || q.Keys[0] == n }) {
			return nil, fmt.Errorf("%q is not a section of this standard, nor one of the names in the manual", n)
		}
		s.required[n] = true
	}
	amended, err := s.load("1204v1")
	if err != nil {
		return nil, err
	}
	first, err := s.load("1204v1first")
	if err != nil {
		return nil, err
	}
	if err := exercise.CheckExpectations(amended, standard, opt.Expect); err != nil {
		return nil, err
	}
	if s.Run, err = exercise.Start(ctx, amended, opt, progress); err != nil {
		return nil, err
	}
	defer s.Client.Close()
	s.RowCounts, s.PartsAllowed = rowCounts, true
	r := s.Report
	r.Title, r.Noun, r.Standard = "Weather station", "station", standard
	r.Credit = []string{
		"Based on the conformance groups of NTCIP 1204:1998. Used by permission. Original text © AASHTO / ITE / NEMA. The standard has no test procedures of its own for this version; those used here were written for this program.",
		"Object definitions derived from NTCIP 1201 and NTCIP 1204. Used by permission of AASHTO / ITE / NEMA.",
	}
	r.Notes = []string{
		"Version 1 has no numbered requirements. The number is the section of its conformance group; 1201 stands for the groups that NTCIP 1201 shares between all kinds of devices.",
		"The groups build on each other, so an object can count in several of them. A station that has only part of an optional group does not support that group, which is no failure: the standard lets a station have more objects than its groups need.",
		"Some checks compare readings with each other, such as the average wind with the strongest gust. A contradiction only counts as a failure when it is still there two seconds later.",
	}
	r.Limits = []string{
		"It sees what the station says, not the weather. Whether a reading is right needs a reference instrument beside the sensor, and whether a fault is noticed needs a person who can cause one.",
		"A group whose every reading is the value for a missing reading is not tested, because nothing is known about its sensors.",
	}
	if err := s.Contact("essTypeofStation"); err != nil {
		return nil, err
	}

	s.Do("Reading what kind of station this is", func() { s.identify(first) })
	s.Do("Reading every object", func() { s.WalkAll("walk") })
	s.Do("Reading every object by name", func() { s.ScalarsInWalk("walk") })
	states := s.Look(all)
	s.Do("Looking for missing readings", s.sense)
	s.Do("Checking how requests are answered", func() {
		s.Protocol("exchange", s.MIB.Object("essTypeofStation").OID[:10].Append(250, 1, 0),
			"essTypeofStation", "essNtcipCategory", "essNtcipSiteDescription", "essReferenceHeight", "essPressureHeight", "essWindSensorHeight", "essNumTemperatureSensors", "numEssPavementSensors", "globalMaxModules")
	})
	s.Do("Checking the clock", s.clock)
	for _, step := range []struct {
		name string
		do   func()
	}{
		{"Checking the description of the station", s.configuration}, {"Checking wind readings", s.wind},
		{"Checking temperature and humidity", s.temperature}, {"Checking precipitation", s.precipitation},
		{"Checking visibility", s.visibility}, {"Checking pavement sensors", s.pavement},
		{"Checking sub-surface sensors", s.subsurface}, {"Checking pavement treatment", s.treatment}, {"Checking the vehicle", s.vehicle},
	} {
		s.Do(step.name, step.do)
	}
	expected := s.Expected()
	if opt.Level >= exercise.Store {
		s.Do("Changing settings and putting them back", s.settings)
		s.Do("Setting the clock", func() { s.SetClock("setclock") })
		s.Do("Sending wrong values", s.refusals)
		last, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		s.Restore(last)
		cancel()
	}
	s.Do("Looking back at the response times", func() { s.Speed("exchange") })

	report := s.Results(all, states, s.need, nil)
	for i, q := range all {
		s.withoutReadings(q, &report.Results[i])
	}
	report.Results = append(expected, report.Results...)
	return report, nil
}

func requirements() ([]exercise.Requirement, error) {
	rows, err := exercise.ReadTable(data, "groups1998.tsv", 7)
	if err != nil {
		return nil, err
	}
	var out []exercise.Requirement
	for _, f := range rows {
		level, err := exercise.ParseLevel(f[3])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f[1], err)
		}
		out = append(out, exercise.Requirement{Number: f[0], Title: f[1], Rule: f[2], Level: level, Objects: strings.Fields(f[4]), Note: f[5], Keys: []string{f[6]}})
	}
	return out, nil
}

// load reads an object table and adds the units and the values that stand
// for a missing reading, which the standard gives in its text only.
func (s *station) load(name string) (*mib.MIB, error) {
	m, err := mib.Load(name)
	if err != nil {
		return nil, err
	}
	rows, err := exercise.ReadTable(data, "units.tsv", 5)
	if err != nil {
		return nil, err
	}
	for _, f := range rows {
		o := m.Object(f[0])
		if o == nil {
			return nil, fmt.Errorf("units: no object %s in %s", f[0], name)
		}
		if f[1] != "" {
			n, err := strconv.ParseInt(f[1], 10, 64)
			if err != nil {
				return nil, fmt.Errorf("units of %s: %w", f[0], err)
			}
			o.Missing = &n
		}
		if o.Unit = f[3]; o.Unit != "" {
			if o.Divisor, err = strconv.ParseFloat(f[2], 64); err != nil {
				return nil, fmt.Errorf("units of %s: %w", f[0], err)
			}
		}
		s.measured[f[0]] = f[4] == "measured"
	}
	return m, nil
}

var conditionWords = map[string]string{
	"mobile": "stations on a vehicle", "staffed": "stations with an observer",
	"pavement": "stations with pavement sensors", "subsurface": "stations with sub-surface sensors",
}

func (s *station) is(condition string) bool {
	switch condition {
	case "mobile":
		return s.mobile
	case "staffed":
		return s.staffed
	case "pavement":
		return s.SeenNumber("numEssPavementSensors") > 0
	case "subsurface":
		return s.SeenNumber("numEssSubSurfaceSensors") > 0
	}
	panic("unknown condition " + condition)
}

// need works out whether a requirement is mandatory for this station.
func (s *station) need(q exercise.Requirement) exercise.Need {
	if s.required[q.Number] || s.required[q.Keys[0]] {
		return exercise.Need{Words: "Required by you", Mandatory: true, Applies: true}
	}
	condition, must, has := strings.Cut(q.Rule, ":")
	if !has {
		condition, must = "", q.Rule
	}
	n := exercise.Need{Words: map[string]string{"M": "Mandatory", "O": "Optional"}[must], Mandatory: must == "M", Applies: true}
	if has {
		n.Words += " for " + conditionWords[condition]
		n.Applies = s.is(condition)
		n.Mandatory = n.Mandatory && n.Applies
	}
	return n
}

// sense notes which sensors give something and which give the value for a
// missing reading.
func (s *station) sense() {
	for name, measured := range s.measured {
		o := s.MIB.Object(name)
		if !measured || o.Missing == nil {
			continue
		}
		note := func(instance string, v snmp.Value) {
			if v.Int == *o.Missing {
				s.silent[name] = append(s.silent[name], instance)
			} else {
				s.speaks[name] = true
			}
		}
		if o.Scalar() {
			if v, ok := s.Seen(name); ok {
				note(name, v)
			}
			continue
		}
		limit := 0
		if !s.Walked() {
			limit = 5
		}
		for _, row := range s.Column(name, limit) {
			note(name+"."+row.Index.String(), row.Value)
		}
	}
}

// withoutReadings changes the result of a group that gives no readings at
// all: it is there, but nothing about it was checked.
func (s *station) withoutReadings(q exercise.Requirement, res *exercise.Result) {
	if res.Verdict != exercise.Pass {
		return
	}
	speaks, silent := false, []string{}
	for _, name := range q.Objects {
		name = strings.TrimLeft(name, "?!")
		speaks = speaks || s.speaks[name]
		silent = append(silent, s.silent[name]...)
	}
	switch {
	case len(silent) == 0:
	case speaks:
		res.Why += " No reading at the moment from " + exercise.List(silent) + "."
	default:
		res.Verdict = exercise.NotTested
		res.Why = "The objects are there, but every one of them gives the value for a missing reading, so there is nothing to check. Is a sensor connected?"
	}
}
