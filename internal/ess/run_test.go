package ess

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/K0I05/its-exercisers/internal/exercise"
	"github.com/K0I05/its-exercisers/internal/snmp"
)

const amended, first = "1204v1", "1204v1first"

func options(f *fake, level exercise.Level) exercise.Options {
	return exercise.Options{Device: "ess", Version: 1, Address: f.address(), Community: "public", Level: level, WalkLimit: 20000, Timeout: 2 * time.Second}
}

func test(t *testing.T, opt exercise.Options) *exercise.Report {
	t.Helper()
	r, err := Test(context.Background(), opt, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// byName gives the results by the names that -require accepts.
func byName(t *testing.T, r *exercise.Report) map[string]exercise.Result {
	t.Helper()
	all, err := requirements()
	if err != nil {
		t.Fatal(err)
	}
	own := r.Results[len(r.Results)-len(all):]
	out := map[string]exercise.Result{}
	for i, q := range all {
		if own[i].Title != q.Title {
			t.Fatalf("result %d is %q, not %q", i, own[i].Title, q.Title)
		}
		out[q.Keys[0]] = own[i]
	}
	return out
}

func noFailures(t *testing.T, r *exercise.Report) {
	t.Helper()
	for _, x := range r.Results {
		if x.Verdict == exercise.Fail {
			t.Errorf("%s %s failed: %s", x.Number, x.Title, x.Why)
		}
	}
}

// The names are what people type and what the checks report to.
func TestNames(t *testing.T) {
	all, err := requirements()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, q := range all {
		if seen[q.Keys[0]] {
			t.Errorf("%s is there twice", q.Keys[0])
		}
		seen[q.Keys[0]] = true
	}
}

// A station that follows the standard has no failures, and is left as it was.
func TestGoodStation(t *testing.T) {
	for _, edition := range []string{amended, first} {
		for _, kind := range []string{automatic, mobile, staffed} {
			for _, level := range []exercise.Level{exercise.Read, exercise.Store} {
				t.Run(fmt.Sprintf("%s %s level %d", edition, kind, level), func(t *testing.T) {
					t.Parallel()
					f := newFake(t, edition, kind)
					before := f.settings()
					r := test(t, options(f, level))
					noFailures(t, r)
					if r.Stopped != "" {
						t.Errorf("stopped: %s", r.Stopped)
					}
					if old := len(r.Warnings) == 1 && strings.Contains(r.Warnings[0], "before amendment 1"); old != (edition == first) || len(r.Warnings) > 1 {
						t.Errorf("warnings: %q", r.Warnings)
					}
					for name, now := range f.settings() {
						if now != before[name] {
							t.Errorf("%s was %s and is %s after the run", name, before[name], now)
						}
					}
					f.mu.Lock()
					defer f.mu.Unlock()
					if level == exercise.Read && f.sets > 0 {
						t.Errorf("a run that only reads sent %d SET requests", f.sets)
					}
					if f.clock < -2 || f.clock > 2 {
						t.Errorf("the clock is %d s off after the run", f.clock)
					}
					got := byName(t, r)
					for name, want := range map[string]exercise.Verdict{
						"wind": exercise.Pass, "humidity": exercise.Pass, "preciptotals": exercise.Pass, "pavementplus": exercise.Pass, "subsurfaceplus": exercise.Pass,
						"treatment": exercise.Pass, "airquality": exercise.Pass, "schedule": exercise.NotSupported, "database": exercise.NotSupported, "log": exercise.NotSupported,
						"mobile":           map[bool]exercise.Verdict{true: exercise.Pass, false: exercise.NotApplicable}[kind == mobile],
						"staffed":          map[bool]exercise.Verdict{true: exercise.Pass, false: exercise.NotApplicable}[kind == staffed],
						"pavementsettings": map[bool]exercise.Verdict{true: exercise.Pass, false: exercise.NotTested}[level == exercise.Store],
						"refuse":           map[bool]exercise.Verdict{true: exercise.Pass, false: exercise.NotTested}[level == exercise.Store],
					} {
						if got[name].Verdict != want {
							t.Errorf("%s: %s and not %s: %s", name, got[name].Verdict, want, got[name].Why)
						}
					}
				})
			}
		}
	}
}

// broken stations, each in one way.
func number(name string, n int64) func(*fake) { return func(f *fake) { f.number(name, n) } }
func numbers(m map[string]int64) func(*fake) {
	return func(f *fake) {
		for name, n := range m {
			f.number(name, n)
		}
	}
}
func value(name string, v snmp.Value) func(*fake) { return func(f *fake) { f.put(name, v) } }
func hide(names ...string) func(*fake)            { return func(f *fake) { f.hide(names...) } }
func answer(a func(f *fake, r snmp.Request, normal answered) ([]snmp.Var, int64, int64)) func(*fake) {
	return func(f *fake) {
		f.answer = func(r snmp.Request, normal answered) ([]snmp.Var, int64, int64) { return a(f, r, normal) }
	}
}

// Every way a station is broken here has to fail the group it breaks, and
// no other.
func TestBrokenStations(t *testing.T) {
	const store = exercise.Store
	stopped := time.Now().Unix()
	for _, x := range []struct {
		name  string
		kind  string
		level exercise.Level
		do    func(f *fake)
		fails string // the names of the groups that fail
	}{
		{name: "a mandatory object is missing", do: hide("essReferenceHeight"), fails: "location"},
		{name: "no description", do: hide("essNtcipSiteDescription"), fails: "station"},
		{name: "no modules", do: hide("moduleMake"), fails: "modules"},
		{name: "a type the standard does not define", do: number("essTypeofStation", 2), fails: "station"},
		{name: "a category out of the list", do: number("essNtcipCategory", 7), fails: "station"},
		{name: "a latitude in tenths of a microdegree", do: number("essLatitude", 450000000), fails: "location"},
		{name: "a text for a number", do: value("essAtmosphericPressure", snmp.Text("10132")), fails: "pressure"},
		{name: "a wind direction above the circle", do: number("essAvgWindDirection", 400), fails: "wind"},
		{name: "an average above the strongest gust", do: number("essAvgWindSpeed", 120), fails: "wind"},
		{name: "an unknown wind situation", do: number("essWindSituation", 40), fails: "spotwind"},
		{name: "one sensor more than it counts", do: number("essNumTemperatureSensors", 2), fails: "temperature humidity"},
		{name: "the lowest temperature above the highest", do: number("essMinTemp", 170), fails: "temperature"},
		{name: "a temperature in whole degrees", do: number("essAirTemperature.1", 12), fails: "temperature humidity"},
		{name: "a dew point above the air temperature", do: number("essDewpointTemp", 150), fails: "humidity"},
		{name: "a wet bulb below the dew point", do: number("essWetbulbTemp", 40), fails: "humidity"},
		{name: "a humidity that does not belong to the dew point", do: number("essRelativeHumidity", 20), fails: "humidity"},
		{name: "a humidity over 100", do: number("essRelativeHumidity", 130), fails: "humidity"},
		{name: "rain by the rate and none by the detector", do: number("essPrecipYesNo", 2), fails: "precipitation"},
		{name: "heavy rain at a moderate rate", do: number("essPrecipSituation", 12), fails: "preciptotals"},
		{name: "less in three hours than in one", do: number("essPrecipitationThreeHours", 5), fails: "preciptotals"},
		{name: "rain that begins tomorrow", do: number("essPrecipitationStartTime", time.Now().Unix()+86400), fails: "preciprate"},
		{name: "snow deeper than the object holds", do: number("essAdjacentSnowDepth", 5000), fails: "snow"},
		{name: "more sun than the day has minutes", do: number("essTotalSun", 1500), fails: "radiation"},
		{name: "a visibility out of range", do: number("essVisibility", 2000000), fails: "visibility"},
		{name: "a pavement table without a mandatory column", do: hide("essPavementSensorError"), fails: "pavement pavementplus"},
		{name: "a pavement table with a hole", do: func(f *fake) { delete(f.values, f.oid("essSurfaceTemperature.2")) }, fails: "pavement pavementplus"},
		{name: "a surface temperature through a cut cable", do: number("essPavementSensorError.2", 4), fails: "pavement pavementplus"},
		{name: "ice on a warm road", do: number("essSurfaceStatus.1", 7), fails: "pavement"},
		{name: "water on a dry road", do: number("essSurfaceStatus.1", 3), fails: "pavementplus"},
		{name: "salt that raises the freezing point", do: number("essSurfaceFreezePoint.3", 50), fails: "pavementplus"},
		{name: "black ice on a warm road", do: number("essSurfaceBlackIceSignal.1", 3), fails: "pavementplus"},
		{name: "a soil temperature through a short circuit", do: numbers(map[string]int64{"essSubSurfaceSensorError.1": 5, "essSubSurfaceMoisture.1": 101}), fails: "subsurface"},
		{name: "soil moisture without a sensor", do: numbers(map[string]int64{"essSubSurfaceSensorError.1": 3, "essSubSurfaceTemperature.1": 1001}), fails: "subsurfaceplus"},
		{name: "a mix of 120 percent", do: number("essPercentProductMix.2", 50), fails: "treatment"},
		{name: "ozone out of range", do: number("essO3", 300), fails: "airquality"},
		{name: "an odometer that runs backwards", kind: mobile, fails: "mobile", do: answer(func(f *fake, r snmp.Request, normal answered) ([]snmp.Var, int64, int64) {
			f.number("essOdometer", 123456-int64(f.requests))
			return normal()
		})},
		{name: "a ground state out of the list", kind: staffed, do: number("essMobileObservationGroundState", 40), fails: "staffed"},
		{name: "the clock stands still", fails: "clock", do: answer(func(f *fake, r snmp.Request, normal answered) ([]snmp.Var, int64, int64) {
			out, status, index := normal()
			for i := range out {
				if out[i].OID.String() == f.oid("globalTime") {
					out[i].Value = snmp.Counter(stopped)
				}
			}
			return out, status, index
		})},
		{name: "the walk ends early", fails: "walk", do: answer(func(f *fake, r snmp.Request, normal answered) ([]snmp.Var, int64, int64) {
			out, status, index := normal()
			if r.Op == "GETNEXT" && status == 0 && out[0].OID.String() == f.oid("essVisibility") {
				return nil, snmp.NoSuchName, 1
			}
			return out, status, index
		})},
		{name: "several objects at once are refused", fails: "exchange", do: answer(func(f *fake, r snmp.Request, normal answered) ([]snmp.Var, int64, int64) {
			if r.Op == "GET" && len(r.Vars) > 3 {
				return nil, snmp.TooBig, 0
			}
			return normal()
		})},
		{name: "a slow answer", fails: "exchange", do: func(f *fake) {
			f.packet = func(n int, b []byte) []byte {
				if n == 50 {
					time.Sleep(1100 * time.Millisecond)
				}
				return b
			}
		}},

		{name: "the description cannot be changed", level: store, fails: "description", do: func(f *fake) {
			f.set = func(name string, v snmp.Value) (int64, bool) {
				if name == "essNtcipSiteDescription" {
					return snmp.NoSuchName, false
				}
				return 0, false
			}
		}},
		{name: "a setting is accepted and forgotten", level: store, fails: "pavementsettings", do: func(f *fake) {
			f.set = func(name string, v snmp.Value) (int64, bool) { return 0, name == "essPavementExposure" }
		}},
		{name: "the clock cannot be set", level: store, fails: "setclock", do: func(f *fake) {
			f.set = func(name string, v snmp.Value) (int64, bool) {
				if name == "globalTime" {
					return snmp.GenErr, false
				}
				return 0, false
			}
		}},
		{name: "a wrong value is accepted", level: store, fails: "refuse", do: func(f *fake) {
			f.set = func(name string, v snmp.Value) (int64, bool) {
				if name == "globalDaylightSaving" && v.Int == 99 {
					return 0, true
				}
				return 0, false
			}
		}},
		{name: "a wrong value gets another error", level: store, fails: "refuse", do: func(f *fake) {
			f.set = func(name string, v snmp.Value) (int64, bool) {
				if name == "globalDaylightSaving" && v.Int == 99 {
					return snmp.GenErr, false
				}
				return 0, false
			}
		}},
		{name: "half of a refused request is stored", level: store, fails: "refuse", do: answer(func(f *fake, r snmp.Request, normal answered) ([]snmp.Var, int64, int64) {
			out, status, index := normal()
			if r.Op == "SET" && status != 0 && index == 2 {
				f.values[r.Vars[0].OID.String()] = r.Vars[0].Value
			}
			return out, status, index
		})},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			if x.kind == "" {
				x.kind = automatic
			}
			f := newFake(t, amended, x.kind)
			x.do(f)
			want := map[string]bool{}
			for _, name := range strings.Fields(x.fails) {
				want[name] = true
			}
			for name, res := range byName(t, test(t, options(f, x.level))) {
				failed := res.Verdict == exercise.Fail
				if want[name] && !failed {
					t.Errorf("%s did not fail: %s: %s", name, res.Verdict, res.Why)
				}
				if failed && !want[name] {
					t.Errorf("%s failed too: %s", name, res.Why)
				}
				if failed {
					t.Logf("%s: %s", name, res.Why)
				}
			}
		})
	}
}

