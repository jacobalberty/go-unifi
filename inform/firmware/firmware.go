// Package firmware parses the firmware versions UniFi devices report and the
// version ranges that say which firmware a piece of protocol knowledge is for.
//
// Devices do not all speak the same dialect: how a reply must be framed, which
// keys a system.cfg holds and what they mean change between firmware releases.
// Everything this module knows was learnt from particular devices running
// particular firmware, so that knowledge is keyed by a Range, and firmware
// outside every known range is treated as unknown rather than assumed to be
// like the nearest version.
//
// The package does no logging and has no telemetry.
package firmware

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// maxParts is the number of numeric components a version can have:
// major.minor.patch.build, e.g. 6.8.2.15592.
const maxParts = 4

// Version is a firmware version as an inform reports it ("version"), e.g.
// 6.8.2.15592: major, minor, patch and build. The zero Version is no version.
type Version struct {
	parts [maxParts]int
	n     int // components given, 0 for the zero Version
}

// ErrInvalid is returned for a string that is not a firmware version.
var ErrInvalid = errors.New("firmware: invalid version")

// Parse reads a version of two to four dot-separated numbers, e.g. "6.8",
// "6.8.2" or "6.8.2.15592". Anything after the numbers that starts with a
// character other than a digit or a dot (a "+build" or "-rc" suffix) is
// ignored, as devices sometimes append one.
func Parse(s string) (Version, error) {
	num := s
	if i := strings.IndexFunc(s, func(r rune) bool { return r != '.' && (r < '0' || r > '9') }); i >= 0 {
		num = s[:i]
	}
	fields := strings.Split(num, ".")
	if len(fields) < 2 || len(fields) > maxParts {
		return Version{}, fmt.Errorf("%w %q: want 2 to %d dot-separated numbers", ErrInvalid, s, maxParts)
	}
	var v Version
	for i, f := range fields {
		n, err := strconv.Atoi(f) // f holds only digits: the suffix is cut off
		if err != nil {
			return Version{}, fmt.Errorf("%w %q: %q is not a number", ErrInvalid, s, f)
		}
		v.parts[i] = n
	}
	v.n = len(fields)
	return v, nil
}

// MustParse is Parse for versions known to be valid; it panics otherwise.
func MustParse(s string) Version {
	v, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return v
}

// IsZero reports whether v is the zero Version.
func (v Version) IsZero() bool { return v.n == 0 }

// Major, Minor, Patch and Build return v's components; a component the
// version did not give is 0.
func (v Version) Major() int { return v.parts[0] }
func (v Version) Minor() int { return v.parts[1] }
func (v Version) Patch() int { return v.parts[2] }
func (v Version) Build() int { return v.parts[3] }

// Compare returns -1, 0 or +1 as v is older than, the same as, or newer than
// w. Missing components count as 0, so 6.8 and 6.8.0.0 are the same.
func (v Version) Compare(w Version) int {
	for i := range maxParts {
		switch {
		case v.parts[i] < w.parts[i]:
			return -1
		case v.parts[i] > w.parts[i]:
			return +1
		}
	}
	return 0
}

// String returns the components the version was parsed from, e.g. "6.8.2".
func (v Version) String() string {
	if v.n == 0 {
		return ""
	}
	parts := make([]string, v.n)
	for i := range v.n {
		parts[i] = strconv.Itoa(v.parts[i])
	}
	return strings.Join(parts, ".")
}

// Range is a span of firmware versions, From included and Before excluded:
// {From: 6.8.2, Before: 6.8.3} is every build of 6.8.2. A zero From has no lower
// bound and a zero Before no upper bound, so the zero Range is all firmware.
type Range struct {
	From, Before Version
}

// Contains reports whether v is in r. The zero Version, which is what a
// device that reports no parseable version has, is only in the zero Range.
func (r Range) Contains(v Version) bool {
	if v.IsZero() {
		return r.IsZero()
	}
	if !r.From.IsZero() && v.Compare(r.From) < 0 {
		return false
	}
	if !r.Before.IsZero() && v.Compare(r.Before) >= 0 {
		return false
	}
	return true
}

// IsZero reports whether r is the zero Range, which contains all firmware.
func (r Range) IsZero() bool { return r.From.IsZero() && r.Before.IsZero() }

// Overlaps reports whether some version is in both r and s.
func (r Range) Overlaps(s Range) bool {
	// Each range starts before the other ends.
	return before(r.From, s.Before) && before(s.From, r.Before)
}

// before reports whether a lower bound from is below an upper bound end,
// where zero bounds are unbounded.
func before(from, end Version) bool {
	return from.IsZero() || end.IsZero() || from.Compare(end) < 0
}

// Validate reports an error for an empty range, one whose From is not before
// its Before.
func (r Range) Validate() error {
	if !r.From.IsZero() && !r.Before.IsZero() && r.From.Compare(r.Before) >= 0 {
		return fmt.Errorf("firmware: range %s is empty: %s is not before %s", r, r.From, r.Before)
	}
	return nil
}

// String renders r as "[6.8.2, 6.8.3)", with "*" for an open bound.
func (r Range) String() string {
	from, end := r.From.String(), r.Before.String()
	if from == "" {
		from = "*"
	}
	if end == "" {
		end = "*"
	}
	return "[" + from + ", " + end + ")"
}
