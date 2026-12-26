package mib

import (
	"strings"
	"testing"

	"github.com/K0I05/its-exercisers/internal/snmp"
)

func load(t *testing.T, name string) *MIB {
	t.Helper()
	m, err := Load(name)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestTables(t *testing.T) {
	for name, want := range map[string]int{"1203v1": 193, "1203v2": 310, "1203v3": 325} {
		m := load(t, name)
		if len(m.Objects) != want {
			t.Errorf("%s has %d objects, not %d", name, len(m.Objects), want)
		}
		for i, o := range m.Objects {
			if tags[o.Type] == 0 {
				t.Errorf("%s: %s has the unknown type %q", name, o.Name, o.Type)
			}
			if i > 0 && m.Objects[i-1].OID.Compare(o.OID) >= 0 {
				t.Errorf("%s: %s is out of order", name, o.Name)
			}
		}
	}
	if _, err := Load("nothing"); err == nil {
		t.Error("a table that does not exist was loaded")
	}
}

func TestLookUp(t *testing.T) {
	m := load(t, "1203v2")
	o := m.Object("dmsMessageStatus")
	found, index := m.Find(o.OID.Append(3, 50))
	if found != o || index.String() != "3.50" || m.Name(o.OID.Append(3, 50)) != "dmsMessageStatus.3.50" {
		t.Errorf("found %v index %s", found, index)
	}
	if found, _ := m.Find(snmp.OID{1, 3, 6, 1, 2, 1, 1, 1, 0}); found != nil {
		t.Errorf("found %s for an object of another standard", found.Name)
	}
}

func TestCheck(t *testing.T) {
	m := load(t, "1203v2")
	for _, x := range []struct {
		name string
		v    snmp.Value
		ok   bool
	}{
		{"dmsControlMode", snmp.Int(4), true}, {"dmsControlMode", snmp.Int(77), false}, {"dmsControlMode", snmp.Text("4"), false},
		{"dmsMsgTableSource", snmp.Octets(make([]byte, 5)), true}, {"dmsMsgTableSource", snmp.Octets(make([]byte, 6)), false},
		{"dmsMessageRunTimePriority", snmp.Int(255), true}, {"dmsMessageRunTimePriority", snmp.Int(0), false},
		{"globalTime", snmp.Counter(1), true}, {"globalTime", snmp.Int(1), false},
	} {
		if err := m.Object(x.name).Check(x.v); (err == nil) != x.ok {
			t.Errorf("%s = %s: %v", x.name, x.v, err)
		}
	}
}

func TestPasswordsAreHidden(t *testing.T) {
	for _, v := range []string{"1203v1", "1203v2", "1203v3"} {
		for _, o := range load(t, v).Objects {
			if strings.HasPrefix(o.Name, "communityName") && o.Type == "octets" && strings.Contains(o.Show(snmp.Text("secret")), "secret") {
				t.Errorf("%s: %s is shown", v, o.Name)
			}
		}
	}
}
