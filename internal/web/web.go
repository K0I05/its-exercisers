// Package web is a small form to run tests from, for one person on their own
// computer.
package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/K0I05/its-exercisers/internal/exercise"
	"github.com/K0I05/its-exercisers/internal/report"
	"github.com/K0I05/its-exercisers/internal/settings"
)

//go:embed page.html
var page string

var pageTemplate = template.Must(template.New("page").Parse(page))

type server struct {
	host  string // the only Host header that is served
	token string // the form has it, another website does not

	mu       sync.Mutex
	running  bool
	stopping bool
	cancel   context.CancelFunc
	step     string
	failure  string
	result   *exercise.Report
	file     []byte
	done     sync.WaitGroup
}

// Serve runs the form until ctx ends.
func Serve(ctx context.Context, address string, open bool) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	// The form can command signs and has no login, so it stays on this
	// computer.
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("the form only runs on this computer: use localhost, not %q", host)
	}
	l, err := net.Listen("tcp", address)
	if err != nil {
		// The port is taken: any other one will do.
		if l, err = net.Listen("tcp", net.JoinHostPort(host, "0")); err != nil {
			return err
		}
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	s := &server{host: net.JoinHostPort(host, port), token: rand.Text()}
	url := "http://" + s.host + "/"
	fmt.Println("The form is at", url)
	fmt.Println("Press Ctrl+C to stop.")
	if open {
		openBrowser(url)
	}
	srv := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		s.stop()
		s.done.Wait() // the sign is put back first
		quit, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		srv.Shutdown(quit)
	}()
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func openBrowser(url string) {
	name, args := "xdg-open", []string{url}
	switch runtime.GOOS {
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", url}
	case "darwin":
		name = "open"
	}
	exec.Command(name, args...).Start() // the address is printed as well
}

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		pageTemplate.Execute(w, map[string]string{"Token": s.token})
	})
	mux.HandleFunc("GET /state", s.state)
	mux.HandleFunc("GET /report.xlsx", s.download)
	mux.HandleFunc("POST /start", s.start)
	mux.HandleFunc("POST /stop", func(w http.ResponseWriter, r *http.Request) { s.stop() })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A website the person visits could reach this page through their
		// browser. It would come with its own name as the host or origin,
		// and without the token.
		if r.Host != s.host {
			http.Error(w, "not served under this name", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Token")), []byte(s.token)) != 1 {
			http.Error(w, "open the form again", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

type form struct {
	Device, Address, Community, WriteCommunity, AdminCommunity, Level, Slot, Require, Expect string
	Version                                                                                  string
	Quick                                                                                    bool
}

func (f form) options() (opt exercise.Options, err error) {
	opt = exercise.Options{Device: f.Device, Community: f.Community, WriteCommunity: f.WriteCommunity, AdminCommunity: f.AdminCommunity, Quick: f.Quick, Require: settings.Names(f.Require), Timeout: settings.DefaultTimeout}
	if opt.Address, err = settings.Address(f.Address); err != nil {
		return
	}
	if opt.Version, err = strconv.Atoi(f.Version); err != nil {
		return opt, errors.New("choose the version of the standard")
	}
	if f.Slot != "" {
		if opt.Slot, err = strconv.Atoi(f.Slot); err != nil || opt.Slot < 1 {
			return opt, errors.New("the message number has to be a whole number above zero")
		}
	}
	if opt.Level, err = exercise.ParseLevel(f.Level); err != nil || opt.Level > exercise.Display {
		return opt, errors.New("choose how far the test goes")
	}
	opt.Expect, err = settings.Expectations(f.Expect)
	return
}

func (s *server) start(w http.ResponseWriter, r *http.Request) {
	var f form
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&f); err != nil {
		http.Error(w, "the form could not be read", http.StatusBadRequest)
		return
	}
	opt, err := f.options()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		http.Error(w, "a test is running already", http.StatusConflict)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.running, s.stopping, s.cancel, s.step, s.failure, s.result, s.file = true, false, cancel, "Starting", "", nil, nil
	s.done.Add(1)
	go func() {
		defer s.done.Done()
		defer cancel()
		got, err := settings.Run(ctx, opt, func(step string) {
			s.mu.Lock()
			s.step = step
			s.mu.Unlock()
		})
		var file bytes.Buffer
		if err == nil {
			err = report.Write(&file, got)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.running = false
		if err != nil {
			s.failure = err.Error()
			if errors.Is(err, context.Canceled) {
				s.failure = "The test was stopped."
			}
			return
		}
		s.result, s.file = got, file.Bytes()
	}()
}

func (s *server) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		s.stopping = true
		s.cancel()
	}
}

type count struct {
	Name  string
	Count int
}

type line struct{ Number, Title, Verdict, Why string }

func (s *server) state(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := struct {
		Running, Stopping      bool
		Step, Failure, Stopped string
		Ready                  bool
		Counts                 []count
		Failed                 []line
		Facts                  []exercise.Fact
		Warnings               []string
	}{Running: s.running, Stopping: s.stopping, Step: s.step, Failure: s.failure}
	if x := s.result; x != nil {
		out.Ready, out.Stopped, out.Facts, out.Warnings = true, x.Stopped, x.Facts, x.Warnings
		for _, v := range exercise.Verdicts {
			out.Counts = append(out.Counts, count{string(v), x.Count(v)})
		}
		for _, q := range x.Results {
			if q.Verdict == exercise.Fail {
				out.Failed = append(out.Failed, line{q.Number, q.Title, string(q.Verdict), q.Why})
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

func (s *server) download(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		http.Error(w, "there is no report yet", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", settings.FileName(s.result)))
	w.Write(s.file)
}
