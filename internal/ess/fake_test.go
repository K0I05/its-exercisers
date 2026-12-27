package ess

import (
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/K0I05/its-exercisers/internal/mib"
	"github.com/K0I05/its-exercisers/internal/snmp"
)

// fake is a small weather station that follows version 1 of the standard,
// for the tests of the exerciser. A test breaks it in one way and looks
// whether that is found.
type fake struct {
	mib *mib.MIB

	mu       sync.Mutex
	values   map[string]snmp.Value
	order    []snmp.OID
	clock    int64 // seconds ahead of this computer
	sets     int
	requests int

	// Ways to be broken.
	answer reply
	packet func(n int, b []byte) []byte // changes or drops an answer
	set    func(name string, v snmp.Value) (status int64, done bool)

	conn  net.PacketConn
	start sync.Once
}

type answered func() ([]snmp.Var, int64, int64)
type reply func(r snmp.Request, normal answered) ([]snmp.Var, int64, int64)

// Two objects tell the kind of station: its type and its category.
const (
	automatic = "automatic"
	mobile    = "mobile"
	staffed   = "staffed"
)

// newFake makes a station by the object table of one edition of version 1.
func newFake(t *testing.T, edition, kind string) *fake {
	t.Helper()
	m, err := mib.Load(edition)
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{mib: m, values: map[string]snmp.Value{}}
	f.fill()
	switch kind {
	case mobile:
		f.number("essNtcipCategory", 4)
	case staffed:
		f.number("essTypeofStation", 1)
	}
	if kind != mobile {
		f.hide("essVehicleSpeed", "essVehicleBearing", "essOdometer", "essMobileFriction")
	}
	if kind != staffed {
		f.hide("essCloudSituation", "essMobileObservationGroundState", "essMobileObservationPavement")
	}
	if f.conn, err = net.ListenPacket("udp", "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.conn.Close() })
	return f
}

// address switches the station on. It has to be in its final state by then.
func (f *fake) address() string {
	f.start.Do(func() {
		f.order = f.order[:0]
		for k := range f.values {
			oid, _ := snmp.ParseOID(k)
			f.order = append(f.order, oid)
		}
		slices.SortFunc(f.order, snmp.OID.Compare)
		go f.serve()
	})
	return f.conn.LocalAddr().String()
}

func (f *fake) serve() {
	buf := make([]byte, 65535)
	for n := 1; ; n++ {
		size, from, err := f.conn.ReadFrom(buf)
		if err != nil {
			return
		}
		out := snmp.Answer(buf[:size], func(r snmp.Request) ([]snmp.Var, int64, int64) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.requests++
			if r.Op == "SET" {
				f.sets++
			}
			normal := func() ([]snmp.Var, int64, int64) { return f.handle(r) }
			if f.answer != nil {
				return f.answer(r, normal)
			}
			return normal()
		})
		if f.packet != nil {
			out = f.packet(n, out)
		}
		if out != nil {
			f.conn.WriteTo(out, from)
		}
	}
}

func (f *fake) oid(name string) string {
	base, index, has := strings.Cut(name, ".")
	o := f.mib.Object(base)
	if o == nil {
		panic("no object " + name)
	}
	if !has {
		return o.OID.Append(0).String()
	}
	return o.OID.String() + "." + index
}

func (f *fake) put(name string, v snmp.Value) { f.values[f.oid(name)] = v }
func (f *fake) number(name string, n int64)   { f.put(name, f.like(name, n)) }
func (f *fake) get(name string) snmp.Value    { return f.values[f.oid(name)] }

// like gives a number the type that the object has.
func (f *fake) like(name string, n int64) snmp.Value {
	base, _, _ := strings.Cut(name, ".")
	switch f.mib.Object(base).Type {
	case "counter":
		return snmp.Counter(n)
	case "gauge":
		return snmp.Value{Tag: snmp.TagGauge, Int: n}
	}
	return snmp.Int(n)
}

// hide takes objects away, with all their rows.
func (f *fake) hide(names ...string) {
	for _, name := range names {
		prefix := f.mib.Object(name).OID.String() + "."
		for k := range f.values {
			if strings.HasPrefix(k, prefix) {
				delete(f.values, k)
			}
		}
	}
}

