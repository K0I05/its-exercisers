// Package exercise runs tests against a device and works out a result for
// every requirement. It knows about SNMP and object tables, not about any
// particular kind of device.
package exercise

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/K0I05/its-exercisers/internal/mib"
	"github.com/K0I05/its-exercisers/internal/snmp"
)

// Verdict is the result for a requirement.
type Verdict string

const (
	Pass          Verdict = "Pass"
	Fail          Verdict = "Fail"
	NotSupported  Verdict = "Not supported"
	NotTested     Verdict = "Not tested"
	NotApplicable Verdict = "Not applicable"
)

// Verdicts lists them in the order a report shows them.
var Verdicts = []Verdict{Pass, Fail, NotSupported, NotTested, NotApplicable}

// Level is how far a test goes.
type Level int

const (
	Read    Level = iota // only reads
	Store                // writes, but what the device shows does not change
	Display              // changes what the device shows, for a moment
	Person               // needs someone at the device, or could do harm
)

// ParseLevel reads the word used in the requirement tables.
func ParseLevel(s string) (Level, error) {
	for i, n := range []string{"read", "store", "display", "person"} {
		if s == n {
			return Level(i), nil
		}
	}
	return 0, fmt.Errorf("unknown level %q", s)
}

// Options are the choices of the person who runs the test.
type Options struct {
	Device         string // kind of device, "dms" or "ess"
	Version        int
	Address        string // host:port
	Community      string
	WriteCommunity string
	AdminCommunity string
	Level          Level // Read, Store or Display
	Quick          bool  // skip the walk through every object
	WalkLimit      int
	Timeout        time.Duration
	Pause          time.Duration
	Slot           int      // message number to use for tests, 0 to look for an empty one
	Require        []string // optional requirements this device must meet
	Expect         []Expectation
}

// Expectation is a value the person expects, from the specification or from
// looking at the real device.
type Expectation struct {
	Object string // with an index when it is in a table
	Op     string // = or >= or <=
	Value  string
}

// Reading is one value the device gave, as shown in the report.
type Reading struct {
	Object   string // with its index
	Value    string
	Allowed  string
	Problem  string // empty when the value is fine
	Exchange int
}

// Finding is what one test found out about requirements.
type Finding struct {
	Verdict  Verdict
	Text     string
	Exchange int // the last exchange before the finding
}

// Result is the outcome for one requirement.
type Result struct {
	Number   string
	Title    string
	Need     string // Mandatory, Optional, or a condition in words
	Verdict  Verdict
	Why      string
	Cases    string // the standard's own test cases
	Level    Level
	Readings []Reading
	Exchange int // where to look in the list of exchanges, 0 for nowhere
}

// ObjectResult is what is known about one object type.
type ObjectResult struct {
	Name, OID, Access string
	State             string // Present, Missing, Empty table, Not read
	Instances         int
	Example           string
	Allowed           string
	Problem           string
}

// Fact is a line about the device for the front of the report.
type Fact struct{ Name, Value string }

// Report is everything about one run.
type Report struct {
	Title     string // "Message sign"
	Noun      string // what to call the device in a sentence: "sign"
	Standard  string
	Credit    []string
	Notes     []string // how to read results of this kind of device
	Limits    []string // what a test of this kind of device cannot tell
	Options   Options
	Started   time.Time
	Finished  time.Time
	Facts     []Fact
	Results   []Result
	Objects   []ObjectResult
	Unknown   []Reading // instances the standard does not define
	Exchanges []*snmp.Exchange
	MIB       *mib.MIB
	Stopped   string   // why the run ended early, empty when it did not
	Warnings  []string // things the person must know, such as a value that could not be put back
}

// Count gives the number of results with a verdict.
func (r *Report) Count(v Verdict) int {
	n := 0
	for _, x := range r.Results {
		if x.Verdict == v {
			n++
		}
	}
	return n
}

// ErrLost ends a run when the device stops answering altogether.
var ErrLost = errors.New("the device stopped answering")

// Run is a test in progress.
type Run struct {
	Ctx       context.Context
	Client    *snmp.Client
	MIB       *mib.MIB
	Opt       Options
	Report    *Report
	Progress  func(string)
	Heartbeat string // an object every device has, to tell silence from a lost link

	// RowCounts says which object holds the number of rows of a table, by
	// the table's first index.
	RowCounts map[string]string
	// PartsAllowed means that a device may have some objects of an optional
	// group without claiming the group.
	PartsAllowed bool

	findings map[string][]Finding
	values   map[string]snmp.Value // every instance seen, by identifier
	seenIn   map[string]int        // the exchange it was last seen in
	walked   bool                  // values holds everything the device has
	order    []snmp.OID            // instances in the order the walk met them
	gaps     bool                  // the walk is known to have missed something
	undo     []undo
	lost     bool
}