// What a station leaves out, and sensors without a reading, are no failures.
func TestLessThanEverything(t *testing.T) {
	for _, x := range []struct {
		name  string
		do    func(f *fake)
		group string
		want  exercise.Verdict
		says  string
	}{
		{"a part of an optional group", hide("essMaxWindGustDir"), "wind", exercise.NotSupported, "essMaxWindGustDir"},
		{"a group that is not there", hide("essAtmosphericPressure", "essPressureHeight"), "pressure", exercise.NotSupported, ""},
		{"no pavement sensors", func(f *fake) {
			f.number("numEssPavementSensors", 0)
			f.hide("essPavementSensorIndex", "essPavementSensorLocation", "essPavementType", "essPavementElevation", "essPavementExposure", "essPavementSensorType", "essSurfaceStatus",
				"essSurfaceTemperature", "essPavementTemperature", "essPavementSensorError", "essSurfaceWaterDepth", "essSurfaceSalinity", "essSurfaceConductivity", "essSurfaceFreezePoint", "essSurfaceBlackIceSignal")
		}, "pavement", exercise.NotSupported, "no pavement sensors"},
		{"the optional columns are missing", hide("essSurfaceSalinity", "essSurfaceConductivity"), "pavement", exercise.Pass, ""},
		{"no wind sensor connected", numbers(map[string]int64{"essAvgWindDirection": 361, "essAvgWindSpeed": 65535, "essMaxWindGustSpeed": 65535, "essMaxWindGustDir": 361}), "wind", exercise.NotTested, "missing reading"},
		{"one reading is missing", number("essWetbulbTemp", 1001), "humidity", exercise.Pass, "essWetbulbTemp"},
		{"a pavement sensor with a cut cable says so", numbers(map[string]int64{"essPavementSensorError.2": 4, "essSurfaceTemperature.2": 1001, "essPavementTemperature.2": 1001, "essSurfaceStatus.2": 2}), "pavement", exercise.Pass, "essSurfaceTemperature.2"},
		{"the position was never set", numbers(map[string]int64{"essLatitude": 0, "essLongitude": 0}), "location", exercise.Pass, "Atlantic"},
		{"visibility in meters", number("essVisibility", 8000), "visibility", exercise.Pass, "tenths of a meter"},
		{"it freezes and the humidity counts over ice", numbers(map[string]int64{"essAirTemperature.1": -120, "essMinTemp": -150, "essWetbulbTemp": -125, "essDewpointTemp": -140, "essRelativeHumidity": 99}), "humidity", exercise.Pass, ""},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t, amended, automatic)
			x.do(f)
			r := test(t, options(f, exercise.Read))
			noFailures(t, r)
			if got := byName(t, r)[x.group]; got.Verdict != x.want || !strings.Contains(got.Why, x.says) {
				t.Errorf("%s: %s: %s", x.group, got.Verdict, got.Why)
			}
		})
	}
}

