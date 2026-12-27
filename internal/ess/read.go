package ess

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/K0I05/its-exercisers/internal/exercise"
	"github.com/K0I05/its-exercisers/internal/mib"
	"github.com/K0I05/its-exercisers/internal/snmp"
)

// identify finds out what kind of station this is, and which edition of
// version 1 it follows: an amendment of 1998 gave some objects other numbers.
func (s *station) identify(first *mib.MIB) {
	here := func(m *mib.MIB) bool {
		return s.Client.Get(s.Ctx, m.Object("essLatitude").OID.Append(0)).OK()
	}
	edition := "With amendment 1"
	if !here(s.MIB) && here(first) {
		s.MIB, s.Report.MIB = first, first
		edition = "From before amendment 1, with other object identifiers for the location, category and description"
		s.Warn("This station uses the object identifiers from before amendment 1 of version 1. It is tested against those, but software that expects the amended ones will not find its location, category and description.")
	}
	v := s.Values("essTypeofStation", "essNtcipCategory", "essNtcipSiteDescription", "essLatitude", "essLongitude", "essReferenceHeight")
	if len(v) == 0 {
		s.Warn("The device answers, but for none of the objects that every weather station has. Is this a weather station, and is the community name right?")
	}
	// Objects that only later versions define.
	later := s.MIB.Object("essAvgWindSpeed").OID[:10]
	for _, x := range []struct {
		name string
		oid  snmp.OID
	}{{"windSensorTableNumSensors", later.Append(2, 4, 7, 0)}, {"essDoorStatus", later.Append(2, 15, 1, 0)}} {
		if s.Client.Get(s.Ctx, x.oid).OK() {
			s.Warn("The station also has %s, which came with version 2 of the standard. If it follows a later version, this report on version 1 does not cover it.", x.name)
			break
		}
	}
	s.staffed = v["essTypeofStation"].Int == 1
	s.mobile = v["essNtcipCategory"].Int == 4
	fact := func(name, value string) {
		s.Report.Facts = append(s.Report.Facts, exercise.Fact{Name: name, Value: value})
	}
	show := func(name string) string {
		if x, ok := v[name]; ok {
			return s.MIB.Object(name).Show(x)
		}
		return "not given"
	}
	kind := "not given"
	if x, ok := v["essTypeofStation"]; ok {
		kind = map[int64]string{0: "automatic", 1: "staffed", 3: "unknown"}[x.Int]
		kind = strings.TrimSpace(fmt.Sprintf("%s (%d)", kind, x.Int))
	}
	fact("Edition of version 1", edition)
	fact("Description", show("essNtcipSiteDescription"))
	fact("Type of station", kind)
	fact("Category", show("essNtcipCategory"))
	fact("Latitude", show("essLatitude"))
	fact("Longitude", show("essLongitude"))
	fact("Height above sea level", show("essReferenceHeight"))
	n := s.Values("essNumTemperatureSensors", "numEssPavementSensors", "numEssSubSurfaceSensors")
	for _, x := range [][2]string{{"Temperature sensors", "essNumTemperatureSensors"}, {"Pavement sensors", "numEssPavementSensors"}, {"Sub-surface sensors", "numEssSubSurfaceSensors"}} {
		if c, ok := n[x[1]]; ok {
			fact(x[0], c.String())
		}
	}
	s.Modules()
}

// readings are values by object, without those that stand for a missing
// reading.
type readings map[string]int64

func (v readings) has(names ...string) bool {
	for _, n := range names {
		if _, ok := v[n]; !ok {
			return false
		}
	}
	return true
}

func (s *station) readings(names ...string) readings {
	out := readings{}
	for n, x := range s.Values(names...) {
		base, _, _ := strings.Cut(n, ".")
		o := s.MIB.Object(base)
		if o.Check(x) == nil && x.IsNumber() && (o.Missing == nil || x.Int != *o.Missing) {
			out[n] = x.Int
		}
	}
	return out
}

// agree compares readings with each other. Weather changes while it is
// read, so a contradiction has to be there twice. The check gives what is
// right, or what is wrong, or neither when there is too little to compare.
func (s *station) agree(key string, names []string, check func(v readings) (right, wrong string)) {
	right, wrong := check(s.readings(names...))
	if wrong != "" {
		s.wait(2 * time.Second)
		right, wrong = check(s.readings(names...))
	}
	switch {
	case wrong != "":
		s.Fail(key, "%s", wrong)
	case right != "":
		s.Pass(key, "%s", right)
	}
}

func (s *station) wait(d time.Duration) {
	select {
	case <-s.Ctx.Done():
	case <-time.After(d):
	}
}

func tenths(n int64) string { return fmt.Sprintf("%.1f", float64(n)/10) }