type undo struct {
	what string
	vars []snmp.Var
}

// NewRun prepares a run and starts recording.
func NewRun(ctx context.Context, c *snmp.Client, m *mib.MIB, opt Options, progress func(string)) *Run {
	r := &Run{Ctx: ctx, Client: c, MIB: m, Opt: opt, Progress: progress,
		Report:   &Report{Options: opt, Started: time.Now(), MIB: m},
		findings: map[string][]Finding{}, values: map[string]snmp.Value{}, seenIn: map[string]int{}}
	c.Record = func(e *snmp.Exchange) {
		r.Report.Exchanges = append(r.Report.Exchanges, e)
		if e.OK() && e.Op != "SET" {
			for _, v := range e.Received {
				r.values[v.OID.String()], r.seenIn[v.OID.String()] = v.Value, e.Number
			}
		}
	}
	return r
}

type stop struct{ error }

// Do runs one step. A step that finds the link gone, or the person pressing
// stop, ends the run; Do then reports false and skips every later step.
func (r *Run) Do(name string, step func()) (ok bool) {
	if r.lost {
		return false
	}
	r.Client.Test = name
	if r.Progress != nil {
		r.Progress(name)
	}
	defer func() {
		if p := recover(); p != nil {
			s, mine := p.(stop)
			if !mine {
				panic(p)
			}
			r.lost, ok = true, false
			r.Report.Stopped = fmt.Sprintf("%s, during: %s", s.error, name)
			if errors.Is(s.error, context.Canceled) {
				r.Report.Stopped = "stopped by hand, during: " + name
			}
		}
	}()
	step()
	return true
}

// alive ends the run when nothing answers any more.
func (r *Run) alive(e *snmp.Exchange) *snmp.Exchange {
	if err := r.Ctx.Err(); err != nil {
		panic(stop{err})
	}
	if errors.Is(e.Err, snmp.ErrNoAnswer) && r.Heartbeat != "" {
		if h := r.Client.Get(r.Ctx, r.OID(r.Heartbeat)); errors.Is(h.Err, snmp.ErrNoAnswer) {
			panic(stop{ErrLost})
		}
	}
	return e
}

// OID turns "dmsSignType", "dmsSignType.0" or "fontName.3" into an instance.
func (r *Run) OID(name string) snmp.OID {
	base, index, has := strings.Cut(name, ".")
	o := r.MIB.Object(base)
	if o == nil {
		panic("no object " + base)
	}
	if !has {
		return o.OID.Append(0)
	}
	i, err := snmp.ParseOID("1.0." + index)
	if err != nil {
		panic(err)
	}
	return o.OID.Append(i[2:]...)
}

// Has reports whether this version of the standard has the object.
func (r *Run) Has(name string) bool {
	base, _, _ := strings.Cut(name, ".")
	return r.MIB.Object(base) != nil
}

// Var pairs an instance with a value to write.
func (r *Run) Var(name string, v snmp.Value) snmp.Var { return snmp.Var{OID: r.OID(name), Value: v} }

// Get reads instances in one request, whatever comes of it.
func (r *Run) Get(names ...string) *snmp.Exchange {
	oids := make([]snmp.OID, len(names))
	for i, n := range names {
		oids[i] = r.OID(n)
	}
	return r.alive(r.Client.Get(r.Ctx, oids...))
}

// Set writes values in one request.
func (r *Run) Set(vars ...snmp.Var) *snmp.Exchange { return r.alive(r.Client.Set(r.Ctx, vars...)) }

// Values reads instances and leaves out the ones the device does not have.
func (r *Run) Values(names ...string) map[string]snmp.Value {
	out := map[string]snmp.Value{}
	var left []string
	for _, n := range names {
		if r.Has(n) {
			left = append(left, n)
		}
	}
	for len(left) > 0 {
		group := left[:min(len(left), 10)]
		e := r.Get(group...)
		if e.OK() {
			for i, n := range group {
				out[n] = e.Received[i].Value
			}
			left = left[len(group):]
			continue
		}
		if e.Err == nil && e.Status == snmp.NoSuchName && e.Index > 0 {
			i := int(e.Index) - 1
			left = append(append([]string{}, group[:i]...), left[i+1:]...)
			continue
		}
		// Anything else, such as tooBig: one at a time.
		for _, n := range group {
			if e := r.Get(n); e.OK() {
				out[n] = e.Received[0].Value
			}
		}
		left = left[len(group):]
	}
	return out
}