// Weather that changes between two requests looks like a contradiction for
// a moment.
func TestPassingContradiction(t *testing.T) {
	t.Parallel()
	f := newFake(t, amended, automatic)
	asked := 0
	f.answer = func(r snmp.Request, normal answered) ([]snmp.Var, int64, int64) {
		out, status, index := normal()
		if r.Op == "GET" && len(out) == 2 && out[0].OID.String() == f.oid("essAvgWindSpeed") && out[1].OID.String() == f.oid("essMaxWindGustSpeed") {
			if asked++; asked == 1 {
				out[0].Value = snmp.Int(200)
			}
		}
		return out, status, index
	}
	noFailures(t, test(t, options(f, exercise.Read)))
	f.mu.Lock()
	defer f.mu.Unlock()
	if asked != 2 {
		t.Errorf("the wind was compared %d times", asked)
	}
}

// A station of a later version is told apart.
func TestLaterVersion(t *testing.T) {
	t.Parallel()
	f := newFake(t, amended, automatic)
	f.values["1.3.6.1.4.1.1206.4.2.5.2.15.1.0"] = snmp.Int(0)
	r := test(t, options(f, exercise.Read))
	if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "essDoorStatus") {
		t.Errorf("warnings: %q", r.Warnings)
	}
}

// A lost packet now and then is asked for again, and is not a failure.
func TestLostPackets(t *testing.T) {
	t.Parallel()
	f := newFake(t, amended, automatic)
	f.packet = func(n int, b []byte) []byte {
		if n%31 == 0 {
			return nil
		}
		return b
	}
	opt := options(f, exercise.Read)
	opt.Timeout = 100 * time.Millisecond
	noFailures(t, test(t, opt))
}

