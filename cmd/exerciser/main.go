// Command exerciser tests a traffic device against its NTCIP standard and
// writes an Excel report. Without arguments it opens a form in the browser.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/K0I05/its-exercisers/internal/exercise"
	"github.com/K0I05/its-exercisers/internal/report"
	"github.com/K0I05/its-exercisers/internal/settings"
	"github.com/K0I05/its-exercisers/internal/web"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	failed, err := run(ctx, os.Args[1:])
	switch {
	case errors.Is(err, flag.ErrHelp):
	case err != nil:
		fmt.Fprintln(os.Stderr, "exerciser:", err)
		os.Exit(2)
	case failed:
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) (failed bool, err error) {
	f := flag.NewFlagSet("exerciser", flag.ContinueOnError)
	f.Usage = func() {
		fmt.Fprint(f.Output(), "exerciser                                           opens a form in the browser\nexerciser -address 10.0.0.5 -version 2              tests a message sign and writes a report\nexerciser -device ess -address 10.0.0.6 -version 1  tests a weather station\n\n")
		f.PrintDefaults()
	}
	var opt exercise.Options
	f.StringVar(&opt.Device, "device", "dms", "kind of device: dms (message sign) or ess (weather station)")
	f.IntVar(&opt.Version, "version", 0, "version of the standard: 1, 2 or 3; weather stations only 1")
	address := f.String("address", "", "address of the device, with :port when it is not 161")
	f.StringVar(&opt.Community, "community", "public", "SNMP community name for reading")
	f.StringVar(&opt.WriteCommunity, "write-community", "", "community name for writing, when it is another one")
	f.StringVar(&opt.AdminCommunity, "admin-community", "", "administrator's community name, only to read the access settings")
	write := f.Bool("write", false, "also store test messages and settings, and put everything back; the face of a sign stays as it is")
	display := f.Bool("display", false, "also show test messages on the sign; includes -write")
	f.BoolVar(&opt.Quick, "quick", false, "do not walk through every object")
	f.IntVar(&opt.WalkLimit, "walk-limit", 20000, "objects to read at most in that walk")
	f.IntVar(&opt.Slot, "slot", 0, "message number to test with; it has to be empty (default: the last empty one)")
	require := f.String("require", "", "options this device must have: requirement numbers or names, separated by commas")
	expect := f.String("expect", "", "file with expected values, one per line, such as: vmsSignWidthPixels = 128")
	f.DurationVar(&opt.Timeout, "timeout", settings.DefaultTimeout, "how long to wait for an answer")
	f.DurationVar(&opt.Pause, "pause", 0, "rest between requests, for slow connections")
	out := f.String("o", "", "name of the report file")
	listen := f.String("web", "localhost:8300", "address of the form, when there is no -address")
	browser := f.Bool("open", true, "open the form in the browser")
	if err := f.Parse(args); err != nil {
		return false, err
	}
	if f.NArg() > 0 {
		return false, fmt.Errorf("%q is not understood; use -help to see the choices", f.Arg(0))
	}
	if *address == "" {
		if len(args) > 0 && opt.Version != 0 {
			return false, errors.New("give the address of the device with -address")
		}
		return false, web.Serve(ctx, *listen, *browser)
	}
	if opt.Version == 0 {
		return false, errors.New("give the version of the standard with -version 1, 2 or 3 (weather stations only 1)")
	}
	if opt.Address, err = settings.Address(*address); err != nil {
		return false, err
	}
	if *write {
		opt.Level = exercise.Store
	}
	if *display {
		opt.Level = exercise.Display
	}
	opt.Require = settings.Names(*require)
	if *expect != "" {
		text, err := os.ReadFile(*expect)
		if err != nil {
			return false, err
		}
		if opt.Expect, err = settings.Expectations(string(text)); err != nil {
			return false, err
		}
	}
	r, err := settings.Run(ctx, opt, func(s string) { fmt.Fprintln(os.Stderr, time.Now().Format("15:04:05"), s) })
	if err != nil {
		return false, err
	}
	name := *out
	if name == "" {
		name = settings.FileName(r)
	}
	file, err := os.Create(name)
	if err != nil {
		return false, err
	}
	if err := errors.Join(report.Write(file, r), file.Close()); err != nil {
		return false, err
	}
	if r.Stopped != "" {
		fmt.Println("The test did not finish:", r.Stopped)
	}
	for _, w := range r.Warnings {
		fmt.Println("Note:", w)
	}
	fmt.Print(settings.Summary(r))
	fmt.Println("\nReport:", name)
	return r.Count(exercise.Fail) > 0, nil
}
