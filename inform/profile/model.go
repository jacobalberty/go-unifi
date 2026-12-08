package profile

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jacobalberty/go-unifi/inform/firmware"
)

// Kind is the product line of a UniFi device.
type Kind string

const (
	// KindUnknown is a device whose model this package does not recognise.
	KindUnknown     Kind = ""
	KindAccessPoint Kind = "access_point"
	KindSwitch      Kind = "switch"
	KindGateway     Kind = "gateway"
)

// Band is a radio band.
type Band string

const (
	Band2G Band = "2g"
	Band5G Band = "5g"
)

// Radio is one radio of a model.
type Radio struct {
	Index      int    // N in radio.N.*
	Phy        string // wifi0, wifi1
	InformName string // the name in the inform's radio_table: ng, na
	Band       Band
}

// Model is a row of the supported-device table: the hardware, whatever
// firmware it runs. What a device accepts depends on its firmware too, so each
// model has one Profile per range of firmware that is known.
type Model struct {
	Code    string // model code in the inform: U7LT
	Display string // UAP-AC-Lite
	Kind    Kind
	Ports   int // ports beyond the uplink
	Radios  []Radio
}

// Status is how well a profile is verified.
type Status string

const (
	// StatusCaptureDerived: built from a capture of a controller; its key
	// sets are tested, no rendered document was compared with a device.
	StatusCaptureDerived Status = "capture-derived"
	// StatusHardwareVerified: a document rendered from the profile was
	// compared with /tmp/system.cfg of a device that accepted it.
	StatusHardwareVerified Status = "hardware-verified"
)

// Models returns the models that have at least one Profile. The result is a
// copy.
func Models() []Model {
	out := make([]Model, 0, len(table))
	for _, e := range table {
		m := e.model
		m.Radios = append([]Radio(nil), m.Radios...)
		out = append(out, m)
	}
	return out
}

// ErrNoProfile is wrapped by the errors of Lookup: no system.cfg can be
// rendered for the device. ErrUnsupportedFirmware also wraps it.
var ErrNoProfile = errors.New("profile: no profile")

// ErrUnsupportedFirmware is wrapped by the error of Lookup for a model that
// has profiles, none of them for the firmware the device runs.
var ErrUnsupportedFirmware = fmt.Errorf("%w for this firmware", ErrNoProfile)

// Lookup returns the profile of a device of model code (matched without
// regard to case) running firmware version, as an inform reports them. A
// model without a profile, or whose profiles are for other firmware, gets an
// error wrapping ErrNoProfile (and for the latter ErrUnsupportedFirmware)
// that says which firmware has one: no system.cfg can be rendered for it.
func Lookup(code, version string) (*Profile, error) {
	e, ok := lookupModel(code)
	if !ok {
		return nil, fmt.Errorf("%w: model %q has none", ErrNoProfile, code)
	}
	v, err := firmware.Parse(version)
	if err != nil {
		return nil, fmt.Errorf("%w: model %s: %w", ErrUnsupportedFirmware, e.model.Code, err)
	}
	for _, p := range e.profiles {
		if p.Firmware.Contains(v) {
			return p, nil
		}
	}
	known := make([]string, len(e.profiles))
	for i, p := range e.profiles {
		known[i] = p.Firmware.String()
	}
	return nil, fmt.Errorf("%w: model %s has profiles for firmware %s, not %s", ErrUnsupportedFirmware, e.model.Code, strings.Join(known, ", "), v)
}

// Profiles returns every profile of model code, oldest firmware first, or
// nil for a model without one.
func Profiles(code string) []*Profile {
	e, ok := lookupModel(code)
	if !ok {
		return nil
	}
	return append([]*Profile(nil), e.profiles...)
}

func lookupModel(code string) (*modelEntry, bool) {
	code = strings.TrimSpace(code)
	for _, e := range table {
		if strings.EqualFold(e.model.Code, code) {
			return e, true
		}
	}
	return nil, false
}

// A family classifies the models of one product line by the prefix of their
// code, for models that have no row in the table.
type family struct {
	kind     Kind
	prefixes []string
}

var families = []family{
	{KindGateway, []string{"UGW", "UDM", "UDR", "UXG", "UCG", "UDW"}},
	{KindAccessPoint, []string{"U7", "U6", "U5", "U2", "UAP", "UAL", "UHD", "UFL", "UBB", "BZ2", "UWB", "E7", "UK"}},
	{KindSwitch, []string{"US"}},
}

// Classify says what kind of device a model is and how many ports beyond its
// uplink it has. A model in the table answers from its row. Any other model
// is classified by the prefix of its code, whose prefix names the product
// line: U7PG2, U6-LR and UAP-AC-Pro are access points; US8P150 and USW-24-POE
// are switches; UDM-Pro and UXG are gateways. A model that matches nothing is
// KindUnknown with no ports.
//
// display is the model's display name from the inform, and portTable the
// length of its port_table (0 when it sent none). Most access points have no
// port of their own. The in-wall models, whose code or display name ("AC IW")
// contains "IW", have two LAN ports (checked on a UAP-AC-IW; other in-wall
// models may differ). A switch reports portTable when it sent one, else the
// number in its model code (US8P150 is 8, USW-24-POE is 24, USMINI is 0).
// Gateways report 0: their ports are not described by the model code.
func Classify(model, display string, portTable int) (Kind, int) {
	if e, ok := lookupModel(model); ok {
		if e.model.Kind == KindSwitch && portTable > 0 {
			return e.model.Kind, portTable
		}
		return e.model.Kind, e.model.Ports
	}
	model = strings.ToUpper(model)
	for _, f := range families {
		if !hasAnyPrefix(model, f.prefixes...) {
			continue
		}
		switch f.kind {
		case KindAccessPoint:
			if strings.Contains(model, "IW") || strings.Contains(strings.ToUpper(display), "IW") {
				return KindAccessPoint, 2
			}
			return KindAccessPoint, 0
		case KindSwitch:
			if portTable > 0 {
				return KindSwitch, portTable
			}
			return KindSwitch, switchPortsFromModel(model)
		}
		return f.kind, 0
	}
	return KindUnknown, 0
}

func hasAnyPrefix(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// switchPortsFromModel reads the port count out of a switch model code: the
// first run of digits after the "US" prefix, wherever it sits (US8P150 is 8,
// USW-24-POE is 24, USM8P is 8, USL24P is 24, USW-Pro-48 is 48). A model
// without digits (USMINI, USW-Flex) has no known count.
func switchPortsFromModel(model string) int {
	rest := strings.TrimPrefix(model, "US")
	start := strings.IndexFunc(rest, isDigit)
	if start < 0 {
		return 0
	}
	rest = rest[start:]
	n := 0
	for i := 0; i < len(rest) && isDigit(rune(rest[i])); i++ {
		n = n*10 + int(rest[i]-'0')
		// Far more ports than any switch has: not a port count.
		if n > 1<<15-1 {
			return 0
		}
	}
	return n
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }
