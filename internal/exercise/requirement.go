package exercise

import (
	"embed"
	"fmt"
	"slices"
	"strings"

	"github.com/K0I05/its-exercisers/internal/mib"
	"github.com/K0I05/its-exercisers/internal/snmp"
)

// Requirement is something a standard asks for, as the tables of a device
// package have it.
type Requirement struct {
	Number, Title string
	Rule          string // when it is mandatory, in the words of the device package
	Level         Level
	Objects       []string // ?name may be missing, !name counts though the MIB calls it optional
	Note          string
	Keys          []string // whose findings count, and which standard test cases apply
}

// Need is what a requirement means for the device under test.
type Need struct {
	Words     string // Mandatory, Optional, or a condition in words
	Mandatory bool
	Applies   bool // false for a requirement about another kind of device
}

// ReadTable reads a file of columns with | between them.
func ReadTable(files embed.FS, name string, columns int) ([][]string, error) {
	raw, err := files.ReadFile("data/" + name)
	if err != nil {
		return nil, err
	}
	var out [][]string
	for n, line := range strings.Split(string(raw), "\n") {
		if line == "" || line[0] == '#' {
			continue
		}
		f := strings.Split(line, "|")
		if len(f) != columns {
			return nil, fmt.Errorf("%s line %d: %d columns", name, n+1, len(f))
		}
		out = append(out, f)
	}
	return out, nil
}

// Look reads the objects of every requirement, each object once.
func (r *Run) Look(all []Requirement) [][]ObjectState {
	states := make([][]ObjectState, len(all))
	r.Do("Checking the objects of every requirement", func() {
		done := map[string]ObjectState{}
		for i, q := range all {
			for _, name := range q.Objects {
				x, ok := done[name]
				if !ok {
					x = r.look(name)
					done[name] = x
				}
				states[i] = append(states[i], x)
			}
		}
	})
	return states
}

// Results closes the report with a result for every requirement. What was
// not reached must not look like a missing object.
func (r *Run) Results(all []Requirement, states [][]ObjectState, need func(Requirement) Need, cases map[string]string) *Report {
	report := r.Finish()
	for i, q := range all {
		res := r.Judge(q, need(q), states[i], cases)
		if report.Stopped != "" && (len(states[i]) < len(q.Objects) ||
			res.Verdict == NotTested && q.Level > Read && len(q.Objects) == 0) {
			res.Verdict, res.Why = NotTested, "The run ended before this was tested."
		}
		report.Results = append(report.Results, res)
	}
	return report
}

// ObjectState is what was found out about one object of a requirement.
type ObjectState struct {
	name     string
	optional bool
	state    string // present, missing, or empty for a table without rows
	hole     bool   // the table has rows, but not this column
	readings []Reading
	problem  string
}

const maxReadings = 8 // rows shown per column; all of them are checked

// look reads one object, every row of it when it is a table column.
func (r *Run) look(name string) ObjectState {
	s := ObjectState{name: name, state: "missing"}
	s.optional = strings.HasPrefix(name, "?")
	s.name = strings.TrimLeft(name, "?!")
	o := r.MIB.Object(s.name)
	if o == nil {
		s.state = "" // this version of the standard does not have it
		return s
	}
	s.optional = s.optional || o.Optional && name[0] != '!'
	if o.Scalar() {
		if v, ok := r.Values(s.name)[s.name]; ok {
			s.state = "present"
			s.add(r, o, snmp.OID{0}, v)
		}
		return s
	}
	limit := 0
	if !r.Walked() {
		limit = 5
	}
	rows := r.Column(s.name, limit)
	count := r.RowCounts[o.Index[0]]
	if len(rows) == 0 {
		n, known := int64(1), false
		if count != "" {
			n, known = r.Number(count)
		}
		if known && n == 0 || count == "" {
			s.state = "empty"
		}
		s.hole = known && n > 0 && !o.Optional && name[0] != '!'
		return s
	}
	s.state = "present"
	wrong := 0
	for i, row := range rows {
		bad := o.Check(row.Value) != nil
		if bad {
			wrong++
		}
		if i < maxReadings || bad && wrong == 1 {
			s.add(r, o, row.Index, row.Value)
		}
	}
	if wrong > 1 {
		s.problem += fmt.Sprintf(" (and %d more rows with wrong values)", wrong-1)
	}
	if more := len(rows) - len(s.readings); more > 0 {
		s.readings = append(s.readings, Reading{Object: s.name, Value: fmt.Sprintf("and %d more rows, all checked", more)})
	}
	if count == "" || !r.Walked() || len(o.Index) > 1 {
		return s
	}
	if n, ok := r.Number(count); ok && int64(len(rows)) != n {
		s.problem = join(s.problem, fmt.Sprintf("%s has %d rows, and %s says %d", s.name, len(rows), count, n))
	}
	return s
}