func (s *station) clock() {
	apart, ok := s.ClockRuns("clock")
	if ok && apart > 24*time.Hour {
		s.Skip("clock", "The clock is more than a day away from the clock of this computer, which makes the times of precipitation useless")
	}
}

func (s *station) configuration() {
	if s.SeenNumber("essTypeofStation") == 2 {
		s.Fail("station", "essTypeofStation is 2, which the standard does not define; it has 0 for automatic, 1 for staffed and 3 for unknown")
	}
	v := s.readings("essLatitude", "essLongitude")
	if v.has("essLatitude", "essLongitude") && v["essLatitude"] == 0 && v["essLongitude"] == 0 {
		s.Skip("location", "Latitude and longitude are both 0, a place in the Atlantic Ocean. The position was probably never set")
	}
}

func (s *station) wind() {
	const avg, gust = "essAvgWindSpeed", "essMaxWindGustSpeed"
	s.agree("wind", []string{avg, gust}, func(v readings) (string, string) {
		if !v.has(avg, gust) {
			return "", ""
		}
		text := fmt.Sprintf("The average wind is %s m/s and the strongest gust of the last 10 minutes %s m/s", tenths(v[avg]), tenths(v[gust]))
		if v[avg] > v[gust]+1 {
			return "", text + ". The average cannot be the higher of the two"
		}
		return text, ""
	})
}

// slack is what separate instruments may differ, in tenths of a degree.
const slack = 10

func (s *station) temperature() {
	if n, ok := s.Number("essNumTemperatureSensors"); ok && n == 0 {
		s.Reject("temperature humidity", "The station has no temperature sensors")
		return
	}
	rows := s.Column("essAirTemperature", 1)
	if len(rows) == 0 {
		return
	}
	// The other temperatures are about the sensor in the first row.
	air := "essAirTemperature." + rows[0].Index.String()
	const low, high = "essMinTemp", "essMaxTemp"
	s.agree("temperature", []string{air, low, high}, func(v readings) (string, string) {
		if !v.has(low, high) {
			return "", ""
		}
		text := fmt.Sprintf("The lowest temperature of the last 24 hours is %s °C and the highest %s °C", tenths(v[low]), tenths(v[high]))
		if v[low] > v[high] {
			return "", text + ". The lowest is above the highest"
		}
		if !v.has(air) {
			return text, ""
		}
		text += fmt.Sprintf(", and it is %s °C now", tenths(v[air]))
		if v[air] < v[low]-slack || v[air] > v[high]+slack {
			return "", text + ", which is not between them"
		}
		return text, ""
	})
	const wet, dew, humidity = "essWetbulbTemp", "essDewpointTemp", "essRelativeHumidity"
	s.agree("humidity", []string{air, wet, dew, humidity}, func(v readings) (string, string) {
		if !v.has(air, dew) {
			return "", ""
		}
		text := fmt.Sprintf("The air is %s °C and the dew point %s °C", tenths(v[air]), tenths(v[dew]))
		if v[dew] > v[air]+slack {
			return "", text + ". The dew point cannot be above the air temperature"
		}
		if v.has(wet) {
			text += fmt.Sprintf(", with the wet bulb at %s °C", tenths(v[wet]))
			if v[wet] > v[air]+slack || v[wet] < v[dew]-slack {
				return "", text + ". The wet bulb belongs between the two"
			}
		}
		// Below freezing, stations count humidity over water or over ice, and
		// the standard does not say which.
		if v.has(humidity) && v[air] > 0 && v[dew] > 0 {
			want := 100 * vapor(v[dew]) / vapor(v[air])
			text += fmt.Sprintf(", which makes a humidity of %.0f %%; the station says %d %%", want, v[humidity])
			if math.Abs(want-float64(v[humidity])) > 15 {
				return "", text
			}
		}
		return text, ""
	})
}

// vapor is the vapor pressure of saturated air, by the formula of Magnus.
func vapor(tenths int64) float64 {
	t := float64(tenths) / 10
	return math.Exp(17.625 * t / (243.04 + t))
}

