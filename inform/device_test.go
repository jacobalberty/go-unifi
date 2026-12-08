package inform

import (
	"errors"
	"testing"

	"github.com/jacobalberty/go-unifi/inform/firmware"
	"github.com/jacobalberty/go-unifi/inform/profile"
)

func TestClassify(t *testing.T) {
	for _, tc := range []struct {
		model, display, raw string
		kind                DeviceKind
		ports               int
	}{
		{"U7PG2", "", "", KindAccessPoint, 0},
		{"U6LR", "", "", KindAccessPoint, 0},
		{"UAP-AC-Pro", "", "", KindAccessPoint, 0},
		{"UAP-AC-IW", "", "", KindAccessPoint, 2},
		{"U7XX", "AC IW", "", KindAccessPoint, 2},
		{"US8P150", "", "", KindSwitch, 8},
		{"USW-24-POE", "", "", KindSwitch, 24},
		{"USMINI", "", "", KindSwitch, 0},
		{"USM8P", "", "", KindSwitch, 8},
		{"USL24P", "", "", KindSwitch, 24},
		{"USW-Pro-48", "", "", KindSwitch, 48},
		{"USW-Flex", "", "", KindSwitch, 0},
		{"US16P150", "", `{"port_table":[{},{},{}]}`, KindSwitch, 3},
		{"US99999999999999999999", "", "", KindSwitch, 0},
		{"UDMPRO", "", "", KindGateway, 0},
		{"mystery", "", "", KindUnknown, 0},
		{"", "", "", KindUnknown, 0},
	} {
		in := &Inform{Model: tc.model, ModelDisplay: tc.display, Raw: []byte(tc.raw)}
		kind, ports := in.Classify()
		if kind != tc.kind || ports != tc.ports {
			t.Errorf("Classify(%q, %q) = %q, %d; want %q, %d", tc.model, tc.display, kind, ports, tc.kind, tc.ports)
		}
	}
}

func TestInformProfile(t *testing.T) {
	in, err := ParseInform([]byte(`{"model":"U7LT","version":"6.8.2.15592"}`))
	if err != nil {
		t.Fatal(err)
	}
	p, err := in.Profile()
	if err != nil || p.Model.Code != "U7LT" || !p.Firmware.Contains(firmware.MustParse("6.8.2.15592")) {
		t.Fatalf("Profile() = %v, %v", p, err)
	}
	for _, msg := range []string{
		`{"model":"U7LT","version":"6.6.77.15402"}`,
		`{"model":"U7LT"}`,
	} {
		in, _ := ParseInform([]byte(msg))
		if _, err := in.Profile(); !errors.Is(err, profile.ErrUnsupportedFirmware) {
			t.Errorf("%s: %v; want ErrUnsupportedFirmware", msg, err)
		}
	}
	in, _ = ParseInform([]byte(`{"model":"U7PG2","version":"6.8.2.15592"}`))
	if _, err := in.Profile(); !errors.Is(err, profile.ErrNoProfile) || errors.Is(err, profile.ErrUnsupportedFirmware) {
		t.Errorf("U7PG2: %v; want ErrNoProfile only", err)
	}
}
