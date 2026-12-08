package inform

import (
	"strings"
	"time"

	"github.com/jacobalberty/go-unifi/inform/firmware"
)

// A Dialect is how devices running some firmware expect the controller's
// replies: how they are framed and how a Response is encoded. Handler picks
// one for each inform from the device's model and firmware (see
// SelectDialect) once it has decrypted the inform, and uses it for the reply.
//
// What Serve returns is the same whatever the dialect: a Response says what to
// tell the device, the dialect says how to say it to this firmware. A dialect
// for a newer or older firmware usually embeds Baseline and overrides what
// differs.
type Dialect interface {
	// Name identifies the dialect, e.g. in logs. It is stable.
	Name() string
	// ReplyFlags returns the flags to seal the reply to a packet sent with
	// request. Encryption must not change: the reply is sealed with the key
	// the device used.
	ReplyFlags(request Flags) Flags
	// MarshalResponse encodes the reply, now being the server time.
	MarshalResponse(r Response, now time.Time) ([]byte, error)
}

// Baseline is the dialect of every device for which no other is known. It
// is what a UAP-AC-Lite (U7LT) on firmware 6.8.2.15592 was seen to accept, and
// what unifi-emu speaks; other firmware is assumed to accept it until shown
// otherwise:
//
//   - replies are encrypted as the inform was (same cipher and mode) but never
//     compressed: the U7LT, which sends zlib, parsed a zlib reply as JSON and
//     dropped it, and a real controller answers its flags 0x0b with 0x09;
//   - a Response is encoded by MarshalResponse.
var Baseline Dialect = baseline{}

type baseline struct{}

func (baseline) Name() string { return "baseline" }

func (baseline) ReplyFlags(request Flags) Flags { return request &^ (FlagZlib | FlagSnappy) }

func (baseline) MarshalResponse(r Response, now time.Time) ([]byte, error) {
	return MarshalResponse(r, now)
}

// A DialectRule says which devices speak a dialect: those of one of Models
// running firmware in Firmware.
type DialectRule struct {
	// Models are model codes as an inform reports them (U7LT), matched
	// without regard to case. Empty matches every model.
	Models []string
	// Firmware is the range of firmware the rule is for. The zero Range
	// matches every device, including one whose version does not parse;
	// any other range never matches such a device.
	Firmware firmware.Range
	Dialect  Dialect
}

// Matches reports whether the device that sent in is covered by the rule.
func (r DialectRule) Matches(in *Inform) bool {
	if len(r.Models) > 0 && !containsFold(r.Models, strings.TrimSpace(in.Model)) {
		return false
	}
	if r.Firmware.IsZero() {
		return true
	}
	v, err := in.Firmware()
	return err == nil && r.Firmware.Contains(v)
}

func containsFold(list []string, s string) bool {
	for _, e := range list {
		if strings.EqualFold(e, s) {
			return true
		}
	}
	return false
}

// dialectRules are the dialects this package knows, most specific first.
// Only Baseline is known so far; a firmware found to need a different reply is
// added here with the narrowest rule that covers the devices it was seen on.
var dialectRules []DialectRule

// DialectRules returns the dialect rules this package knows, most specific
// first. The result is a copy; a Handler uses these unless given its own.
func DialectRules() []DialectRule {
	out := make([]DialectRule, len(dialectRules))
	for i, r := range dialectRules {
		r.Models = append([]string(nil), r.Models...)
		out[i] = r
	}
	return out
}

// SelectDialect returns the dialect of the first rule that matches the device
// that sent in, or Baseline when none does.
func SelectDialect(rules []DialectRule, in *Inform) Dialect {
	for _, r := range rules {
		if r.Dialect != nil && r.Matches(in) {
			return r.Dialect
		}
	}
	return Baseline
}
