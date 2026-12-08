package profile

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

// goodModel is a minimal valid model directory with one firmware.
func goodModel() fstest.MapFS {
	return fstest.MapFS{
		"models/T1/model.json": {Data: []byte(`{"code":"T1","display":"Test","kind":"access_point",
			"radios":[{"index":1,"phy":"wifi0","inform_name":"ng","band":"2g"}]}`)},
		"models/T1/1.0/firmware.json": {Data: []byte(firmwareJSON("1.0", "1.1", "1.0.5"))},
		"models/T1/1.0/base.cfg":      {Data: []byte("radio.status=enabled\n")},
		"models/T1/1.0/classes.txt":   {Data: []byte("model\t-\tradio.status\ntunable\t-\tradio.N.channel\n")},
		"models/T1/1.0/vap.json":      {Data: []byte(`{"2g":{"pureg":"0","dtim":"1"}}`)},
		"models/T1/1.0/tunables.json": {Data: []byte(`[{"key":"radio.{N}.channel","default":"auto","check":{"auto_or_int":[1,196]},"source":"test"}]`)},
		"models/T1/1.0/deltas.json":   {Data: []byte(`{"added_by_section":{"aaa":1}}`)},
	}
}

func firmwareJSON(from, before, captured string) string {
	return `{"firmware":{"from":"` + from + `","before":"` + before + `"},"family":"f","status":"capture-derived",
		"provenance":{"firmware":"` + captured + `","note":"test"}}`
}

// addFirmware copies the first firmware directory of m to a second one.
func addFirmware(m fstest.MapFS, dir, from, before, captured string) {
	for name, f := range m {
		if rest, ok := strings.CutPrefix(name, "models/T1/1.0/"); ok {
			m["models/T1/"+dir+"/"+rest] = f
		}
	}
	m["models/T1/"+dir+"/firmware.json"] = &fstest.MapFile{Data: []byte(firmwareJSON(from, before, captured))}
}

func TestLoadAcceptsAValidModel(t *testing.T) {
	m := goodModel()
	addFirmware(m, "2.0", "2.0", "2.1", "2.0.1")
	entries, err := load(m)
	if err != nil || len(entries) != 1 || len(entries[0].profiles) != 2 {
		t.Fatalf("load: %v, %d models", err, len(entries))
	}
	p := entries[0].profiles[0]
	if got := p.Defaults()["radio.1.channel"]; got != "auto" {
		t.Errorf("default = %q", got)
	}
	if p.Firmware.String() != "[1.0, 1.1)" || p.Captured != "1.0.5" || p.Family != "f" || p.Model.Code != "T1" {
		t.Errorf("profile %s %s %q %q", p.Model.Code, p.Firmware, p.Captured, p.Family)
	}
	if got := entries[0].profiles[1].Firmware.String(); got != "[2.0, 2.1)" {
		t.Errorf("second profile is for %s", got)
	}
}

