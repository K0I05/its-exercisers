package dms

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/K0I05/its-exercisers/internal/exercise"
	"github.com/K0I05/its-exercisers/internal/snmp"
)

func options(f *fake, level exercise.Level) exercise.Options {
	return exercise.Options{Device: "dms", Version: f.version, Address: f.address(), Community: "public", Level: level, WalkLimit: 20000, Timeout: time.Second}
}

func test(t *testing.T, f *fake, opt exercise.Options) *exercise.Report {
	t.Helper()
	r, err := Test(context.Background(), opt, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func failures(r *exercise.Report) map[string]string {
	out := map[string]string{}
	for _, x := range r.Results {
		if x.Verdict == exercise.Fail {
			out[x.Number] = x.Why
		}
	}
	return out
}

// A sign that follows the standard has no failures, and is left as it was.
func TestGoodSign(t *testing.T) {
	for version := 1; version <= 3; version++ {
		for _, level := range []exercise.Level{exercise.Read, exercise.Store, exercise.Display} {
			t.Run(fmt.Sprintf("version %d level %d", version, level), func(t *testing.T) {
				t.Parallel()
				f := newFake(t, version)
				before := f.lasting()
				r := test(t, f, options(f, level))
				for n, why := range failures(r) {
					t.Errorf("%s failed: %s", n, why)
				}
				if r.Stopped != "" || len(r.Warnings) > 0 && level != exercise.Display {
					t.Errorf("stopped %q, warnings %q", r.Stopped, r.Warnings)
				}
				if level == exercise.Read && f.sets > 0 {
					t.Errorf("a run that only reads sent %d SET requests", f.sets)
				}
				if f.face() != "HELLO" {
					t.Errorf("the face shows %q after the run", f.face())
				}
				for name, now := range f.lasting() {
					if now != before[name] {
						t.Errorf("%s was %s and is %s after the run", name, before[name], now)
					}
				}
				if n := r.Count(exercise.Pass); n < 25 {
					t.Errorf("only %d passed", n)
				}
			})
		}
	}
}

// Every way a sign is broken here has to fail the requirement it breaks.
func TestBrokenSigns(t *testing.T) {
	instance := func(f *fake, name string) string { oid, _ := f.oid(name); return oid.String() }
	replace := func(name string, v snmp.Value) func(*fake) {
		return func(f *fake) { f.put(name, v) }
	}
	hide := func(name string) func(*fake) {
		return func(f *fake) {
			o := f.mib.Object(name)
			keep := f.order[:0]
			for _, oid := range f.order {
				if oid.HasPrefix(o.OID) {
					delete(f.values, oid.String())
				} else {
					keep = append(keep, oid)
				}
			}
			f.order = keep
		}
	}
	answer := func(a func(f *fake, r snmp.Request, normal func() ([]snmp.Var, int64, int64)) ([]snmp.Var, int64, int64)) func(*fake) {
		return func(f *fake) {
			f.answer = func(r snmp.Request, normal func() ([]snmp.Var, int64, int64)) ([]snmp.Var, int64, int64) {
				return a(f, r, normal)
			}
		}
	}
	for _, x := range []struct {
		name  string
		fault string        // built into the fake
		do    func(f *fake) // or made here
		level exercise.Level
		fails string
	}{
		{name: "message CRC with its octets swapped", fault: "message crc", level: exercise.Store, fails: "3.5.2.3.3.4"},
		{name: "font version is wrong", fault: "font version", fails: "3.5.1.3.7"},
		{name: "every message is accepted", fault: "accepts all", level: exercise.Store, fails: "3.5.2.3.3.3"},
		{name: "wrong reason for a bad message", fault: "wrong reason", level: exercise.Store, fails: "3.5.2.3.3.3"},
		{name: "messages cannot be deleted", fault: "no delete", level: exercise.Store, fails: "3.5.2.3.3.3"},
		{name: "a setting is accepted and forgotten", fault: "forgets", level: exercise.Store, fails: "3.5.2.3.2.3"},
		{name: "control mode can be written", fault: "control mode", level: exercise.Store, fails: "3.5.2.1"},
		{name: "a message is shown whatever its CRC", fault: "any crc", level: exercise.Display, fails: "3.6.5.1.2"},
		{name: "priority is ignored", fault: "no priority", level: exercise.Display, fails: "3.6.5.4"},
		{name: "wrong reason for a refused activation", fault: "error code", level: exercise.Display, fails: "3.5.3.1.4.5"},
		{name: "refused activations are not reported", fault: "silent", level: exercise.Display, fails: "3.5.3.1.4.5"},
		{name: "another text is shown", fault: "wrong text", level: exercise.Display, fails: "3.5.3.2.1"},
		{name: "brightness does not follow", fault: "brightness stuck", level: exercise.Display, fails: "3.5.2.5.3"},
		{name: "a brightness table with a gap is accepted", fault: "brightness gap", level: exercise.Display, fails: "3.5.1.5.2"},
		{name: "a mandatory object is missing", do: hide("dmsSignTechnology"), fails: "3.5.1.1.1"},
		{name: "half an option", do: hide("defaultFlashOff"), fails: "3.5.2.3.2.1"},
		{name: "a value the standard does not define", do: replace("dmsSignAccess", snmp.Text("wrong type")), fails: "3.5.1.2.1.4"},
		{name: "a text for a number", do: replace("dmsSignHeight", snmp.Text("2000")), fails: "3.5.1.2.1.1"},
		{name: "a message code that is too short", do: replace("dmsMsgTableSource", snmp.Octets([]byte{2, 0, 1})), fails: "3.5.3.2.1"},
		{name: "wrong number of fonts", do: replace("numFonts", snmp.Int(3)), fails: "3.5.1.3.4"},
		{name: "a fault that is not reported", do: replace("dmsStatDoorOpen", snmp.Int(1)), fails: "3.5.3.1.2"},
		{name: "brightness above its highest level", do: replace("dmsIllumBrightLevelStatus", snmp.Int(9)), fails: "3.5.2.5.1"},
		{name: "a stored message with a wrong CRC", do: replace("dmsMessageCRC.2.1", snmp.Int(1)), fails: "3.5.2.3.3.4"},
		{name: "a character with half its bitmap", do: replace("characterBitmap.1.65", snmp.Octets([]byte{1})), fails: "3.5.1.3.4"},
		{name: "the walk goes round in circles", fails: "3.4.1.3", do: answer(func(f *fake, r snmp.Request, normal func() ([]snmp.Var, int64, int64)) ([]snmp.Var, int64, int64) {
			out, status, index := normal()
			if r.Op == "GETNEXT" && f.requests > 300 {
				return []snmp.Var{{OID: f.order[0], Value: f.values[f.order[0].String()]}}, 0, 0
			}
			return out, status, index
		})},
		{name: "the walk skips an object", fails: "3.4.1.3", do: answer(func(f *fake, r snmp.Request, normal func() ([]snmp.Var, int64, int64)) ([]snmp.Var, int64, int64) {
			out, status, index := normal()
			if r.Op == "GETNEXT" && status == 0 && out[0].OID.String() == instance(f, "dmsSignHeight") {
				r.Vars[0].OID = out[0].OID
				return f.handle(r)
			}
			return out, status, index
		})},
		{name: "an unknown object gets a value", fails: "3.4.1.1", do: answer(func(f *fake, r snmp.Request, normal func() ([]snmp.Var, int64, int64)) ([]snmp.Var, int64, int64) {
			out, status, index := normal()
			if r.Op == "GET" && status == snmp.NoSuchName {
				for _, v := range r.Vars {
					x, ok := f.values[v.OID.String()]
					if !ok {
						x = snmp.Int(0)
					}
					out = append(out, snmp.Var{OID: v.OID, Value: x})
				}
				return out, 0, 0
			}
			return out, status, index
		})},
		{name: "several objects at once are refused", fails: "3.4.1.1", do: answer(func(f *fake, r snmp.Request, normal func() ([]snmp.Var, int64, int64)) ([]snmp.Var, int64, int64) {
			if r.Op == "GET" && len(r.Vars) > 3 {
				return nil, snmp.TooBig, 0
			}
			return normal()
		})},
		{name: "the clock stands still", fails: "G.2.2.4", do: answer(func(f *fake, r snmp.Request, normal func() ([]snmp.Var, int64, int64)) ([]snmp.Var, int64, int64) {
			out, status, index := normal()
			for i := range out {
				if out[i].OID.String() == instance(f, "globalTime") {
					out[i].Value = snmp.Counter(1700000000)
				}
			}
			return out, status, index
		})},
		{name: "one slow answer", fails: "3.4.1.1", do: func(f *fake) {
			f.packet = func(n int, b []byte) []byte {
				if n == 50 {
					time.Sleep(1100 * time.Millisecond)
				}
				return b
			}
		}},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t, 2, x.fault)
			if x.do != nil {
				f.mu.Lock()
				x.do(f)
				f.mu.Unlock()
			}
			opt := options(f, x.level)
			opt.Timeout = 2 * time.Second
			r := test(t, f, opt)
			bad := failures(r)
			if bad[x.fails] == "" {
				t.Errorf("%s did not fail; these did: %v", x.fails, bad)
			}
			t.Logf("%d failed; %s: %s", len(bad), x.fails, bad[x.fails])
		})
	}
}

