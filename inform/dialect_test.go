package inform

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jacobalberty/go-unifi/inform/firmware"
)

// testDialect is a dialect that differs from Baseline in both ways a dialect
// can: it compresses replies and encodes them its own way.
type testDialect struct {
	name  string
	flags func(Flags) Flags
}

func (d testDialect) Name() string { return d.name }

func (d testDialect) ReplyFlags(f Flags) Flags {
	if d.flags != nil {
		return d.flags(f)
	}
	return f
}

func (d testDialect) MarshalResponse(r Response, now time.Time) ([]byte, error) {
	b, err := MarshalResponse(r, now)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	m["dialect"] = d.name
	return json.Marshal(m)
}

func TestSelectDialect(t *testing.T) {
	old := testDialect{name: "old"}
	u7lt68 := testDialect{name: "u7lt-6.8"}
	anyU6 := testDialect{name: "u6"}
	rules := []DialectRule{
		{Models: []string{"U7LT"}, Firmware: firmware.Range{From: firmware.MustParse("6.8"), Before: firmware.MustParse("6.9")}, Dialect: u7lt68},
		{Firmware: firmware.Range{Before: firmware.MustParse("5.0")}, Dialect: old},
		{Models: []string{"U6-Lite"}, Dialect: anyU6},
	}
	for _, c := range []struct {
		model, version string
		want           Dialect
	}{
		{"U7LT", "6.8.2.15592", u7lt68},
		{"u7lt", "6.8.0", u7lt68},
		{"U7LT", "6.9.0", Baseline},
		{"U7PG2", "6.8.2", Baseline},
		{"U7LT", "4.3.28.11361", old},
		{"U7LT", "", Baseline}, // no version: only unbounded rules match
		{"U6-Lite", "", anyU6},
		{"U6-Lite", "4.0.0", old}, // the first match wins
	} {
		got := SelectDialect(rules, &Inform{Model: c.model, Version: c.version})
		if got.Name() != c.want.Name() {
			t.Errorf("%s %q: dialect %s, want %s", c.model, c.version, got.Name(), c.want.Name())
		}
	}
	if got := SelectDialect(nil, &Inform{Model: "U7LT", Version: "6.8.2"}); got != Baseline {
		t.Errorf("no rules: %s", got.Name())
	}
}

// The handler encodes and frames a reply as the device's dialect says, and
// tells Serve which dialect that is.
func TestHandlerUsesTheDevicesDialect(t *testing.T) {
	key := NewKey()
	mac := net.HardwareAddr{0xde, 0xad, 0xbe, 0xef, 0x00, 0x10}
	keepAll := testDialect{name: "keeps-compression"}
	var told string
	h := &Handler{
		Keys: func(context.Context, net.HardwareAddr) ([]Key, error) { return []Key{{Name: "k", Bytes: key}}, nil },
		Serve: func(ctx context.Context, _ *Packet, _ *Inform, _ Key) (Response, error) {
			told = DialectFrom(ctx).Name()
			return Noop{Interval: 10}, nil
		},
		Dialects: []DialectRule{{Models: []string{"U7LT"}, Dialect: keepAll}},
	}
	for _, c := range []struct {
		model     string
		dialect   string
		wantFlags Flags
	}{
		{"U7LT", "keeps-compression", FlagEncrypted | FlagZlib},
		{"U6-Lite", "baseline", FlagEncrypted},
	} {
		p, err := Seal(mac, FlagEncrypted|FlagZlib, key, []byte(`{"model":"`+c.model+`","version":"6.8.2"}`))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := p.MarshalBinary()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/inform", bytes.NewReader(b)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", c.model, rec.Code)
		}
		reply, err := Parse(rec.Body.Bytes())
		if err != nil || reply.Flags != c.wantFlags {
			t.Fatalf("%s: reply flags %s, %v; want %s", c.model, reply.Flags, err, c.wantFlags)
		}
		msg, err := reply.Decode(key)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		_ = json.Unmarshal(msg, &m)
		if c.dialect == "baseline" {
			if _, ok := m["dialect"]; ok {
				t.Errorf("%s: baseline reply %s carries the test dialect's field", c.model, msg)
			}
		} else if m["dialect"] != c.dialect {
			t.Errorf("%s: reply %s was not encoded by the dialect", c.model, msg)
		}
		if told != c.dialect {
			t.Errorf("%s: Serve was told dialect %q, want %q", c.model, told, c.dialect)
		}
	}
}

// A dialect cannot change how a reply is encrypted: the device only reads it
// with the key and mode it used.
func TestHandlerRefusesADialectThatChangesEncryption(t *testing.T) {
	key := NewKey()
	var failed error
	h := &Handler{
		Keys:     func(context.Context, net.HardwareAddr) ([]Key, error) { return []Key{{Name: "k", Bytes: key}}, nil },
		Serve:    func(context.Context, *Packet, *Inform, Key) (Response, error) { return Noop{Interval: 10}, nil },
		Dialects: []DialectRule{{Dialect: testDialect{name: "drops-gcm", flags: func(f Flags) Flags { return f &^ FlagGCM }}}},
		OnError:  func(_ context.Context, _ net.HardwareAddr, _ int, err error) { failed = err },
	}
	p, _ := Seal(net.HardwareAddr{1, 2, 3, 4, 5, 6}, FlagEncrypted|FlagGCM, key, []byte(`{"model":"U7LT"}`))
	b, _ := p.MarshalBinary()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/inform", bytes.NewReader(b)))
	if rec.Code != http.StatusInternalServerError || failed == nil {
		t.Fatalf("status %d, error %v; want 500", rec.Code, failed)
	}
}

func TestDialectFromAnotherContext(t *testing.T) {
	if DialectFrom(context.Background()) != Baseline {
		t.Error("DialectFrom outside Serve is not Baseline")
	}
}