// Every way a model directory can be wrong is an error at load, not at render.
func TestLoadRejectsBrokenModels(t *testing.T) {
	const fw = "models/T1/1.0/"
	replace := func(m fstest.MapFS, name, old, new string) {
		m[name] = &fstest.MapFile{Data: []byte(strings.Replace(string(m[name].Data), old, new, 1))}
	}
	for name, mutate := range map[string]func(fstest.MapFS){
		"directory named differently": func(m fstest.MapFS) {
			for name, f := range m {
				if rest, ok := strings.CutPrefix(name, "models/T1/"); ok {
					m["models/T2/"+rest] = f
				}
			}
		},
		"no firmware directory": func(m fstest.MapFS) {
			for k := range m {
				if strings.HasPrefix(k, fw) {
					delete(m, k)
				}
			}
		},
		"missing firmware.json":    func(m fstest.MapFS) { delete(m, fw+"firmware.json") },
		"firmware dir misnamed":    func(m fstest.MapFS) { addFirmware(m, "2", "2.0", "2.1", "2.0.1") },
		"overlapping firmware":     func(m fstest.MapFS) { addFirmware(m, "1.0.9", "1.0.9", "2.0", "1.0.9") },
		"unbounded firmware":       func(m fstest.MapFS) { replace(m, fw+"firmware.json", `"before":"1.1"`, `"before":""`) },
		"empty firmware range":     func(m fstest.MapFS) { replace(m, fw+"firmware.json", `"before":"1.1"`, `"before":"1.0"`) },
		"captured outside range":   func(m fstest.MapFS) { replace(m, fw+"firmware.json", `"firmware":"1.0.5"`, `"firmware":"1.1.0"`) },
		"no family":                func(m fstest.MapFS) { replace(m, fw+"firmware.json", `"family":"f"`, `"family":""`) },
		"bad status":               func(m fstest.MapFS) { replace(m, fw+"firmware.json", "capture-derived", "probably-fine") },
		"family in model.json":     func(m fstest.MapFS) { replace(m, "models/T1/model.json", `"kind"`, `"family":"f","kind"`) },
		"missing base":             func(m fstest.MapFS) { delete(m, fw+"base.cfg") },
		"empty base":               func(m fstest.MapFS) { m[fw+"base.cfg"] = &fstest.MapFile{Data: []byte("# nothing\n")} },
		"missing band in vap.json": func(m fstest.MapFS) { m[fw+"vap.json"] = &fstest.MapFile{Data: []byte(`{}`)} },
		"base key not model class": func(m fstest.MapFS) {
			m[fw+"base.cfg"] = &fstest.MapFile{Data: []byte("radio.status=enabled\nwho.knows=1\n")}
		},
		"repeated base key": func(m fstest.MapFS) {
			m[fw+"base.cfg"] = &fstest.MapFile{Data: []byte("radio.status=a\nradio.status=b\n")}
		},
		"unknown json field": func(m fstest.MapFS) {
			m[fw+"vap.json"] = &fstest.MapFile{Data: []byte(`{"2g":{"pureg":"0","dtim":"1","dtm":"2"}}`)}
		},
		"tunable without source": func(m fstest.MapFS) {
			m[fw+"tunables.json"] = &fstest.MapFile{Data: []byte(`[{"key":"radio.{N}.channel","default":"auto","check":{"auto_or_int":[1,196]}}]`)}
		},
		"tunable default fails its check": func(m fstest.MapFS) {
			m[fw+"tunables.json"] = &fstest.MapFile{Data: []byte(`[{"key":"radio.{N}.channel","default":"x","check":{"auto_or_int":[1,196]},"source":"t"}]`)}
		},
		"tunable not tunable class": func(m fstest.MapFS) {
			m[fw+"tunables.json"] = &fstest.MapFile{Data: []byte(`[{"key":"radio.status","default":"a","check":{"enum":["a"]},"source":"t"}]`)}
		},
		"bad class line": func(m fstest.MapFS) {
			m[fw+"classes.txt"] = &fstest.MapFile{Data: []byte("model radio.status\n")}
		},
		"switch profile": func(m fstest.MapFS) { replace(m, "models/T1/model.json", "access_point", "switch") },
	} {
		m := goodModel()
		mutate(m)
		if _, err := load(m); err == nil {
			t.Errorf("%s: loaded without error", name)
		}
	}
}

// The directories on disk are exactly the models and firmware in the table,
// and each firmware has the files a profile needs, so a file left out of the
// embed shows up here.
func TestEveryModelDirectoryIsInTheTable(t *testing.T) {
	entries, err := os.ReadDir("models")
	if err != nil {
		t.Fatal(err)
	}
	var onDisk []string
	for _, e := range entries {
		if e.IsDir() {
			onDisk = append(onDisk, e.Name())
		}
	}
	if len(onDisk) != len(table) {
		t.Fatalf("%d model directories on disk, %d models in the table", len(onDisk), len(table))
	}
	for _, e := range table {
		dir := "models/" + e.model.Code
		if _, err := os.Stat(dir + "/model.json"); err != nil {
			t.Error(err)
		}
		fws, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		var n int
		for _, fw := range fws {
			if fw.IsDir() {
				n++
			}
		}
		if n != len(e.profiles) {
			t.Errorf("%s: %d firmware directories on disk, %d profiles in the table", e.model.Code, n, len(e.profiles))
		}
		for _, p := range e.profiles {
			for _, f := range []string{"firmware.json", "base.cfg", "classes.txt", "tunables.json", "vap.json", "deltas.json"} {
				if _, err := os.Stat(dir + "/" + p.Firmware.From.String() + "/" + f); err != nil {
					t.Errorf("%s %s: %v", e.model.Code, p.Firmware, err)
				}
			}
		}
	}
}
