package exercise

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/K0I05/its-exercisers/internal/mib"
	"github.com/K0I05/its-exercisers/internal/snmp"
)

// Start opens the connection and prepares a run. The report's title, noun,
// standard and credits are for the caller to fill in.
func Start(ctx context.Context, m *mib.MIB, opt Options, progress func(string)) (*Run, error) {
	client, err := snmp.Dial(opt.Address)
	if err != nil {
		return nil, err
	}
	client.Community, client.WriteName, client.Pause = opt.Community, opt.WriteCommunity, opt.Pause
	if opt.Timeout > 0 {
		client.Timeout = opt.Timeout
	}
	return NewRun(ctx, client, m, opt, progress), nil
}

// Contact asks for one object, which from then on tells silence from a lost
// link. Any answer will do, also that there is no such object.
func (r *Run) Contact(object string) error {
	r.Client.Test = "Making contact"
	if r.Progress != nil {
		r.Progress(r.Client.Test)
	}
	if e := r.Client.Get(r.Ctx, r.OID(object)); errors.Is(e.Err, snmp.ErrNoAnswer) || r.Ctx.Err() != nil {
		if r.Ctx.Err() != nil {
			return r.Ctx.Err()
		}
		return fmt.Errorf("no contact with %s: %w. Check the address and port, that the %s is on, and the community name: many %ss do not answer at all when that is wrong", r.Opt.Address, e.Err, r.Report.Noun, r.Report.Noun)
	} else if e.Err != nil {
		return fmt.Errorf("no contact with %s: %w", r.Opt.Address, e.Err)
	}
	r.Heartbeat = object
	return nil
}

// WalkAll reads every object the device has.
func (r *Run) WalkAll(key string) {
	if r.Opt.Quick {
		r.Skip(key, "The walk through every object was switched off")
		return
	}
	steps, problem := r.Walk()
	switch {
	case problem != "":
		r.Fail(key, "Asking for one object after another stopped after %d objects: %s", steps, problem)
	case !r.Walked():
		r.Skip(key, "The walk was cut off after %d objects, the limit that was set. Up to there every object was further on than the one before", steps)
	default:
		r.Pass(key, "Read %d object instances one after another, each further on than the one before, until the %s said there are no more", steps, r.Report.Noun)
	}
}

// ScalarsInWalk checks that whatever answers to its name also turns up in
// the walk.
func (r *Run) ScalarsInWalk(key string) {
	if !r.Walked() {
		return
	}
	var names, hidden []string
	for _, o := range r.MIB.Objects {
		if o.Scalar() {
			names = append(names, o.Name)
		}
	}
	for n := range r.Values(names...) {
		if len(r.Column(n, 1)) == 0 {
			hidden = append(hidden, n)
		}
	}
	slices.Sort(hidden)
	if len(hidden) > 0 {
		r.gaps = true
		r.Fail(key, "The walk skipped objects that can be read by name: %s", List(hidden))
	}
}

