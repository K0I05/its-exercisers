package dms

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/K0I05/its-exercisers/internal/exercise"
	"github.com/K0I05/its-exercisers/internal/mib"
	"github.com/K0I05/its-exercisers/internal/snmp"
)

// Standards names the versions the exerciser can test.
var Standards = map[int]string{1: "NTCIP 1203:1997 (version 1)", 2: "NTCIP 1203 version 02", 3: "NTCIP 1203 version 03"}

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
	for _, x := range opt.Expect {
		if o := objects.Object(base(x.Object)); o == nil {
			return nil, fmt.Errorf("expected values: %s has no object %q", standard, x.Object)
		}
	}
	client, err := snmp.Dial(opt.Address)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	client.Community, client.WriteName, client.Pause = opt.Community, opt.WriteCommunity, opt.Pause
	if opt.Timeout > 0 {
		client.Timeout = opt.Timeout
	}
	run := exercise.NewRun(ctx, client, objects, opt, progress)
	s := &sign{Run: run, facts: facts{version: opt.Version, needs: map[string]bool{}, required: required}, me: client.LocalIP()}
	run.Report.Title, run.Report.Standard = "Message sign", standard
	run.Report.Credit = []string{
		"Based on NTCIP 1203 PRL or RTM. Used by permission. Original text © AASHTO / ITE / NEMA.",
		"Based on NTCIP 1203 TRF. Used by permission. Original text © AASHTO / ITE / NEMA. The logical flow of the test procedures was changed: steps were combined, reordered, left out and added.",
		"Object definitions derived from NTCIP 1201 and NTCIP 1203. Used by permission of AASHTO / ITE / NEMA.",
	}

	run.Client.Test = "Making contact"
	if progress != nil {
		progress("Making contact")
	}
	if e := client.Get(ctx, run.OID("dmsSignType")); e.Err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("no contact with %s: %w. Check the address and port, that the sign is on, and the community name: many signs do not answer at all when that is wrong", opt.Address, e.Err)
	}
	run.Heartbeat = "dmsSignType"

	run.Do("Reading what kind of sign this is", s.identify)
	run.Do("Reading every object", s.walk)
	run.Do("Reading every object by name", s.scalarsInWalk)
	states := make([][]objectState, len(all))
	run.Do("Checking the objects of every requirement", func() {
		done := map[string]objectState{}
		for i, q := range all {
			for _, name := range q.objects {
				x, ok := done[name]
				if !ok {
					x = look(run, name)
					done[name] = x
				}
				states[i] = append(states[i], x)
			}
		}
	})
	run.Do("Checking how requests are answered", s.protocol)
	run.Do("Checking numbers and sizes", s.counts)
	run.Do("Checking fonts", s.fonts)
	run.Do("Checking graphics", s.graphics)
	run.Do("Checking stored messages", s.messages)
	run.Do("Checking the message on the face", s.current)
	run.Do("Checking error reports", s.errors)
	run.Do("Checking brightness readings", s.brightness)
	run.Do("Checking the clock", s.clock)
	run.Do("Checking access settings", s.access)
	expected := []exercise.Result{}
	run.Do("Comparing with the expected values", func() { expected = s.expected() })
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
	run.Do("Looking back at the response times", s.speed)

	report := run.Finish()
	for i, q := range all {
		res := judge(run, s.facts, q, states[i], cases)
		if report.Stopped != "" && res.Verdict != exercise.Fail {
			// What was not reached must not look like a missing object.
			if len(states[i]) < len(q.objects) || q.level > exercise.Read && len(q.objects) == 0 && res.Verdict == exercise.NotTested {
				res.Verdict, res.Why = exercise.NotTested, "The run ended before this was tested."
			}
		} else if report.Stopped != "" && len(states[i]) < len(q.objects) {
			res.Verdict, res.Why = exercise.NotTested, "The run ended before this was tested."
		}
		report.Results = append(report.Results, res)
	}
	report.Results = append(expected, report.Results...)
	return report, nil
}

func base(name string) string { b, _, _ := strings.Cut(name, "."); return b }

// parseRequired reads requirement numbers and the names of user needs.
func parseRequired(names []string, all []requirement) (map[string]bool, error) {
	out := map[string]bool{}
	for _, n := range names {
		known := needs[n] != nil
		for _, q := range all {
			known = known || q.number == n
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

// expected compares the sign with values the person gave.
func (s *sign) expected() []exercise.Result {
	var out []exercise.Result
	for i, x := range s.Opt.Expect {
		name := x.Object
		o := s.MIB.Object(base(name))
		if !strings.Contains(name, ".") && !o.Scalar() {
			name += ".1"
		}
		words := map[string]string{"=": "is", ">=": "is at least", "<=": "is at most"}[x.Op]
		r := exercise.Result{Number: fmt.Sprintf("Yours %d", i+1), Title: fmt.Sprintf("%s %s %s", x.Object, words, x.Value), Need: "Expected by you"}
		v, ok := s.Values(name)[name]
		if !ok {
			r.Verdict, r.Why = exercise.Fail, "The sign does not have "+name+"."
			out = append(out, r)
			continue
		}
		show := o.Show(v)
		r.Readings = []exercise.Reading{{Object: name, Value: show, Allowed: words + " " + x.Value, Exchange: s.SeenIn(s.OID(name))}}
		r.Exchange = r.Readings[0].Exchange
		if meets(o, v, x) {
			r.Verdict, r.Why = exercise.Pass, fmt.Sprintf("The sign gives %s.", show)
		} else {
			r.Verdict, r.Why = exercise.Fail, fmt.Sprintf("The sign gives %s.", show)
			r.Readings[0].Problem = "not what you expected"
		}
		out = append(out, r)
	}
	return out
}

func meets(o *mib.Object, v snmp.Value, x exercise.Expectation) bool {
	if !v.IsNumber() {
		return x.Op == "=" && (strings.Trim(v.String(), `"`) == x.Value || strings.EqualFold(snmp.Hex(v.Bytes), x.Value))
	}
	if o.Enum[v.Int] == x.Value {
		return x.Op == "="
	}
	var want int64
	if _, err := fmt.Sscan(x.Value, &want); err != nil {
		return false
	}
	switch x.Op {
	case ">=":
		return v.Int >= want
	case "<=":
		return v.Int <= want
	}
	return v.Int == want
}