func (s *station) precipitation() {
	const yesNo, rate, situation = "essPrecipYesNo", "essPrecipRate", "essPrecipSituation"
	// A rate of 1 is a tenth of a gram on a square meter each second, which
	// is 0.36 mm an hour.
	perHour := func(v readings) float64 { return 0.36 * float64(v[rate]) }
	s.agree("precipitation", []string{yesNo, rate}, func(v readings) (string, string) {
		if !v.has(yesNo, rate) {
			return "", ""
		}
		text := fmt.Sprintf("essPrecipYesNo says %s at a rate of %.1f mm an hour", s.MIB.Object(yesNo).Show(snmp.Int(v[yesNo])), perHour(v))
		// Drizzle may escape a sensor that only says yes or no.
		if v[yesNo] == 2 && perHour(v) >= 2 {
			return "", text
		}
		return text, ""
	})
	s.agree("preciptotals", []string{situation, rate}, func(v readings) (string, string) {
		if !v.has(situation, rate) || v[situation] == 1 {
			return "", ""
		}
		mm := perHour(v)
		text := fmt.Sprintf("essPrecipSituation is %s at a rate of %.1f mm an hour", s.MIB.Object(situation).Show(snmp.Int(v[situation])), mm)
		// The standard puts slight below 2 mm an hour and heavy at 8 or more.
		// The two are averaged differently, so there is room around those.
		low, high := 0.0, 0.5
		if v[situation] > 3 {
			low, high = [3]float64{0, 1.4, 5.6}[(v[situation]-4)%3], [3]float64{2.8, 11.2, math.Inf(1)}[(v[situation]-4)%3]
		}
		if mm < low || mm > high {
			return "", text + ", which the standard describes with another value"
		}
		return text, ""
	})
	totals := []string{"essPrecipitationOneHour", "essPrecipitationThreeHours", "essPrecipitationSixHours", "essPrecipitationTwelveHours", "essPrecipitation24Hours"}
	s.agree("preciptotals", totals, func(v readings) (string, string) {
		var parts []string
		before, least := "", int64(0)
		for _, n := range totals {
			if !v.has(n) {
				continue
			}
			if before != "" && v[n] < least {
				return "", fmt.Sprintf("%s is %s mm and %s is %s mm, though the longer time holds the shorter one", before, tenths(least), n, tenths(v[n]))
			}
			before, least = n, v[n]
			parts = append(parts, tenths(v[n]))
		}
		if len(parts) < 2 {
			return "", ""
		}
		return "The totals grow with the time they cover (" + strings.Join(parts, ", ") + " mm)", ""
	})
	const start, end = "essPrecipitationStartTime", "essPrecipitationEndTime"
	s.agree("preciprate", []string{start, end, "globalTime"}, func(v readings) (string, string) {
		if !v.has("globalTime") || !v.has(start) && !v.has(end) {
			return "", ""
		}
		for _, n := range []string{start, end} {
			if v.has(n) && v[n] > v["globalTime"]+60 {
				return "", fmt.Sprintf("%s is %s, which is still to come by the clock of the station", n, when(v[n]))
			}
		}
		var parts []string
		if v.has(start) {
			parts = append(parts, "The last precipitation began at "+when(v[start]))
		}
		if v.has(end) {
			parts = append(parts, "The last one that is over ended at "+when(v[end]))
		}
		return strings.Join(parts, ". "), ""
	})
}

func when(n int64) string { return time.Unix(n, 0).UTC().Format("2006-01-02 15:04:05 UTC") }

func (s *station) visibility() {
	v := s.readings("essVisibility", "essVisibilitySituation")
	if v.has("essVisibility", "essVisibilitySituation") && v["essVisibilitySituation"] == 3 && v["essVisibility"] < 10000 {
		s.Skip("visibility", "The situation is clear, yet the visibility is only %s m. The standard counts it in tenths of a meter; does the station send meters?", tenths(v["essVisibility"]))
	}
}

// rows calls f with the number of every row of a table.
func (s *station) rows(column string, f func(row string)) (n int) {
	limit := 0
	if s.Opt.Quick {
		limit = 5
	}
	for _, x := range s.Column(column, limit) {
		f("." + x.Index.String())
		n++
	}
	return n
}

// broken are the sensor errors with which there can be no reading: no
// response, a cut cable and a short circuit.
func broken(code int64) bool { return code >= 3 && code <= 5 }

