// Package mib knows the objects that the standards define: their names,
// numbers, types and allowed values. The tables under data come from the MIB
// files NTCIP publishes; tools/mibgen writes them.
package mib

import (
	"embed"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/K0I05/its-exercisers/internal/snmp"
)

//go:embed data/*.tsv
var data embed.FS

// Range is an inclusive span of numbers or lengths.
type Range struct{ Min, Max int64 }

// Object is one object type.
type Object struct {
	Name     string
	OID      snmp.OID
	Type     string // integer, octets, oid, ipaddress, counter, gauge, timeticks, opaque
	Ranges   []Range
	Enum     map[int64]string
	Writable bool
	Optional bool     // STATUS optional or deprecated in the MIB
	Index    []string // empty for a scalar

	// What a device package may add, to show values to people.
	Missing *int64  // the value that stands for "no reading"
	Divisor float64 // of the number, to get to Unit
	Unit    string
}

// Scalar reports whether there is just one of it.
func (o *Object) Scalar() bool { return len(o.Index) == 0 }

// MIB is the set of objects of one version of a standard.
type MIB struct {
	Objects []*Object // in object identifier order
	byName  map[string]*Object
}

// Load reads one of the tables, such as "1203v3".
func Load(name string) (*MIB, error) {
	raw, err := data.ReadFile("data/" + name + ".tsv")
	if err != nil {
		return nil, fmt.Errorf("no object table named %q", name)
	}
	m := &MIB{byName: map[string]*Object{}}
	for n, line := range strings.Split(string(raw), "\n") {
		if line == "" || line[0] == '#' {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 8 {
			return nil, fmt.Errorf("%s line %d: %d columns", name, n+1, len(f))
		}
		o := &Object{Name: f[0], Type: f[2], Writable: f[5] == "read-write" || f[5] == "write-only", Optional: f[6] != "mandatory", Index: strings.Fields(f[7])}
		if o.OID, err = snmp.ParseOID(f[1]); err != nil {
			return nil, fmt.Errorf("%s line %d: %w", name, n+1, err)
		}
		for _, r := range strings.Split(f[3], "|") {
			if r == "" {
				continue
			}
			lo, hi, _ := strings.Cut(r, "..")
			a, err1 := strconv.ParseInt(lo, 10, 64)
			b, err2 := strconv.ParseInt(hi, 10, 64)
			if err1 != nil || err2 != nil {
				return nil, fmt.Errorf("%s line %d: range %q", name, n+1, r)
			}
			o.Ranges = append(o.Ranges, Range{a, b})
		}
		for _, e := range strings.Fields(f[4]) {
			label, number, _ := strings.Cut(e, "=")
			v, err := strconv.ParseInt(number, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("%s line %d: enumeration %q", name, n+1, e)
			}
			if o.Enum == nil {
				o.Enum = map[int64]string{}
			}
			o.Enum[v] = label
		}
		m.Objects = append(m.Objects, o)
		m.byName[o.Name] = o
	}
	sort.Slice(m.Objects, func(i, j int) bool { return m.Objects[i].OID.Compare(m.Objects[j].OID) < 0 })
	return m, nil
}

// Object finds an object by name, nil when this version has none.
func (m *MIB) Object(name string) *Object { return m.byName[name] }

// Find gives the object an instance belongs to, and the numbers behind it.
func (m *MIB) Find(oid snmp.OID) (*Object, snmp.OID) {
	i := sort.Search(len(m.Objects), func(i int) bool { return m.Objects[i].OID.Compare(oid) > 0 })
	if i > 0 && oid.HasPrefix(m.Objects[i-1].OID) {
		o := m.Objects[i-1]
		return o, oid[len(o.OID):]
	}
	return nil, nil
}

// Name shows an instance as name.index, or as numbers when it is not known.
func (m *MIB) Name(oid snmp.OID) string {
	o, index := m.Find(oid)
	if o == nil {
		return oid.String()
	}
	if len(index) == 0 {
		return o.Name
	}
	return o.Name + "." + index.String()
}

var tags = map[string]byte{
	"integer": snmp.TagInteger, "octets": snmp.TagOctets, "oid": snmp.TagOID,
	"ipaddress": snmp.TagIPAddress, "counter": snmp.TagCounter, "gauge": snmp.TagGauge,
	"timeticks": snmp.TagTimeTicks, "opaque": snmp.TagOpaque,
}

// Allowed says in words which values the object can have.
func (o *Object) Allowed() string {
	kind := map[string]string{"integer": "number", "octets": "octet string", "oid": "object identifier", "ipaddress": "IP address"}[o.Type]
	if kind == "" {
		kind = o.Type
	}
	if o.Enum != nil {
		keys := make([]int64, 0, len(o.Enum))
		for k := range o.Enum {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = fmt.Sprintf("%s (%d)", o.Enum[k], k)
		}
		return strings.Join(parts, ", ")
	}
	var parts []string
	for _, r := range o.Ranges {
		if r.Min == r.Max {
			parts = append(parts, strconv.FormatInt(r.Min, 10))
		} else {
			parts = append(parts, fmt.Sprintf("%d to %d", r.Min, r.Max))
		}
	}
	if parts == nil {
		return kind
	}
	if o.Type == "octets" {
		return strings.Join(parts, " or ") + " octets"
	}
	return kind + " " + strings.Join(parts, " or ")
}

// Check compares a value with the object's syntax.
func (o *Object) Check(v snmp.Value) error {
	if want := tags[o.Type]; v.Tag != want {
		return fmt.Errorf("sent as %s, the standard says %s", v.TypeName(), snmp.Value{Tag: want}.TypeName())
	}
	if o.Enum != nil {
		if _, ok := o.Enum[v.Int]; !ok {
			return fmt.Errorf("%d is not one of the values the standard defines", v.Int)
		}
		return nil
	}
	n, what := v.Int, "value"
	if o.Type == "octets" {
		n, what = int64(len(v.Bytes)), "length"
	}
	if len(o.Ranges) == 0 {
		return nil
	}
	for _, r := range o.Ranges {
		if n >= r.Min && n <= r.Max {
			return nil
		}
	}
	return fmt.Errorf("%s %d is outside what the standard allows (%s)", what, n, o.Allowed())
}

// Secret reports whether values of the object are passwords, which a report
// must not show.
func (o *Object) Secret() bool {
	return o.Name == "communityNameAdmin" || o.Name == "communityNameUser"
}

// Show writes a value for people, with the meaning of an enumeration.
func (o *Object) Show(v snmp.Value) string {
	if o.Secret() && v.Tag == snmp.TagOctets {
		return "(hidden: a password)"
	}
	if v.Tag == snmp.TagInteger && o.Enum != nil {
		if name, ok := o.Enum[v.Int]; ok {
			return fmt.Sprintf("%s (%d)", name, v.Int)
		}
	}
	if !v.IsNumber() {
		return v.String()
	}
	if o.Missing != nil && v.Int == *o.Missing {
		return v.String() + " (no reading)"
	}
	if o.Unit != "" && o.Divisor == 1 {
		return v.String() + " " + o.Unit
	}
	if o.Unit != "" {
		return fmt.Sprintf("%s (%s %s)", v, strconv.FormatFloat(float64(v.Int)/o.Divisor, 'f', -1, 64), o.Unit)
	}
	return v.String()
}

// Hint says how to write a number that the object holds in a small unit.
func (o *Object) Hint() string {
	if o.Unit == "" || o.Divisor == 1 {
		return ""
	}
	return fmt.Sprintf("; it is sent as %s times the value in %s", strconv.FormatFloat(o.Divisor, 'f', -1, 64), o.Unit)
}