// A lost packet now and then is asked for again, and is not a failure.
func TestLostPackets(t *testing.T) {
	t.Parallel()
	f := newFake(t, 2)
	f.packet = func(n int, b []byte) []byte {
		if n%97 == 0 {
			return nil
		}
		return b
	}
	opt := options(f, exercise.Read)
	opt.Timeout = 50 * time.Millisecond
	for n, why := range failures(test(t, f, opt)) {
		t.Errorf("%s failed: %s", n, why)
	}
}

// A sign that disappears ends the run, and what was not reached is not
// blamed on the sign.
func TestSignGone(t *testing.T) {
	t.Parallel()
	f := newFake(t, 2)
	f.packet = func(n int, b []byte) []byte {
		if n > 1000 {
			return nil
		}
		return b
	}
	opt := options(f, exercise.Read)
	opt.Timeout = 50 * time.Millisecond
	r := test(t, f, opt)
	if !strings.Contains(r.Stopped, "stopped answering") {
		t.Errorf("stopped: %q", r.Stopped)
	}
	for n, why := range failures(r) {
		t.Errorf("%s failed: %s", n, why)
	}
	if n := r.Count(exercise.NotSupported); n > 0 {
		t.Errorf("%d not supported, though the sign was never asked", n)
	}
}

// Whoever stops a run while a test message is on gets the old one back.
func TestStop(t *testing.T) {
	for _, when := range []string{"TEST", ""} {
		t.Run("while the face shows "+when, func(t *testing.T) {
			t.Parallel()
			f := newFake(t, 2)
			before := f.lasting()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			f.answer = func(r snmp.Request, normal func() ([]snmp.Var, int64, int64)) ([]snmp.Var, int64, int64) {
				if string(f.get("dmsMessageMultiString.5.1").Bytes) == when {
					cancel()
				}
				return normal()
			}
			r, err := Test(ctx, options(f, exercise.Display), nil)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(r.Stopped, "by hand") {
				t.Errorf("stopped: %q", r.Stopped)
			}
			if f.face() != "HELLO" {
				t.Errorf("the face shows %q", f.face())
			}
			for name, now := range f.lasting() {
				if now != before[name] {
					t.Errorf("%s was %s and is %s", name, before[name], now)
				}
			}
			for n, why := range failures(r) {
				t.Errorf("%s failed: %s", n, why)
			}
		})
	}
}