func (s *station) pavement() {
	const keys = "pavement"
	if n, ok := s.Number("numEssPavementSensors"); ok && n == 0 {
		s.Reject("pavement pavementplus", "The station has no pavement sensors")
		return
	}
	n := s.rows("essPavementSensorIndex", func(row string) {
		const status, surface, below, fault, water, freeze, ice = "essSurfaceStatus", "essSurfaceTemperature", "essPavementTemperature", "essPavementSensorError", "essSurfaceWaterDepth", "essSurfaceFreezePoint", "essSurfaceBlackIceSignal"
		name := func(object string, v readings) string { return s.MIB.Object(object).Show(snmp.Int(v[object+row])) }
		s.agree(keys, []string{status + row, surface + row, fault + row}, func(v readings) (string, string) {
			if v.has(fault+row, surface+row) && broken(v[fault+row]) {
				return "", fmt.Sprintf("Pavement sensor %s reports the error %s and still gives a surface temperature of %s °C, where 1001 belongs", row[1:], name(fault, v), tenths(v[surface+row]))
			}
			if v.has(status+row, surface+row) {
				// Ice, snow and frost do not last on a road above 5 °C.
				if x := v[status+row]; (x == 7 || x == 9 || x == 13) && v[surface+row] > 50 {
					return "", fmt.Sprintf("Pavement sensor %s reports %s on a surface of %s °C", row[1:], name(status, v), tenths(v[surface+row]))
				}
			}
			return "", ""
		})
		s.agree("pavementplus", []string{status + row, surface + row, below + row, fault + row, water + row, freeze + row, ice + row}, func(v readings) (string, string) {
			switch {
			case v.has(fault+row, below+row) && broken(v[fault+row]):
				return "", fmt.Sprintf("Pavement sensor %s reports the error %s and still gives a pavement temperature of %s °C, where 1001 belongs", row[1:], name(fault, v), tenths(v[below+row]))
			case v.has(status+row, water+row) && v[status+row] == 3 && v[water+row] > 0:
				return "", fmt.Sprintf("Pavement sensor %s reports a dry surface with %d mm of water on it", row[1:], v[water+row])
			case v.has(freeze+row) && v[freeze+row] > slack:
				return "", fmt.Sprintf("Pavement sensor %s gives a freezing point of %s °C. What is dissolved in water lowers it, so it cannot be above 0 °C", row[1:], tenths(v[freeze+row]))
			case v.has(ice+row, surface+row) && v[ice+row] == 3 && v[surface+row] > 50:
				return "", fmt.Sprintf("Pavement sensor %s reports black ice on a surface of %s °C", row[1:], tenths(v[surface+row]))
			}
			return "", ""
		})
	})
	for _, key := range []string{"pavement", "pavementplus"} {
		if n > 0 && !s.Failed(key) {
			s.Pass(key, "The errors, states and temperatures of the %s do not contradict each other", sensors(n))
		}
	}
}

func sensors(n int) string {
	if n == 1 {
		return "one sensor"
	}
	return fmt.Sprintf("%d sensors", n)
}

func (s *station) subsurface() {
	if n, ok := s.Number("numEssSubSurfaceSensors"); ok && n == 0 {
		s.Reject("subsurface subsurfaceplus", "The station has no sub-surface sensors")
		return
	}
	n := s.rows("essSubSurfaceSensorIndex", func(row string) {
		const temperature, moisture, fault = "essSubSurfaceTemperature", "essSubSurfaceMoisture", "essSubSurfaceSensorError"
		for key, object := range map[string]string{"subsurface": temperature, "subsurfaceplus": moisture} {
			s.agree(key, []string{object + row, fault + row}, func(v readings) (string, string) {
				if v.has(object+row, fault+row) && broken(v[fault+row]) {
					return "", fmt.Sprintf("Sub-surface sensor %s reports the error %s and still gives %s = %s, where %d belongs", row[1:], s.MIB.Object(fault).Show(snmp.Int(v[fault+row])),
						object, s.MIB.Object(object).Show(snmp.Int(v[object+row])), *s.MIB.Object(object).Missing)
				}
				return "", ""
			})
		}
	})
	if n > 0 && !s.Failed("subsurface") {
		s.Pass("subsurface", "The errors and temperatures of the %s do not contradict each other", sensors(n))
	}
}

func (s *station) treatment() {
	n, ok := s.Number("numEssTreatments")
	if !ok {
		return
	}
	if n == 0 {
		s.Reject("treatment", "The station spreads nothing: its treatment table has no rows")
		return
	}
	var names []string
	s.rows("essPercentProductMix", func(row string) { names = append(names, "essPercentProductMix"+row) })
	s.agree("treatment", names, func(v readings) (string, string) {
		sum := int64(0)
		for _, n := range v {
			sum += n
		}
		text := fmt.Sprintf("The shares of the products in the mix add up to %d %%", sum)
		if len(names) == 0 || s.Opt.Quick && int(n) > len(names) {
			return "", ""
		}
		if sum != 100 {
			return "", text + ", and the standard asks for 100 %"
		}
		return text, ""
	})
}

func (s *station) vehicle() {
	before, ok := s.Seen("essOdometer")
	if !ok {
		return
	}
	now, _ := s.Number("essOdometer")
	// A counter starts again at 0 after 2^32-1.
	s.Check(uint32(now)-uint32(before.Int) < 1<<31, "mobile", fmt.Sprintf("The odometer went from %d to %d m during the test", before.Int, now),
		fmt.Sprintf("The odometer went back from %d to %d m", before.Int, now))
}