// Number reads one number.
func (r *Run) Number(name string) (int64, bool) {
	v, ok := r.Values(name)[name]
	return v.Int, ok && v.IsNumber()
}

// Seen gives the last value read for an instance without asking again.
func (r *Run) Seen(name string) (snmp.Value, bool) {
	if !r.Has(name) {
		return snmp.Value{}, false
	}
	v, ok := r.values[r.OID(name).String()]
	return v, ok
}

// SeenNumber is Seen for a number, 0 when there is none.
func (r *Run) SeenNumber(name string) int64 {
	v, _ := r.Seen(name)
	return v.Int
}

// Row is one row of a table column.
type Row struct {
	Index snmp.OID
	Value snmp.Value
}

// Column gives rows of a table column: from the walk when there was one, by
// asking for the next row until limit otherwise.
func (r *Run) Column(name string, limit int) []Row {
	return r.rows(name, nil, limit)
}

// ColumnUnder gives the rows of a column whose index starts with some
// numbers. The rows have their whole index.
func (r *Run) ColumnUnder(name string, index snmp.OID) []Row { return r.rows(name, index, 0) }

func (r *Run) rows(name string, index snmp.OID, limit int) []Row {
	o := r.MIB.Object(name)
	if o == nil {
		return nil
	}
	under := o.OID.Append(index...)
	var rows []Row
	if r.walked {
		from := sort.Search(len(r.order), func(i int) bool { return r.order[i].Compare(under) >= 0 })
		for _, oid := range r.order[from:] {
			if !oid.HasPrefix(under) {
				break
			}
			rows = append(rows, Row{oid[len(o.OID):], r.values[oid.String()]})
			if limit > 0 && len(rows) == limit {
				break
			}
		}
		// One mistake in the walk should not look like many missing tables.
		if len(rows) > 0 || !r.gaps {
			return rows
		}
	}
	at := under
	for limit <= 0 || len(rows) < limit {
		e := r.alive(r.Client.Next(r.Ctx, at))
		if !e.OK() || !e.Received[0].OID.HasPrefix(under) || e.Received[0].OID.Compare(at) <= 0 {
			break
		}
		at = e.Received[0].OID
		rows = append(rows, Row{at[len(o.OID):], e.Received[0].Value})
	}
	return rows
}

// Walked reports whether every object of the device has been read.
func (r *Run) Walked() bool { return r.walked }

// Walk reads everything with GETNEXT, starting before the first object. The
// text says why it ended early, if it did.
func (r *Run) Walk() (steps int, problem string) {
	at := snmp.OID{0, 0}
	start := time.Now()
	for steps < r.Opt.WalkLimit {
		e := r.alive(r.Client.Next(r.Ctx, at))
		if e.Err != nil {
			return steps, fmt.Sprintf("after %s: %s", r.MIB.Name(at), e.Outcome())
		}
		if e.Status == snmp.NoSuchName {
			r.walked = true
			return steps, ""
		}
		if e.Status != snmp.NoError {
			return steps, fmt.Sprintf("after %s: %s where the end is marked by noSuchName", r.MIB.Name(at), e.Outcome())
		}
		next := e.Received[0].OID
		if next.Compare(at) <= 0 {
			return steps, fmt.Sprintf("after %s came %s, which is not further on", r.MIB.Name(at), r.MIB.Name(next))
		}
		at = next
		r.order = append(r.order, at)
		steps++
		if steps%200 == 0 && r.Progress != nil {
			r.Progress(fmt.Sprintf("Reading every object: %d so far, at %s (%s)", steps, r.MIB.Name(at), time.Since(start).Round(time.Second)))
		}
	}
	return steps, ""
}

// Pass, Fail, Reject and Skip record what a test found, for one or more
// requirement numbers separated by spaces.
func (r *Run) Pass(keys, format string, a ...any)   { r.find(keys, Pass, format, a...) }
func (r *Run) Fail(keys, format string, a ...any)   { r.find(keys, Fail, format, a...) }
func (r *Run) Reject(keys, format string, a ...any) { r.find(keys, NotSupported, format, a...) }
func (r *Run) Skip(keys, format string, a ...any)   { r.find(keys, NotTested, format, a...) }

