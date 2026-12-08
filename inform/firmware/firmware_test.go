package firmware_test

import (
	"errors"
	"testing"

	"github.com/jacobalberty/go-unifi/inform/firmware"
)

func TestParse(t *testing.T) {
	for _, c := range []struct {
		in, want                   string
		major, minor, patch, build int
	}{
		{"6.8.2.15592", "6.8.2.15592", 6, 8, 2, 15592},
		{"6.8.2", "6.8.2", 6, 8, 2, 0},
		{"4.3", "4.3", 4, 3, 0, 0},
		{"6.5.62+14025", "6.5.62", 6, 5, 62, 0},
		{"7.0.0-rc1", "7.0.0", 7, 0, 0, 0},
	} {
		v, err := firmware.Parse(c.in)
		if err != nil {
			t.Errorf("Parse(%q): %v", c.in, err)
			continue
		}
		if v.String() != c.want || v.Major() != c.major || v.Minor() != c.minor || v.Patch() != c.patch || v.Build() != c.build {
			t.Errorf("Parse(%q) = %s (%d.%d.%d.%d)", c.in, v, v.Major(), v.Minor(), v.Patch(), v.Build())
		}
	}
	for _, in := range []string{"", "6", "6.", ".8", "6..2", "1.2.3.4.5", "v6.8.2", "BZ.qca956x.v4.3.28", "99999999999999999999.1"} {
		if v, err := firmware.Parse(in); !errors.Is(err, firmware.ErrInvalid) {
			t.Errorf("Parse(%q) = %s, %v; want ErrInvalid", in, v, err)
		}
	}
}

func TestCompare(t *testing.T) {
	v := firmware.MustParse
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"6.8.2.15592", "6.8.2", +1},
		{"6.8", "6.8.0.0", 0},
		{"6.8.2", "6.10.0", -1},
		{"4.3.28.11361", "6.8.2.15592", -1},
	} {
		if got := v(c.a).Compare(v(c.b)); got != c.want {
			t.Errorf("%s.Compare(%s) = %d, want %d", c.a, c.b, got, c.want)
		}
		if got := v(c.b).Compare(v(c.a)); got != -c.want {
			t.Errorf("%s.Compare(%s) = %d, want %d", c.b, c.a, got, -c.want)
		}
	}
}

func TestRange(t *testing.T) {
	v := firmware.MustParse
	r := firmware.Range{From: v("6.8.2"), Before: v("6.8.3")}
	for in, want := range map[string]bool{
		"6.8.2": true, "6.8.2.15592": true, "6.8.2.99999": true,
		"6.8.1.15000": false, "6.8.3": false, "6.8.3.1": false, "7.0": false,
	} {
		if got := r.Contains(v(in)); got != want {
			t.Errorf("%s contains %s = %v", r, in, got)
		}
	}
	if r.Contains(firmware.Version{}) {
		t.Errorf("%s contains the zero version", r)
	}
	if !(firmware.Range{}).Contains(firmware.Version{}) || !(firmware.Range{}).Contains(v("1.0")) {
		t.Error("the zero range does not contain everything")
	}
	if got := (firmware.Range{From: v("6.0")}).String(); got != "[6.0, *)" {
		t.Errorf("String = %q", got)
	}
	if (firmware.Range{From: v("6.8.3"), Before: v("6.8.3")}).Validate() == nil {
		t.Error("an empty range validated")
	}
	if r.Validate() != nil || (firmware.Range{}).Validate() != nil {
		t.Error("a non-empty range did not validate")
	}
}

func TestOverlaps(t *testing.T) {
	v := firmware.MustParse
	rg := func(from, before string) firmware.Range {
		var r firmware.Range
		if from != "" {
			r.From = v(from)
		}
		if before != "" {
			r.Before = v(before)
		}
		return r
	}
	for _, c := range []struct {
		a, b firmware.Range
		want bool
	}{
		{rg("6.8.2", "6.8.3"), rg("6.8.3", "6.9"), false},
		{rg("6.8.2", "6.8.4"), rg("6.8.3", "6.9"), true},
		{rg("", "6.0"), rg("5.9", ""), true},
		{rg("", "6.0"), rg("6.0", ""), false},
		{rg("", ""), rg("6.0", "6.1"), true},
	} {
		if got := c.a.Overlaps(c.b); got != c.want {
			t.Errorf("%s overlaps %s = %v", c.a, c.b, got)
		}
		if got := c.b.Overlaps(c.a); got != c.want {
			t.Errorf("%s overlaps %s = %v", c.b, c.a, got)
		}
	}
}
