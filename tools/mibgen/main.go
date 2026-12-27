// Command mibgen turns the published NTCIP MIB files into the small tables
// that the exerciser is built with, one line for each object.
//
//	go run ./tools/mibgen -out internal/mib/data/1203v3.tsv -title "NTCIP 1203 v03, NTCIP 1201 v03 and NTCIP 1103 v03" a.mib b.mib ...
//
// The tables hold only what a machine needs: the name, the object
// identifier, the syntax, the access, the status and the index. The
// exerciser's idea of an object therefore comes from the standard itself
// and not from anybody's reading of it.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type object struct {
	name, parent, sub             string
	syntax, access, status, index string
}

var (
	comment    = regexp.MustCompile(`--.*`)
	lead       = regexp.MustCompile(`(?m)^[ \t]*--.*$`)
	quoted     = regexp.MustCompile(`(?s)DESCRIPTION\s*"[^"]*"`)
	node       = regexp.MustCompile(`(?m)([A-Za-z][\w-]*)\s+OBJECT\s+IDENTIFIER\s*::=\s*\{\s*([\w-]+)\s+(\d+)\s*\}`)
	objectType = regexp.MustCompile(`(?s)([a-z][\w-]*)\s+OBJECT-TYPE\s+SYNTAX\s+(.*?)\s+ACCESS\s+([\w-]+)\s+STATUS\s+([\w-]+)(.*?)::=\s*\{\s*([\w-]+)\s+(\d+)\s*\}`)
	alias      = regexp.MustCompile(`(?m)^\s*([A-Z][\w-]*)\s*::=\s*((?:OCTET STRING|INTEGER|DisplayString|OwnerString)[^\n]*)`)
	indexed    = regexp.MustCompile(`(?s)INDEX\s*\{([^}]*)\}`)
	spaces     = regexp.MustCompile(`\s+`)
	enumerated = regexp.MustCompile(`([A-Za-z][\w-]*)\s*\(\s*(\d+)\s*\)`)
	span       = regexp.MustCompile(`(-?\w+)\s*(?:\.\.\s*(-?\w+))?`)
)

// aliases are the named types that NTCIP 8004 and the RFCs define.
var aliases = map[string]string{
	"DisplayString": "OCTET STRING (SIZE (0..255))",
	"OwnerString":   "OCTET STRING (SIZE (0..127))",
	"OerString":     "OCTET STRING",
	"Byte":          "INTEGER (-128..127)",
	"Ubyte":         "INTEGER (0..255)",
	"Short":         "INTEGER (-32768..32767)",
	"Ushort":        "INTEGER (0..65535)",
	"Long":          "INTEGER (-2147483648..2147483647)",
	"BITMAP8":       "OCTET STRING (SIZE (1))",
	"BITMAP16":      "OCTET STRING (SIZE (2))",
	"BITMAP32":      "OCTET STRING (SIZE (4))",
	"PhysAddress":   "OCTET STRING",
}