// Check records Pass or Fail.
func (r *Run) Check(ok bool, keys, pass, fail string) bool {
	if ok {
		r.Pass(keys, "%s", pass)
	} else {
		r.Fail(keys, "%s", fail)
	}
	return ok
}

func (r *Run) find(keys string, v Verdict, format string, a ...any) {
	f := Finding{Verdict: v, Text: fmt.Sprintf(format, a...)}
	if n := len(r.Report.Exchanges); n > 0 {
		f.Exchange = r.Report.Exchanges[n-1].Number
	}
	for _, k := range strings.Fields(keys) {
		r.findings[k] = append(r.findings[k], f)
	}
}

// Findings gives what is known about a requirement so far.
func (r *Run) Findings(key string) []Finding { return r.findings[key] }

// Failed reports whether a requirement has a failure already.
func (r *Run) Failed(key string) bool {
	for _, f := range r.findings[key] {
		if f.Verdict == Fail {
			return true
		}
	}
	return false
}

// Later puts values back at the end of the run, last one first.
func (r *Run) Later(what string, vars ...snmp.Var) {
	r.undo = append(r.undo, undo{what, vars})
}

// Warn adds something the person must know.
func (r *Run) Warn(format string, a ...any) {
	r.Report.Warnings = append(r.Report.Warnings, fmt.Sprintf(format, a...))
}

// Restore puts back whatever Later was told about. It works after the run was
// stopped too, with a context of its own.
func (r *Run) Restore(ctx context.Context) {
	if len(r.undo) == 0 {
		return
	}
	r.Client.Test = "Putting things back"
	if r.Progress != nil {
		r.Progress(r.Client.Test)
	}
	for i := len(r.undo) - 1; i >= 0; i-- {
		u := r.undo[i]
		var e *snmp.Exchange
		for range 3 {
			if e = r.Client.Set(ctx, u.vars...); e.OK() {
				break
			}
		}
		if !e.OK() {
			r.Warn("%s could not be put back (%s). Please check it by hand.", u.what, e.Outcome())
		}
	}
	r.undo = nil
}

// Finish closes the report.
func (r *Run) Finish() *Report {
	r.Report.Finished = time.Now()
	r.objects()
	return r.Report
}

// objects lists every object type of the standard and what the device did
// with it.
func (r *Run) objects() {
	type sum struct {
		n       int
		example string
		bad     string
	}
	all := map[*mib.Object]*sum{}
	keys := make([]snmp.OID, 0, len(r.values))
	for k := range r.values {
		oid, _ := snmp.ParseOID(k)
		keys = append(keys, oid)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Compare(keys[j]) < 0 })
	for _, oid := range keys {
		v := r.values[oid.String()]
		o, index := r.MIB.Find(oid)
		if o == nil {
			r.Report.Unknown = append(r.Report.Unknown, Reading{Object: oid.String(), Value: v.String(), Exchange: r.seenIn[oid.String()]})
			continue
		}
		s := all[o]
		if s == nil {
			s = &sum{example: o.Show(v)}
			all[o] = s
		}
		s.n++
		if err := o.Check(v); err != nil && s.bad == "" {
			s.bad = fmt.Sprintf("%s.%s: %s", o.Name, index, err)
		}
	}
	for _, o := range r.MIB.Objects {
		x := ObjectResult{Name: o.Name, OID: o.OID.String(), Access: "read-only", Allowed: o.Allowed()}
		if o.Writable {
			x.Access = "read-write"
		}
		switch s := all[o]; {
		case s != nil:
			x.State, x.Instances, x.Example, x.Problem = "Present", s.n, s.example, s.bad
		case !r.walked && !o.Scalar():
			x.State = "Not read"
		case !o.Scalar():
			x.State = "No rows"
		default:
			x.State = "Missing"
		}
		r.Report.Objects = append(r.Report.Objects, x)
	}
}

// SeenIn gives the number of the exchange an instance was last read in.
func (r *Run) SeenIn(oid snmp.OID) int { return r.seenIn[oid.String()] }

// Drop forgets the last thing Later was told, once it has been put back.
func (r *Run) Drop() { r.undo = r.undo[:len(r.undo)-1] }

// Undo puts the last n things back right away. What cannot be put back stays
// for Restore to try again.
func (r *Run) Undo(n int) {
	for range n {
		u := r.undo[len(r.undo)-1]
		if !r.Set(u.vars...).OK() {
			return
		}
		r.Drop()
	}
}