// A message table without an empty place is left alone.
func TestNoEmptyMessage(t *testing.T) {
	t.Parallel()
	f := newFake(t, 2)
	for _, m := range append(count(5, "3.%d"), count(2, "4.%d")...) {
		f.message(m, "KEEP", "someone", 9)
	}
	f.countMessages()
	before := f.lasting()
	r := test(t, f, options(f, exercise.Display))
	for n, why := range failures(r) {
		t.Errorf("%s failed: %s", n, why)
	}
	for name, now := range f.lasting() {
		if now != before[name] {
			t.Errorf("%s was %s and is %s", name, before[name], now)
		}
	}
	if len(r.Warnings) == 0 {
		t.Error("nothing says that messages were not tested")
	}
}

// Under local control the exerciser keeps its hands off.
func TestLocalControl(t *testing.T) {
	t.Parallel()
	f := newFake(t, 2)
	f.put("dmsControlMode", snmp.Int(2))
	test(t, f, options(f, exercise.Display))
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.get("dmsActivateMessage").Bytes) > 0 && f.number("dmsMessageTimeRemaining") != 65535 {
		t.Error("a message was shown on a sign under local control")
	}
}

// Expected values and required options are the person's own tests.
func TestOwnDemands(t *testing.T) {
	t.Parallel()
	f := newFake(t, 2)
	opt := options(f, exercise.Read)
	opt.Expect = []exercise.Expectation{{Object: "vmsSignWidthPixels", Op: "=", Value: "60"}, {Object: "numFonts", Op: ">=", Value: "4"}, {Object: "dmsSignType", Op: "=", Value: "vmsFull"}}
	opt.Require = []string{"log"}
	r := test(t, f, opt)
	want := []exercise.Verdict{exercise.Pass, exercise.Fail, exercise.Pass}
	for i, v := range want {
		if r.Results[i].Verdict != v {
			t.Errorf("%s: %s, not %s", r.Results[i].Title, r.Results[i].Verdict, v)
		}
	}
	if opt.Require = []string{"nonsense"}; true {
		if _, err := Test(context.Background(), opt, nil); err == nil {
			t.Error("an unknown name was accepted")
		}
	}
}

func TestNobodyThere(t *testing.T) {
	t.Parallel()
	opt := exercise.Options{Device: "dms", Version: 2, Address: "127.0.0.1:9", Community: "public", Timeout: 20 * time.Millisecond, WalkLimit: 10}
	if _, err := Test(context.Background(), opt, nil); err == nil || !strings.Contains(err.Error(), "no contact") {
		t.Errorf("got %v", err)
	}
}
