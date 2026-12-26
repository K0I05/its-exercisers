package dms

import (
	"embed"
	"fmt"
	"slices"
	"strings"

	"github.com/K0I05/its-exercisers/internal/exercise"
	"github.com/K0I05/its-exercisers/internal/mib"
	"github.com/K0I05/its-exercisers/internal/snmp"
)

//go:embed data/*.tsv
var data embed.FS

// requirement is a row of data/requirements.tsv or data/groups1997.tsv.
type requirement struct {
	number, title string
	rule          string
	level         exercise.Level
	objects       []string
	note          string
	keys          []string // whose findings count, and which standard test cases apply
}

func table(name string, columns int) ([][]string, error) {
	raw, err := data.ReadFile("data/" + name)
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

func requirements(version int) ([]requirement, error) {
	name, columns := "requirements.tsv", 6
	if version == 1 {
		name, columns = "groups1997.tsv", 7
	}
	rows, err := table(name, columns)
	if err != nil {
		return nil, err
	}
	var out []requirement
	for _, f := range rows {
		q := requirement{number: f[0], title: f[1], rule: f[2], note: f[5], keys: []string{f[0]}}
		if q.level, err = exercise.ParseLevel(f[3]); err != nil {
			return nil, fmt.Errorf("%s: %w", f[0], err)
		}
		if version == 1 {
			q.keys = strings.FieldsFunc(f[6], func(r rune) bool { return r == ',' })
		}
		for _, o := range strings.Fields(f[4]) {
			q.objects = append(q.objects, expand(o, version)...)
		}
		if version == 2 && strings.HasPrefix(q.number, "H.") {
			q.number = "G." + q.number[2:]
		}
		out = append(out, q)
	}
	return out, nil
}

// expand fills in objects whose names differ between versions.
func expand(name string, version int) []string {
	if name == "DST" {
		if version == 2 {
			return []string{"globalDaylightSaving"}
		}
		return []string{"dstBeginMonth", "dstBeginOccurrences", "dstBeginDayOfWeek", "dstBeginDayOfMonth", "dstBeginSecondsToTransition",
			"dstEndMonth", "dstEndOccurrences", "dstEndDayOfWeek", "dstEndDayOfMonth", "dstEndSecondsToTransition", "dstSecondsToAdjust"}
	}
	port, ok := strings.CutPrefix(name, "PORT:")
	if !ok {
		return []string{name}
	}
	switch {
	case port == "Digital" || port == "Analog":
		if version == 2 {
			return []string{"auxIOTableNum" + port + "Ports"}
		}
		return []string{"maxAuxIOv2TableNum" + port + "Ports"}
	case version == 2:
		return []string{"auxIOPort" + port}
	}
	return []string{"auxIOv2Port" + port}
}

// standardCases maps requirement numbers of v03 to test cases of its Annex C.
func standardCases() (map[string]string, error) {
	rows, err := table("cases.tsv", 2)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, f := range rows {
		out[f[0]] = f[1]
	}
	return out, nil
}

// facts are the properties of the sign that decide what is required of it.
type facts struct {
	version    int
	kind       int64 // dmsSignType without the "portable" bit
	technology int64
	beacons    int64
	needs      map[string]bool // user needs the sign shows it meets
	required   map[string]bool // what the person requires
}

func (f facts) bit(n int) bool { return f.technology>>n&1 == 1 }

func (f facts) is(condition string) bool {
	if need, ok := strings.CutPrefix(condition, "@"); ok {
		return f.needs[need] || f.required[need]
	}
	matrix := f.kind >= 4 && f.kind <= 6
	switch condition {
	case "vms", "matrix", "pixeltest":
		return matrix
	case "notvms":
		return !matrix
	case "v3":
		return f.version >= 3
	case "v3vms":
		return f.version >= 3 && matrix
	case "beacons":
		return f.beacons > 2
	case "drum":
		return f.bit(6)
	case "lamptest":
		return f.bit(3) || f.bit(5)
	case "light":
		return f.bit(1) || f.bit(3) || f.bit(5)
	case "flipshutter":
		return f.bit(2) || f.bit(4)
	case "lampdetails":
		return f.is("lamptest") && f.is("@details")
	case "pixeldetails":
		return matrix && f.is("@details")
	}
	panic("unknown condition " + condition)
}

var conditionWords = map[string]string{
	"vms": "signs with pixels", "matrix": "signs with pixels", "pixeltest": "signs with pixels",
	"notvms": "signs without pixels", "v3": "version 3", "v3vms": "signs with pixels, from version 3",
	"beacons": "signs with beacons", "drum": "drum signs", "lamptest": "signs with lamps or fiber optics",
	"light": "signs that give light", "flipshutter": "flip disk and shuttered signs",
	"lampdetails": "signs with lamps that give error details", "pixeldetails": "signs with pixels that give error details",
	"@log": "signs that keep an event log", "@fonts": "signs that manage fonts", "@graphics": "signs that manage graphics",
	"@autobright": "signs that adjust brightness to the light", "@speedlimit": "signs with a speed limit setting",
	"@fuel": "signs with a fuel setting", "@schedule": "signs that schedule messages", "@auxio": "signs with ports for other devices",
	"@climate": "signs that report fans and heaters", "@humidity": "signs that report humidity", "@door": "signs that report doors",
	"@details": "signs that give error details", "@lightdetails": "signs that give light sensor details",
	"@environment": "signs that report temperatures", "@ambient": "signs that report the outside temperature",
	"@fields": "signs that report the values of fields",
}

// needs maps a user need to objects that show the sign claims it. A number
// has to be above zero: zero rows means the sign has nothing of the kind.
var needs = map[string][]string{
	"log": {"maxEventLogConfigs", "maxEventClasses", "maxEventLogSize"}, "fonts": {"numFonts"}, "graphics": {"dmsGraphicMaxEntries"},
	"autobright": {"dmsIllumMaxPhotocellLevel"}, "speedlimit": {"dmsCurrentSpeedLimit"}, "fuel": {"lowFuelThreshold"},
	"schedule": {"numActionTableEntries", "maxTimeBaseScheduleEntries"},
	"auxio":    {"auxIOTableNumDigitalPorts", "auxIOTableNumAnalogPorts", "maxAuxIOv2TableNumDigitalPorts", "maxAuxIOv2TableNumAnalogPorts"},
	"climate":  {"dmsClimateCtrlNumRows"}, "humidity": {"dmsHumiditySensorNumRows"}, "door": {"dmsStatDoorOpen"},
	"details": {"dmsPowerDescription", "dmsPowerStatus"}, "lightdetails": {"dmsLightSensorDescription", "dmsLightSensorStatus"},
	"environment": {"dmsTempSensorNumRows", "tempMinSignHousing", "tempMaxSignHousing"}, "ambient": {"tempMinAmbient", "tempMaxAmbient"},
	"fields": {"statMultiFieldRows"},
}

// presenceIsEnough are needs that an object shows even when it reads zero.
var presenceIsEnough = map[string]bool{"speedlimit": true, "fuel": true, "door": true, "environment": true, "ambient": true}

// need works out whether a requirement is mandatory for this sign.
func (f facts) need(q requirement) (words string, mandatory, applies bool) {
	if f.required[q.number] || slices.ContainsFunc(q.keys, func(k string) bool { return f.required[k] }) {
		return "Required by you", true, true
	}
	for _, part := range strings.Split(q.rule, ",") {
		condition, must, has := strings.Cut(part, ":")
		if !has {
			condition, must = "", part
		}
		word := map[string]string{"M": "Mandatory", "O": "Optional"}[must]
		if condition == "" {
			return word, must == "M", true
		}
		words = word + " for " + conditionWords[condition]
		if f.is(condition) {
			return words, must == "M", true
		}
		// A sign that does not show the need just lacks an option. One of
		// another kind has nothing to answer for.
		applies = applies || condition[0] == '@'
	}
	return words, false, applies
}

// countOf says which object holds the number of rows of a table, by the
// table's first index.
var countOf = map[string]string{
	"fontIndex": "numFonts", "dmsGraphicIndex": "dmsGraphicMaxEntries", "dmsGraphicBitmapIndex": "dmsGraphicMaxEntries",
	"dmsPowerIndex": "dmsPowerNumRows", "dmsClimateCtrlIndex": "dmsClimateCtrlNumRows", "dmsLampIndex": "dmsLampNumRows",
	"dmsDrumIndex": "dmsDrumNumRows", "dmsLightSensorIndex": "dmsLightSensorNumRows", "dmsHumiditySensorIndex": "dmsHumiditySensorNumRows",
	"dmsTempSensorIndex": "dmsTempSensorNumRows", "statMultiFieldIndex": "statMultiFieldRows", "dmsActionIndex": "numActionTableEntries",
	"timeBaseScheduleNumber": "maxTimeBaseScheduleEntries", "dayPlanNumber": "maxDayPlans", "moduleNumber": "globalMaxModules",
	"eventConfigID": "maxEventLogConfigs", "eventClassNumber": "maxEventClasses", "communityNameIndex": "communityNamesMax",
	"pixelFailureDetectionType": "pixelFailureTableNumRows", "dstEntryNumber": "maxDaylightSavingEntries",
}

// objectState is what was found out about one object of a requirement.
type objectState struct {
	name     string
	optional bool
	state    string // present, missing, or empty for a table without rows
	readings []exercise.Reading
	problem  string
}

const maxReadings = 8 // rows shown per column; all of them are checked

// look reads one object, every row of it when it is a table column.
func look(r *exercise.Run, name string) objectState {
	s := objectState{name: name, state: "missing"}
	if s.optional = strings.HasPrefix(name, "?"); s.optional {
		s.name = name[1:]
	}
	o := r.MIB.Object(s.name)
	if o == nil {
		s.state = "" // this version of the standard does not have it
		return s
	}
	s.optional = s.optional || o.Optional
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
	count := countOf[o.Index[0]]
	if len(rows) == 0 {
		n, known := int64(1), false
		if count != "" {
			n, known = r.Number(count)
		}
		if known && n == 0 || count == "" {
			s.state = "empty"
		}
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
		s.readings = append(s.readings, exercise.Reading{Object: s.name, Value: fmt.Sprintf("and %d more rows, all checked", more)})
	}
	if count == "" || !r.Walked() || len(o.Index) > 1 {
		return s
	}
	if n, ok := r.Number(count); ok && int64(len(rows)) != n {
		s.problem = join(s.problem, fmt.Sprintf("%s has %d rows, and %s says %d", s.name, len(rows), count, n))
	}
	return s
}

func (s *objectState) add(r *exercise.Run, o *mib.Object, index snmp.OID, v snmp.Value) {
	x := exercise.Reading{Object: o.Name + "." + index.String(), Value: o.Show(v), Allowed: o.Allowed(), Exchange: r.SeenIn(o.OID.Append(index...))}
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

// judge turns what was read and found into the result for a requirement.
func judge(r *exercise.Run, f facts, q requirement, states []objectState, cases map[string]string) exercise.Result {
	words, mandatory, applies := f.need(q)
	res := exercise.Result{Number: q.number, Title: q.title, Need: words, Level: q.level}
	for _, k := range q.keys {
		res.Cases = strings.TrimSpace(res.Cases + " " + cases[k])
	}
	if f := strings.Fields(res.Cases); len(f) > 0 {
		slices.Sort(f)
		res.Cases = strings.Join(slices.Compact(f), " ")
	}
	var missing, present, empty, problems []string
	needed := 0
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
	for _, k := range q.keys {
		for _, x := range r.Findings(k) {
			switch x.Verdict {
			case exercise.Pass:
				passed = append(passed, x.Text)
			case exercise.Fail:
				failed = append(failed, x.Text)
			case exercise.NotSupported:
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
	done := func(v exercise.Verdict, why ...string) exercise.Result {
		res.Verdict = v
		seen := map[string]bool{}
		var parts []string
		for _, w := range why {
			if w = strings.TrimSpace(w); w != "" && !seen[w] {
				seen[w] = true
				if !strings.HasSuffix(w, ".") {
					w += "."
				}
				parts = append(parts, sentence(w))
			}
		}
		res.Why = strings.Join(parts, " ")
		return res
	}
	lack := "The sign does not have " + list(missing)
	nothing := len(present) == 0 && len(passed)+len(failed) == 0
	switch {
	case !applies && !mandatory && nothing:
		return done(exercise.NotApplicable, "This applies only to "+after(words))
	case len(problems) > 0 || len(failed) > 0:
		var all []string
		if len(problems) > 0 {
			all = append(all, "Wrong values: "+strings.Join(problems, "; "))
		}
		if len(missing) > 0 {
			all = append(all, lack)
		}
		return done(exercise.Fail, append(all, failed...)...)
	case len(missing) > 0 && mandatory:
		return done(exercise.Fail, lack+", which this requirement needs")
	case len(missing) > 0 && len(present) == 0:
		return done(exercise.NotSupported, lack+". That is allowed, because it is an option")
	case len(missing) > 0:
		return done(exercise.Fail, "This is an option, but the sign offers only part of it: it has "+list(present)+" and lacks "+list(missing))
	case len(rejected) > 0 && len(passed) == 0:
		if mandatory {
			return done(exercise.Fail, rejected...)
		}
		return done(exercise.NotSupported, rejected...)
	}
	if !applies && q.level > exercise.Read && len(passed) == 0 {
		return done(exercise.NotApplicable, "This applies only to "+after(words)+". The sign has the objects all the same, with allowed values")
	}
	read := ""
	if len(present) > 0 {
		read = "What can be read is there and within the allowed values"
	}
	switch {
	case q.level == exercise.Person:
		return done(exercise.NotTested, append([]string{q.note, read}, passed...)...)
	case q.level > r.Opt.Level && len(passed) == 0:
		how := map[exercise.Level]string{exercise.Store: "Needs a test that writes to the sign, which was not switched on", exercise.Display: "Needs a test that changes what the sign shows, which was not switched on"}[q.level]
		return done(exercise.NotTested, how, read)
	case q.level > exercise.Read && len(passed) == 0:
		if len(skipped) == 0 {
			skipped = []string{"The test for this did not run"}
		}
		return done(exercise.NotTested, append(skipped, read)...)
	case len(passed) == 0 && len(present) == 0 && len(empty) > 0:
		return done(exercise.NotTested, append(skipped, "There is nothing to read: the table has no rows ("+list(empty)+")")...)
	case len(passed) == 0 && len(present) == 0:
		if len(skipped) == 0 {
			skipped = []string{"The test for this did not run"}
		}
		return done(exercise.NotTested, skipped...)
	}
	if len(passed) == 0 {
		passed = []string{fmt.Sprintf("The sign answered for %s, with allowed values", list(present))}
	}
	if len(empty) > 0 {
		passed = append(passed, "No rows to read in "+list(empty))
	}
	return done(exercise.Pass, append(append(passed, skipped...), q.note)...)
}

// sentence makes the first letter a capital, except in the name of an object.
func sentence(s string) string {
	word, _, _ := strings.Cut(s, " ")
	if word[1:] != strings.ToLower(word[1:]) {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func countOptional(states []objectState) int {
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

func list(names []string) string {
	if n := len(names); n > 1 {
		return strings.Join(names[:n-1], ", ") + " and " + names[n-1]
	}
	return strings.Join(names, "")
}