// A station that disappears ends the run, and what was not reached is not
// blamed on it.
func TestStationGone(t *testing.T) {
	t.Parallel()
	f := newFake(t, amended, automatic)
	f.packet = func(n int, b []byte) []byte {
		if n > 60 {
			return nil
		}
		return b
	}
	opt := options(f, exercise.Read)
	opt.Timeout = 100 * time.Millisecond
	r := test(t, opt)
	if !strings.Contains(r.Stopped, "stopped answering") {
		t.Errorf("stopped: %q", r.Stopped)
	}
	noFailures(t, r)
	if n := r.Count(exercise.NotSupported); n > 0 {
		t.Errorf("%d not supported, though the station was never asked", n)
	}
}

// Whoever stops a run in the middle of a change gets the old setting back.
func TestStop(t *testing.T) {
	for _, name := range []string{"essNtcipSiteDescription", "essPavementExposure.1", "essSubSurfaceSensorDepth.1"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t, amended, automatic)
			before := f.settings()
			was := f.get(name)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			f.answer = func(r snmp.Request, normal answered) ([]snmp.Var, int64, int64) {
				out, status, index := normal()
				if !f.get(name).Equal(was) {
					cancel()
				}
				return out, status, index
			}
			r, err := Test(ctx, options(f, exercise.Store), nil)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(r.Stopped, "by hand") {
				t.Errorf("stopped: %q", r.Stopped)
			}
			for name, now := range f.settings() {
				if now != before[name] {
					t.Errorf("%s was %s and is %s", name, before[name], now)
				}
			}
			noFailures(t, r)
		})
	}
}

