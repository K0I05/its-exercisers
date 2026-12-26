package settings

import "testing"

func TestAddress(t *testing.T) {
	for in, want := range map[string]string{"10.0.0.5": "10.0.0.5:161", " 10.0.0.5:1161 ": "10.0.0.5:1161", "sign.example": "sign.example:161", "::1": "[::1]:161", "[::1]:99": "[::1]:99"} {
		if got, err := Address(in); err != nil || got != want {
			t.Errorf("%q gives %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "http://10.0.0.5", "10.0.0.5 161"} {
		if got, err := Address(in); err == nil {
			t.Errorf("%q gives %q", in, got)
		}
	}
}

func TestExpectations(t *testing.T) {
	got, err := Expectations("# size\nvmsSignWidthPixels = 128\n\n numFonts>=4\r\nfontName.1 = \"Big 7\"\n")
	if err != nil || len(got) != 3 || got[0].Value != "128" || got[1].Op != ">=" || got[1].Value != "4" || got[2].Object != "fontName.1" || got[2].Value != "Big 7" {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := Expectations("width 128"); err == nil {
		t.Error("a line without = was accepted")
	}
}
