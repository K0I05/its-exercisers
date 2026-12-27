package dms

import (
	"embed"
	"fmt"
	"slices"
	"strings"

	"github.com/K0I05/its-exercisers/internal/exercise"
)

//go:embed data/*.tsv
var data embed.FS

func requirements(version int) ([]exercise.Requirement, error) {
	name, columns := "requirements.tsv", 6
	if version == 1 {
		name, columns = "groups1997.tsv", 7
	}
	rows, err := exercise.ReadTable(data, name, columns)
	if err != nil {
		return nil, err
	}
	var out []exercise.Requirement
	for _, f := range rows {
		q := exercise.Requirement{Number: f[0], Title: f[1], Rule: f[2], Note: f[5], Keys: []string{f[0]}}
		if q.Level, err = exercise.ParseLevel(f[3]); err != nil {
			return nil, fmt.Errorf("%s: %w", f[0], err)
		}
		if version == 1 {
			q.Keys = strings.FieldsFunc(f[6], func(r rune) bool { return r == ',' })
		}
		for _, o := range strings.Fields(f[4]) {
			q.Objects = append(q.Objects, expand(o, version)...)
		}
		if version == 2 && strings.HasPrefix(q.Number, "H.") {
			q.Number = "G." + q.Number[2:]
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
	rows, err := exercise.ReadTable(data, "cases.tsv", 2)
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
func (f facts) need(q exercise.Requirement) exercise.Need {
	words, applies := "", false
	if f.required[q.Number] || slices.ContainsFunc(q.Keys, func(k string) bool { return f.required[k] }) {
		return exercise.Need{Words: "Required by you", Mandatory: true, Applies: true}
	}
	for _, part := range strings.Split(q.Rule, ",") {
		condition, must, has := strings.Cut(part, ":")
		if !has {
			condition, must = "", part
		}
		word := map[string]string{"M": "Mandatory", "O": "Optional"}[must]
		if condition == "" {
			return exercise.Need{Words: word, Mandatory: must == "M", Applies: true}
		}
		words = word + " for " + conditionWords[condition]
		if f.is(condition) {
			return exercise.Need{Words: words, Mandatory: must == "M", Applies: true}
		}
		// A sign that does not show the need just lacks an option. One of
		// another kind has nothing to answer for.
		applies = applies || condition[0] == '@'
	}
	return exercise.Need{Words: words, Applies: applies}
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