func main() {
	log.SetFlags(0)
	out := flag.String("out", "", "file to write")
	title := flag.String("title", "", "standards that the files come from")
	flag.Parse()

	nodes := map[string]string{
		"enterprises": "1.3.6.1.4.1", "nema": "1.3.6.1.4.1.1206",
		"nemaExperimental": "1.3.6.1.4.1.1206.2", "devices": "1.3.6.1.4.1.1206.4.2",
		"profiles": "1.3.6.1.4.1.1206.4.1.2", "layers": "1.3.6.1.4.1.1206.4.1.1",
		"dms": "1.3.6.1.4.1.1206.4.2.3", "ess": "1.3.6.1.4.1.1206.4.2.5", "global": "1.3.6.1.4.1.1206.4.2.6",
	}
	var objects []object
	type child struct{ parent, sub string }
	parents := map[string]child{}
	for _, path := range flag.Args() {
		raw, err := os.ReadFile(path)
		if err != nil {
			log.Fatal(err)
		}
		// Lines that are all comment go first, because some hold a single
		// quotation mark. Then the descriptions, whose prose has "--" and
		// "::=" in it. Then the comments behind something else.
		text := lead.ReplaceAllString(strings.ReplaceAll(string(raw), "\r", ""), "")
		text = quoted.ReplaceAllString(text, `DESCRIPTION ""`)
		text = comment.ReplaceAllString(text, "")
		for _, m := range alias.FindAllStringSubmatch(text, -1) {
			if aliases[m[1]] == "" {
				aliases[m[1]] = strings.TrimSpace(m[2])
			}
		}
		for _, m := range node.FindAllStringSubmatch(text, -1) {
			parents[m[1]] = child{m[2], m[3]}
		}
		for _, m := range objectType.FindAllStringSubmatch(text, -1) {
			o := object{name: m[1], syntax: spaces.ReplaceAllString(m[2], " "), access: m[3], status: m[4], parent: m[6], sub: m[7]}
			if i := indexed.FindStringSubmatch(m[5]); i != nil {
				o.index = strings.ReplaceAll(spaces.ReplaceAllString(i[1], ""), ",", " ")
			}
			parents[o.name] = child{o.parent, o.sub}
			objects = append(objects, o)
		}
	}
	var resolve func(string) string
	resolve = func(name string) string {
		if oid := nodes[name]; oid != "" {
			return oid
		}
		p, ok := parents[name]
		if !ok {
			return ""
		}
		oid := resolve(p.parent)
		if oid == "" {
			return ""
		}
		nodes[name] = oid + "." + p.sub
		return nodes[name]
	}
	index := map[string]string{}
	for _, o := range objects {
		if o.index != "" {
			index[o.name] = o.index
		}
	}
	var lines []string
	seen := map[string]bool{}
	for _, o := range objects {
		oid := resolve(o.name)
		if oid == "" {
			log.Printf("%s: parent %s unknown, left out", o.name, o.parent)
			continue
		}
		if seen[oid] {
			continue
		}
		seen[oid] = true
		if o.access == "not-accessible" {
			continue
		}
		kind, sizes, enums := parse(o.syntax)
		if kind == "" {
			log.Printf("%s: syntax %q not understood", o.name, o.syntax)
			continue
		}
		lines = append(lines, strings.Join([]string{o.name, oid, kind, sizes, enums, o.access, o.status, index[o.parent]}, "\t"))
	}
	sort.Slice(lines, func(i, j int) bool { return less(strings.Split(lines[i], "\t")[1], strings.Split(lines[j], "\t")[1]) })
	head := "# Derived from " + *title + ". Used by permission of AASHTO / ITE / NEMA.\n" +
		"# Written by tools/mibgen from the published MIB files; do not edit.\n" +
		"# name\toid\ttype\trange or size\tenumeration\taccess\tstatus\tindex\n"
	if err := os.WriteFile(*out, []byte(head+strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Println(*out, len(lines), "objects")
}

// parse reads a syntax into its base type, its ranges ("0..255|300") and
// its enumeration ("other=1 none=2").
func parse(s string) (kind, ranges, enums string) {
	if first, rest, _ := strings.Cut(s, " "); aliases[first] != "" {
		k, r, e := parse(aliases[first])
		if strings.Contains(rest, "(") {
			_, r, _ = parse("OCTET STRING " + rest)
		}
		return k, r, e
	}
	switch {
	case strings.HasPrefix(s, "INTEGER"):
		if i := strings.Index(s, "{"); i >= 0 {
			var list []string
			for _, m := range enumerated.FindAllStringSubmatch(s[i:], -1) {
				list = append(list, m[1]+"="+m[2])
			}
			return "integer", "", strings.Join(list, " ")
		}
		return "integer", bounds(strings.TrimPrefix(s, "INTEGER")), ""
	case strings.HasPrefix(s, "OCTET STRING"):
		return "octets", bounds(strings.ReplaceAll(strings.TrimPrefix(s, "OCTET STRING"), "SIZE", "")), ""
	case strings.HasPrefix(s, "OBJECT IDENTIFIER"):
		return "oid", "", ""
	case strings.HasPrefix(s, "IpAddress"), strings.HasPrefix(s, "NetworkAddress"):
		return "ipaddress", "", ""
	case strings.HasPrefix(s, "Counter"):
		return "counter", "", ""
	case strings.HasPrefix(s, "Gauge"):
		return "gauge", "", ""
	case strings.HasPrefix(s, "TimeTicks"):
		return "timeticks", "", ""
	case strings.HasPrefix(s, "Opaque"):
		return "opaque", "", ""
	}
	return "", "", ""
}

func bounds(s string) string {
	var list []string
	for _, part := range strings.Split(strings.Trim(strings.NewReplacer("(", " ", ")", " ").Replace(s), " "), "|") {
		m := span.FindStringSubmatch(part)
		if m == nil {
			continue
		}
		if m[2] == "" {
			m[2] = m[1]
		}
		if _, err := strconv.ParseInt(m[1], 10, 64); err != nil {
			continue
		}
		if _, err := strconv.ParseInt(m[2], 10, 64); err != nil {
			continue
		}
		list = append(list, m[1]+".."+m[2])
	}
	return strings.Join(list, "|")
}

func less(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range min(len(x), len(y)) {
		if x[i] != y[i] {
			p, _ := strconv.Atoi(x[i])
			q, _ := strconv.Atoi(y[i])
			return p < q
		}
	}
	return len(x) < len(y)
}
