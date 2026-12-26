package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The form can command signs, so nothing but the form itself may start a
// test.
func TestOnlyTheForm(t *testing.T) {
	s := &server{host: "localhost:8300", token: "secret"}
	for _, x := range []struct {
		name, method, path, host, token string
		want                            int
	}{
		{"the form", "GET", "/", "localhost:8300", "", 200},
		{"its state", "GET", "/state", "localhost:8300", "", 200},
		{"no report yet", "GET", "/report.xlsx", "localhost:8300", "", 404},
		{"another name for this computer", "GET", "/", "evil.example:8300", "", 403},
		{"a start without the token", "POST", "/start", "localhost:8300", "", 403},
		{"a start with a wrong token", "POST", "/start", "localhost:8300", "guess", 403},
		{"a stop without the token", "POST", "/stop", "localhost:8300", "", 403},
		{"a start by GET", "GET", "/start", "localhost:8300", "secret", 405},
		{"a start with an empty form", "POST", "/start", "localhost:8300", "secret", 400},
	} {
		r := httptest.NewRequest(x.method, "http://"+x.host+x.path, strings.NewReader("{}"))
		if x.token != "" {
			r.Header.Set("X-Token", x.token)
		}
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		if w.Code != x.want {
			t.Errorf("%s: %d %s", x.name, w.Code, http.StatusText(w.Code))
		}
	}
	if s.running {
		t.Error("a test was started")
	}
}

func TestStaysOnThisComputer(t *testing.T) {
	for _, a := range []string{"0.0.0.0:0", ":0", "192.0.2.1:0", "example.com:0"} {
		if err := Serve(context.Background(), a, false); err == nil || !strings.Contains(err.Error(), "only runs on this computer") {
			t.Errorf("%s: %v", a, err)
		}
	}
}