// Protocol checks how the device deals with requests in general.
func (r *Run) Protocol(key string, unknown snmp.OID, names ...string) {
	known := r.OID(names[0])
	e := r.Client.Get(r.Ctx, known, unknown)
	switch {
	case e.Err != nil:
		r.Fail(key, "A request for an object that does not exist got %s", e.Outcome())
	case e.Status == snmp.NoSuchName && e.Index == 2:
		r.Pass(key, "An object that does not exist is refused with noSuchName, and the error points at the right one")
	case e.Status == snmp.NoError:
		r.Fail(key, "The %s gave a value (%s) for an object that does not exist", r.Report.Noun, e.Received[1].Value)
	default:
		r.Fail(key, "An object that does not exist got %s, where SNMP asks for noSuchName for item 2", e.Outcome())
	}
	// Values that stay the same, asked for one by one, together, and
	// together in the opposite order.
	single := r.Values(names...)
	names = nil
	for n := range single {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, how := range []string{"together", "in the opposite order"} {
		e := r.Get(names...)
		if !e.OK() {
			r.Fail(key, "Reading %d objects %s got %s, though each can be read by itself", len(names), how, e.Outcome())
			break
		}
		for i, n := range names {
			if !e.Received[i].Value.Equal(single[n]) {
				r.Fail(key, "%s is %s when read %s, and %s by itself", n, e.Received[i].Value, how, single[n])
			}
		}
		slices.Reverse(names)
	}
	if !r.Failed(key) {
		r.Pass(key, "%d objects from different parts of the standard give the same values one by one, together, and in the opposite order", len(names))
	}
}

// Speed looks back at how fast every answer came. The standard asks for one
// second.
func (r *Run) Speed(key string) {
	var slow, answered, again int
	var worst, total time.Duration
	for _, e := range r.Report.Exchanges {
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
	r.Report.Facts = append(r.Report.Facts, Fact{Name: "Response time", Value: text})
	if again > 0 {
		r.Report.Facts = append(r.Report.Facts, Fact{Name: "Asked again", Value: fmt.Sprintf("%d requests got no answer the first time", again)})
	}
	if slow > 0 {
		r.Fail(key, "%d of %d answers took longer than the 1 second the standard allows, the slowest %d ms. A slow connection counts in this too", slow, answered, worst.Milliseconds())
	} else {
		r.Pass(key, "Every answer came within the 1 second the standard allows, the slowest in %d ms", worst.Milliseconds())
	}
}

// CheckExpectations refuses expected values that no device could meet, such
// as a word for a number.
func CheckExpectations(m *mib.MIB, standard string, all []Expectation) error {
	for _, x := range all {
		o := m.Object(base(x.Object))
		if o == nil {
			return fmt.Errorf("expected values: %s has no object %q", standard, x.Object)
		}
		if o.Type == "octets" || o.Type == "oid" || o.Type == "ipaddress" || o.Type == "opaque" {
			if x.Op != "=" {
				return fmt.Errorf("expected values: %s is not a number, so only = can be used", x.Object)
			}
			continue
		}
		if _, err := strconv.ParseInt(x.Value, 10, 64); err == nil {
			continue
		}
		if o.Enum == nil {
			return fmt.Errorf("expected values: %s needs a whole number, not %q%s", x.Object, x.Value, o.Hint())
		}
		if !slices.Contains(slices.Collect(maps.Values(o.Enum)), x.Value) {
			return fmt.Errorf("expected values: %q is not a value of %s; it can be %s", x.Value, x.Object, o.Allowed())
		}
	}
	return nil
}

func base(name string) string { b, _, _ := strings.Cut(name, "."); return b }

// Expected compares the device with values the person gave.
func (r *Run) Expected() (out []Result) {
	r.Do("Comparing with the expected values", func() {
		for i, x := range r.Opt.Expect {
			out = append(out, r.expected(i+1, x))
		}
	})
	return out
}

func (r *Run) expected(n int, x Expectation) Result {
	name := x.Object
	o := r.MIB.Object(base(name))
	if !strings.Contains(name, ".") && !o.Scalar() {
		name += ".1"
	}
	words := map[string]string{"=": "is", ">=": "is at least", "<=": "is at most"}[x.Op]
	res := Result{Number: fmt.Sprintf("Yours %d", n), Title: fmt.Sprintf("%s %s %s", x.Object, words, x.Value), Need: "Expected by you"}
	v, ok := r.Values(name)[name]
	if !ok {
		res.Verdict, res.Why = Fail, fmt.Sprintf("The %s does not have %s.", r.Report.Noun, name)
		return res
	}
	show := o.Show(v)
	res.Readings = []Reading{{Object: name, Value: show, Allowed: words + " " + x.Value, Exchange: r.SeenIn(r.OID(name))}}
	res.Exchange = res.Readings[0].Exchange
	res.Verdict, res.Why = Pass, fmt.Sprintf("The %s gives %s.", r.Report.Noun, show)
	if !meets(o, v, x) {
		res.Verdict, res.Readings[0].Problem = Fail, "not what you expected"
	}
	return res
}

func meets(o *mib.Object, v snmp.Value, x Expectation) bool {
	if !v.IsNumber() {
		return x.Op == "=" && (strings.Trim(v.String(), `"`) == x.Value || strings.EqualFold(snmp.Hex(v.Bytes), x.Value))
	}
	if o.Enum[v.Int] == x.Value {
		return x.Op == "="
	}
	want, err := strconv.ParseInt(x.Value, 10, 64)
	if err != nil {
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

// Change writes a new value, reads it back, and puts the old one back.
func (r *Run) Change(keys, name string, next func(old snmp.Value) snmp.Value) {
	old, ok := r.Values(name)[name]
	if !ok {
		return
	}
	value := next(old)
	how := "Changed"
	if value.Equal(old) {
		how = "Wrote the same value to"
	}
	o := r.MIB.Object(strings.SplitN(name, ".", 2)[0])
	r.Later(name, r.Var(name, old))
	if e := r.Set(r.Var(name, value)); !e.OK() {
		r.Drop()
		r.Reject(keys, "The %s does not let %s be set to %s (%s)", r.Report.Noun, name, o.Show(value), e.Outcome())
		return
	}
	now, _ := r.Values(name)[name]
	if now.Equal(value) {
		r.Pass(keys, "%s %s (%s to %s), read it back, and put the old value back", how, name, o.Show(old), o.Show(value))
	} else {
		r.Fail(keys, "Set %s to %s without an error, but it reads %s", name, o.Show(value), o.Show(now))
	}
	r.Set(r.Var(name, old))
	if back, _ := r.Values(name)[name]; back.Equal(old) {
		r.Drop()
	}
}

func Same(v snmp.Value) snmp.Value { return v }

func Up(most int64) func(snmp.Value) snmp.Value {
	return func(v snmp.Value) snmp.Value {
		if v.Int < most {
			return snmp.Int(v.Int + 1)
		}
		return snmp.Int(v.Int - 1)
	}
}

func Either(a, b int64) func(snmp.Value) snmp.Value {
	return func(v snmp.Value) snmp.Value {
		if v.Int == a {
			return snmp.Int(b)
		}
		return snmp.Int(a)
	}
}

// ClockRuns checks that time passes at the device as it does here, and
// notes how far apart the two clocks are.
func (r *Run) ClockRuns(key string) (apart time.Duration, ok bool) {
	first, ok := r.Number("globalTime")
	if !ok {
		return 0, false
	}
	began := time.Now()
	select {
	case <-r.Ctx.Done():
	case <-time.After(3 * time.Second):
	}
	second, _ := r.Number("globalTime")
	passed := time.Since(began).Seconds()
	text := fmt.Sprintf("The clock went %d seconds further in %.0f seconds", second-first, passed)
	went := second - first - int64(passed)
	r.Check(went >= -1 && went <= 1, key, text, text)
	apart = time.Until(time.Unix(second, 0)).Round(time.Second).Abs()
	r.Report.Facts = append(r.Report.Facts, Fact{Name: "Clock", Value: fmt.Sprintf("%s UTC, %s away from the clock of the computer that ran the test", time.Unix(second, 0).UTC().Format("2006-01-02 15:04:05"), apart)})
	return apart, true
}

// SetClock writes the time the device has, so that nothing changes.
func (r *Run) SetClock(key string) {
	was, ok := r.Number("globalTime")
	if !ok {
		return
	}
	e := r.Set(r.Var("globalTime", snmp.Counter(was)))
	if !e.OK() {
		r.Fail(key, "Setting the clock to the time it already has got %s", e.Outcome())
		return
	}
	now, _ := r.Number("globalTime")
	r.Check(now >= was && now <= was+3, key, "The clock can be set (to the time it already had)", fmt.Sprintf("The clock was set to %d, and reads %d right after", was, now))
}

// Modules puts the make, model and version of the device's parts in the
// report.
func (r *Run) Modules() {
	for _, m := range r.Column("moduleMake", 4) {
		row := m.Index.String()
		w := r.Values("moduleModel."+row, "moduleVersion."+row)
		text := func(x snmp.Value) string { return strings.Trim(x.String(), `"`) }
		r.Report.Facts = append(r.Report.Facts, Fact{Name: "Module " + row, Value: strings.TrimSpace(text(m.Value) + " " + text(w["moduleModel."+row]) + ", version " + text(w["moduleVersion."+row]))})
	}
}