// Expected values and required groups are the person's own tests.
func TestOwnDemands(t *testing.T) {
	t.Parallel()
	f := newFake(t, amended, automatic)
	opt := options(f, exercise.Read)
	opt.Expect = []exercise.Expectation{{Object: "numEssPavementSensors", Op: "=", Value: "3"}, {Object: "numEssSubSurfaceSensors", Op: ">=", Value: "4"}, {Object: "essNtcipCategory", Op: "=", Value: "permanent"}}
	opt.Require = []string{"log", "4.2.4", "mobile"}
	r := test(t, opt)
	for i, want := range []exercise.Verdict{exercise.Pass, exercise.Fail, exercise.Pass} {
		if r.Results[i].Verdict != want {
			t.Errorf("%s: %s, not %s", r.Results[i].Title, r.Results[i].Verdict, want)
		}
	}
	got := byName(t, r)
	for name, want := range map[string]exercise.Verdict{"log": exercise.Fail, "wind": exercise.Pass, "mobile": exercise.Fail, "schedule": exercise.NotSupported} {
		if got[name].Verdict != want {
			t.Errorf("%s: %s, not %s: %s", name, got[name].Verdict, want, got[name].Why)
		}
	}
}

func TestRefusedOptions(t *testing.T) {
	good := exercise.Options{Device: "ess", Version: 1, Address: "127.0.0.1:9", Community: "public", Timeout: 20 * time.Millisecond, WalkLimit: 10}
	for _, x := range []struct {
		says string
		do   func(o *exercise.Options)
	}{
		{"no contact", func(*exercise.Options) {}},
		{"only version 1", func(o *exercise.Options) { o.Version = 4 }},
		{"shows nothing to drivers", func(o *exercise.Options) { o.Level = exercise.Display }},
		{"nonsense", func(o *exercise.Options) { o.Require = []string{"nonsense"} }},
		{"dmsSignType", func(o *exercise.Options) {
			o.Expect = []exercise.Expectation{{Object: "dmsSignType", Op: "=", Value: "1"}}
		}},
	} {
		opt := good
		x.do(&opt)
		if _, err := Test(context.Background(), opt, nil); err == nil || !strings.Contains(err.Error(), x.says) {
			t.Errorf("%s: got %v", x.says, err)
		}
	}
}