func (f *fake) fill() {
	for name, text := range map[string]string{
		"essNtcipSiteDescription": "Test hill", "moduleMake.1": "Test", "moduleModel.1": "Fake", "moduleVersion.1": "1",
		"essPavementSensorLocation.1": "driving lane", "essPavementSensorLocation.2": "bridge deck", "essPavementSensorLocation.3": "shoulder",
		"essSubSurfaceSensorLocation.1": "driving lane",
	} {
		f.put(name, snmp.Text(text))
	}
	f.put("moduleDeviceNode.1", snmp.Identifier(f.mib.Object("essTypeofStation").OID[:10]))
	for name, n := range map[string]int64{
		"globalMaxModules": 1, "moduleNumber.1": 1, "moduleType.1": 2, "globalTime": 0, "globalDaylightSaving": 3, "globalLocalTimeDifferential": -14400,
		"essTypeofStation": 0, "essNtcipCategory": 2, "essLatitude": 45000000, "essLongitude": -63000000, "essReferenceHeight": 120,
		"essPressureHeight": 2, "essAtmosphericPressure": 10132,
		"essWindSensorHeight": 10, "essAvgWindDirection": 270, "essAvgWindSpeed": 52, "essMaxWindGustSpeed": 81, "essMaxWindGustDir": 280,
		"essWindSituation": 5, "essSpotWindDirection": 265, "essSpotWindSpeed": 60,
		"essNumTemperatureSensors": 1, "essTemperatureSensorIndex.1": 1, "essTemperatureSensorHeight.1": 2, "essAirTemperature.1": 125,
		"essWetbulbTemp": 100, "essDewpointTemp": 77, "essMaxTemp": 160, "essMinTemp": 40, "essRelativeHumidity": 72,
		"essPrecipYesNo": 1, "essPrecipRate": 10, "essPrecipSituation": 11, "essSnowfallAccumRate": 0, // 3.6 mm an hour
		"essPrecipitationOneHour": 20, "essPrecipitationThreeHours": 31, "essPrecipitationSixHours": 31, "essPrecipitationTwelveHours": 31, "essPrecipitation24Hours": 90,
		"essPrecipitationStartTime": time.Now().Unix() - 3600, "essPrecipitationEndTime": time.Now().Unix() - 40000,
		"essWaterDepth": 12, "essAdjacentSnowDepth": 0, "essRoadwaySnowDepth": 0, "essRoadwaySnowPackDepth": 0, "essIceThickness": 0,
		"essSolarRadiation": 800, "essTotalSun": 95, "essVisibility": 80000, "essVisibilitySituation": 3, "essCloudSituation": 2,
		"numEssPavementSensors": 3, "numEssSubSurfaceSensors": 1,
		"essSubSurfaceSensorIndex.1": 1, "essSubSurfaceType.1": 6, "essSubSurfaceSensorDepth.1": 40, "essSubSurfaceTemperature.1": 88, "essSubSurfaceMoisture.1": 30, "essSubSurfaceSensorError.1": 2,
		"essVehicleSpeed": 60, "essVehicleBearing": 90, "essOdometer": 123456, "essMobileFriction": 80,
		"essMobileObservationGroundState": 4, "essMobileObservationPavement": 3,
		"numEssTreatments": 2, "essPavementTreatmentIndex.1": 1, "essPaveTreatProductType.1": 8, "essPaveTreatProductForm.1": 2, "essPercentProductMix.1": 70,
		"essPavementTreatmentIndex.2": 2, "essPaveTreatProductType.2": 2, "essPaveTreatProductForm.2": 2, "essPercentProductMix.2": 30,
		"essPaveTreatmentAmount": 40, "essPaveTreatmentWidth": 4,
		"essCO": 1, "essCO2": 40000, "essNO": 1, "essNO2": 20, "essSO2": 3, "essO3": 30, "essPM10": 15,
	} {
		f.number(name, n)
	}
	if f.mib.Object("essNtcipNum") != nil { // only before amendment 1
		f.put("essNtcipNum", snmp.Value{Tag: snmp.TagIPAddress, Bytes: []byte{127, 0, 0, 1}})
	}
	for row := 1; row <= 3; row++ {
		for name, n := range map[string]int64{
			"essPavementSensorIndex": int64(row), "essPavementType": 3, "essPavementElevation": 0, "essPavementExposure": 100, "essPavementSensorType": 2,
			"essSurfaceStatus": 5, "essSurfaceTemperature": 118, "essPavementTemperature": 110, "essPavementSensorError": 2,
			"essSurfaceWaterDepth": 1, "essSurfaceSalinity": 0, "essSurfaceConductivity": 0, "essSurfaceFreezePoint": 0, "essSurfaceBlackIceSignal": 2,
		} {
			f.number(name+"."+strconv.Itoa(row), n)
		}
	}
}

// settings are the values that have to be there again after a run.
func (f *fake) settings() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for k, v := range f.values {
		oid, _ := snmp.ParseOID(k)
		if o, _ := f.mib.Find(oid); o.Writable && o.Name != "globalTime" {
			out[o.Name+" "+k] = v.String()
		}
	}
	return out
}

func (f *fake) handle(r snmp.Request) (out []snmp.Var, status, index int64) {
	f.put("globalTime", snmp.Counter(time.Now().Unix()+f.clock))
	switch r.Op {
	case "GET":
		for i, v := range r.Vars {
			x, ok := f.values[v.OID.String()]
			if !ok {
				return nil, snmp.NoSuchName, int64(i + 1)
			}
			out = append(out, snmp.Var{OID: v.OID, Value: x})
		}
	case "GETNEXT":
		for i, v := range r.Vars {
			n, found := slices.BinarySearchFunc(f.order, v.OID, snmp.OID.Compare)
			if found {
				n++
			}
			if n == len(f.order) {
				return nil, snmp.NoSuchName, int64(i + 1)
			}
			out = append(out, snmp.Var{OID: f.order[n], Value: f.values[f.order[n].String()]})
		}
	case "SET":
		// First look whether all of them can be stored, then store them.
		for i, v := range r.Vars {
			_, ok := f.values[v.OID.String()]
			o, _ := f.mib.Find(v.OID)
			if !ok || !o.Writable {
				return nil, snmp.NoSuchName, int64(i + 1)
			}
			if f.set != nil {
				if status, done := f.set(o.Name, v.Value); status != 0 {
					return nil, status, int64(i + 1)
				} else if done {
					return r.Vars, 0, 0
				}
			}
			if o.Check(v.Value) != nil {
				return nil, snmp.BadValue, int64(i + 1)
			}
		}
		for _, v := range r.Vars {
			if o, _ := f.mib.Find(v.OID); o.Name == "globalTime" {
				f.clock = v.Value.Int - time.Now().Unix()
			}
			f.values[v.OID.String()] = v.Value
		}
		out = r.Vars
	}
	return
}
