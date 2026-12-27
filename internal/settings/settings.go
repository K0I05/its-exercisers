// Package settings turns what a person types, on the command line or in the
// form, into the options of a test.
package settings

import (
	"context"
	"fmt"
	"net"
	"regexp"
	"strings"
	"time"

	"github.com/K0I05/its-exercisers/internal/dms"
	"github.com/K0I05/its-exercisers/internal/ess"
	"github.com/K0I05/its-exercisers/internal/exercise"
)

// Address adds the usual SNMP port when none is given.
func Address(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fmt.Errorf("give the address of the device, such as 10.0.0.5 or 10.0.0.5:161")
	}
	if ip := net.ParseIP(strings.Trim(s, "[]")); ip != nil {
		return net.JoinHostPort(ip.String(), "161"), nil
	}
	if host, port, err := net.SplitHostPort(s); err == nil && host != "" && port != "" && !strings.ContainsAny(s, " /") {
		return s, nil
	}
	if strings.ContainsAny(s, " /:") {
		return "", fmt.Errorf("%q is not an address; write 10.0.0.5 or 10.0.0.5:161", s)
	}
	return net.JoinHostPort(s, "161"), nil
}

var expectation = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]*(?:\.\d+)*)\s*(>=|<=|=)\s*(.*)$`)

// Expectations reads lines such as "vmsSignWidthPixels = 128" or
// "numFonts >= 4". A line that starts with # is a comment.
func Expectations(text string) ([]exercise.Expectation, error) {
	var out []exercise.Expectation
	for n, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		m := expectation.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("expected values, line %d: write an object, then =, >= or <=, then a value, such as: vmsSignWidthPixels = 128", n+1)
		}
		out = append(out, exercise.Expectation{Object: m[1], Op: m[2], Value: strings.Trim(m[3], `"`)})
	}
	return out, nil
}

// Names splits a list on commas and spaces.
func Names(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\r' || r == '\t' })
}

// Run starts the test for the chosen kind of device.
func Run(ctx context.Context, opt exercise.Options, progress func(string)) (*exercise.Report, error) {
	if opt.WalkLimit <= 0 {
		opt.WalkLimit = 20000
	}
	if opt.Community == "" {
		opt.Community = "public"
	}
	switch opt.Device {
	case "dms":
		return dms.Test(ctx, opt, progress)
	case "ess":
		return ess.Test(ctx, opt, progress)
	}
	return nil, fmt.Errorf("there are no tests for device type %q yet; message signs are \"dms\" and weather stations \"ess\"", opt.Device)
}

// FileName suggests a name for the report.
func FileName(r *exercise.Report) string {
	host, _, _ := net.SplitHostPort(r.Options.Address)
	safe := regexp.MustCompile(`[^A-Za-z0-9.-]+`).ReplaceAllString(host, "-")
	return fmt.Sprintf("%s-v%d-%s-%s.xlsx", r.Options.Device, r.Options.Version, strings.Trim(safe, "-"), r.Started.Format("20060102-150405"))
}

// Summary is the outcome in a few lines.
func Summary(r *exercise.Report) string {
	var b strings.Builder
	for _, v := range exercise.Verdicts {
		fmt.Fprintf(&b, "%-15s %d\n", v, r.Count(v))
	}
	for _, x := range r.Results {
		if x.Verdict == exercise.Fail {
			fmt.Fprintf(&b, "\nFailed: %s %s\n  %s\n", x.Number, x.Title, x.Why)
		}
	}
	return b.String()
}

// DefaultTimeout is how long to wait for an answer.
const DefaultTimeout = 3 * time.Second
