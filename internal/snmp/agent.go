package snmp

// Request is what a manager asked of a device.
type Request struct {
	Community string
	Op        string // GET, GETNEXT or SET
	Vars      []Var
}

// Answer plays the device's part for one packet. The tests use it to stand in
// for a device. It gives nil for a packet that cannot be read.
func Answer(packet []byte, handle func(Request) (vars []Var, status, index int64)) []byte {
	m, err := decode(packet)
	if err != nil {
		return nil
	}
	op := map[byte]string{pduGet: "GET", pduGetNext: "GETNEXT", pduSet: "SET"}[m.pdu]
	if op == "" {
		return nil
	}
	vars, status, index := handle(Request{m.community, op, m.vars})
	if status != NoError {
		vars = m.vars
	}
	m.pdu, m.vars, m.status, m.index = pduResponse, vars, status, index
	return m.encode()
}