func (s *ObjectState) add(r *Run, o *mib.Object, index snmp.OID, v snmp.Value) {
	x := Reading{Object: o.Name + "." + index.String(), Value: o.Show(v), Allowed: o.Allowed(), Exchange: r.SeenIn(o.OID.Append(index...))}
	if err := o.Check(v); err != nil {
		x.Problem = err.Error()
		if s.problem == "" {
			s.problem = x.Object + ": " + err.Error()
		}
	}
	s.readings = append(s.readings, x)
}

func join(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}

// Judge turns what was read and found into the result for a requirement.
func (r *Run) Judge(q Requirement, need Need, states []ObjectState, cases map[string]string) Result {
	words, mandatory, applies := need.Words, need.Mandatory, need.Applies
	the := "The " + r.Report.Noun
	res := Result{Number: q.Number, Title: q.Title, Need: words, Level: q.Level}
	for _, k := range q.Keys {
		res.Cases = strings.TrimSpace(res.Cases + " " + cases[k])
	}
	if f := strings.Fields(res.Cases); len(f) > 0 {
		slices.Sort(f)
		res.Cases = strings.Join(slices.Compact(f), " ")
	}
	var missing, present, empty, problems []string
	needed, holes := 0, false
	for _, s := range states {
		res.Readings = append(res.Readings, s.readings...)
		if s.state != "" && !s.optional {
			needed++
		}
		switch s.state {
		case "present":
			present = append(present, s.name)
		case "empty":
			empty = append(empty, s.name)
		case "missing":
			if !s.optional || needed == 0 && len(states) == countOptional(states) {
				missing = append(missing, s.name)
				holes = holes || s.hole
			}
		}
		if s.problem != "" {
			problems = append(problems, s.problem)
		}
	}
	if len(states) > 0 && countOptional(states) == len(states) && len(present) > 0 {
		missing = nil // every object is optional by itself, and there are some
	}
	var passed, failed, rejected, skipped []string
	for _, k := range q.Keys {
		for _, x := range r.Findings(k) {
			switch x.Verdict {
			case Pass:
				passed = append(passed, x.Text)
			case Fail:
				failed = append(failed, x.Text)
			case NotSupported:
				rejected = append(rejected, x.Text)
			default:
				skipped = append(skipped, x.Text)
				continue
			}
			res.Exchange = x.Exchange
		}
	}
	for _, x := range res.Readings {
		if res.Exchange == 0 || x.Problem != "" {
			res.Exchange = x.Exchange
		}
	}
	done := func(v Verdict, why ...string) Result {
		res.Verdict = v
		seen := map[string]bool{}
		var parts []string
		for _, w := range why {
			if w = strings.TrimSpace(w); w != "" && !seen[w] {
				seen[w] = true
				if !strings.HasSuffix(w, ".") {
					w += "."
				}
				parts = append(parts, Sentence(w))
			}
		}
		res.Why = strings.Join(parts, " ")
		return res
	}
	lack := the + " does not have " + List(missing)
	nothing := len(present) == 0 && len(passed)+len(failed) == 0
	switch {
	case !applies && !mandatory && (nothing || r.PartsAllowed && len(missing) > 0 && len(failed) == 0):
		if len(problems) > 0 {
			return done(NotApplicable, "This applies only to "+after(words), "The objects it has all the same hold wrong values: "+strings.Join(problems, "; "))
		}
		return done(NotApplicable, "This applies only to "+after(words))
	case len(problems) > 0 || len(failed) > 0:
		var all []string
		if len(problems) > 0 {
			all = append(all, "Wrong values: "+strings.Join(problems, "; "))
		}
		if len(missing) > 0 {
			all = append(all, lack)
		}
		return done(Fail, append(all, failed...)...)
	case len(missing) > 0 && mandatory:
		return done(Fail, lack+", which this requirement needs")
	case len(missing) > 0 && len(present) == 0:
		return done(NotSupported, lack+". That is allowed, because it is an option")
	case len(missing) > 0 && r.PartsAllowed && !holes:
		return done(NotSupported, the+" has only part of this: it has "+List(present)+" and lacks "+List(missing)+". It cannot claim this group, but may have some of its objects")
	case len(missing) > 0 && r.PartsAllowed:
		return done(Fail, the+" says that it has rows in this table, but they lack "+List(missing))
	case len(missing) > 0:
		return done(Fail, "This is an option, but the "+r.Report.Noun+" offers only part of it: it has "+List(present)+" and lacks "+List(missing))
	case len(rejected) > 0 && len(passed) == 0:
		if mandatory {
			return done(Fail, rejected...)
		}
		return done(NotSupported, rejected...)
	}
	if !applies && q.Level > Read && len(passed) == 0 {
		return done(NotApplicable, "This applies only to "+after(words)+". "+the+" has the objects all the same, with allowed values")
	}
	read := ""
	if len(present) > 0 {
		read = "What can be read is there and within the allowed values"
	}
	switch {
	case q.Level == Person:
		return done(NotTested, append([]string{q.Note, read}, passed...)...)
	case q.Level > r.Opt.Level && len(passed) == 0:
		how := map[Level]string{Store: "Needs a test that writes to the " + r.Report.Noun + ", which was not switched on", Display: "Needs a test that changes what the " + r.Report.Noun + " shows, which was not switched on"}[q.Level]
		return done(NotTested, how, read)
	case q.Level > Read && len(passed) == 0:
		if len(skipped) == 0 {
			skipped = []string{"The test for this did not run"}
		}
		return done(NotTested, append(skipped, read)...)
	case len(passed) == 0 && len(present) == 0 && len(empty) > 0:
		return done(NotTested, append(skipped, "There is nothing to read: the table has no rows ("+List(empty)+")")...)
	case len(passed) == 0 && len(present) == 0:
		if len(skipped) == 0 {
			skipped = []string{"The test for this did not run"}
		}
		return done(NotTested, skipped...)
	}
	if len(passed) == 0 {
		passed = []string{fmt.Sprintf("%s answered for %s, with allowed values", the, List(present))}
	}
	if len(empty) > 0 {
		passed = append(passed, "No rows to read in "+List(empty))
	}
	return done(Pass, append(append(passed, skipped...), q.Note)...)
}

// Sentence makes the first letter a capital, except in the name of an object.
func Sentence(s string) string {
	word, _, _ := strings.Cut(s, " ")
	if word[1:] != strings.ToLower(word[1:]) {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func countOptional(states []ObjectState) int {
	n := 0
	for _, s := range states {
		if s.optional || s.state == "" {
			n++
		}
	}
	return n
}

// after gives "signs with pixels" from "Mandatory for signs with pixels".
func after(words string) string {
	_, rest, _ := strings.Cut(words, " for ")
	return rest
}

// List puts names in a sentence: "a, b and c".
func List(names []string) string {
	if n := len(names); n > 1 {
		return strings.Join(names[:n-1], ", ") + " and " + names[n-1]
	}
	return strings.Join(names, "")
}
