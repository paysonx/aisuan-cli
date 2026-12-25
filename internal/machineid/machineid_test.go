package machineid

import (
	"errors"
	"os"
	"testing"
)

// fakeProbes 提供可注入的文件、dmidecode 与主机名结果。
type fakeProbes struct {
	files     map[string]string
	dmidecode map[string]string
	hostname  string
}

func (f *fakeProbes) probes() probes {
	return probes{
		readFile: func(path string) ([]byte, error) {
			if v, ok := f.files[path]; ok {
				return []byte(v), nil
			}
			return nil, os.ErrNotExist
		},
		run: func(name string, args ...string) ([]byte, error) {
			if name != "dmidecode" || len(args) != 2 || args[0] != "-s" {
				return nil, errors.New("unexpected command")
			}
			if v, ok := f.dmidecode[args[1]]; ok {
				return []byte(v), nil
			}
			return nil, errors.New("no such field")
		},
		hostname: func() (string, error) {
			if f.hostname == "" {
				return "", errors.New("no hostname")
			}
			return f.hostname, nil
		},
	}
}

func TestResolvePrefersProductSerial(t *testing.T) {
	got := resolveWith((&fakeProbes{
		files: map[string]string{
			"/sys/class/dmi/id/product_serial": "  ABC12345\n",
			"/sys/class/dmi/id/board_serial":   "should-not-be-used",
		},
		hostname: "host-a",
	}).probes())
	if got.ID != "ABC12345" || got.Source != SourceProductSerial {
		t.Fatalf("got %+v, want ID=ABC12345 source=%s", got, SourceProductSerial)
	}
}

func TestResolveSkipsPlaceholderProductSerial(t *testing.T) {
	got := resolveWith((&fakeProbes{
		files: map[string]string{
			"/sys/class/dmi/id/product_serial": "To be filled by O.E.M.",
			"/sys/class/dmi/id/board_serial":   "07E5910_P11B057522",
		},
		hostname: "host-a",
	}).probes())
	if got.ID != "07E5910_P11B057522" || got.Source != SourceBoardSerial {
		t.Fatalf("got %+v, want board serial fallback", got)
	}
}

func TestResolveFallsBackToDmidecodeWhenSysfsMissing(t *testing.T) {
	got := resolveWith((&fakeProbes{
		dmidecode: map[string]string{
			"system-serial-number":    "To Be Filled By O.E.M.",
			"baseboard-serial-number": " DMI-BOARD-9 ",
		},
		hostname: "host-a",
	}).probes())
	if got.ID != "DMI-BOARD-9" || got.Source != SourceDMIBoardSerial {
		t.Fatalf("got %+v, want dmidecode board serial", got)
	}
}

func TestResolveUsesProductUUIDAfterSerials(t *testing.T) {
	got := resolveWith((&fakeProbes{
		files: map[string]string{
			"/sys/class/dmi/id/product_uuid": "9d259af7-e00e-d318-a73a-345a606f1530",
		},
		dmidecode: map[string]string{"board_serial": "ignored"},
		hostname:  "host-a",
	}).probes())
	if got.ID != "9d259af7-e00e-d318-a73a-345a606f1530" || got.Source != SourceProductUUID {
		t.Fatalf("got %+v, want product uuid", got)
	}
}

func TestResolveFallsBackToHostnameThenUnknown(t *testing.T) {
	placeholder := &fakeProbes{
		files: map[string]string{
			"/sys/class/dmi/id/product_serial": "To be filled by O.E.M.",
			"/sys/class/dmi/id/board_serial":   "Default string",
			"/sys/class/dmi/id/product_uuid":   "00000000-0000-0000-0000-000000000000",
			"/sys/class/dmi/id/chassis_serial": "Not Specified",
		},
		hostname: "node-17",
	}
	if got := resolveWith(placeholder.probes()); got.ID != "node-17" || got.Source != SourceHostname {
		t.Fatalf("got %+v, want hostname fallback", got)
	}

	placeholder.hostname = "localhost"
	if got := resolveWith(placeholder.probes()); got.ID != "unknown" || got.Source != SourceUnknown {
		t.Fatalf("got %+v, want unknown fallback for generic hostname", got)
	}
}

func TestNormalizeFiltersPlaceholders(t *testing.T) {
	reject := []string{
		"", "   ", "\x00", "To be filled by O.E.M.", "to be filled by oem",
		"O.E.M.", "None", "N/A", "Default string", "System Serial Number",
		"00000000-0000-0000-0000-000000000000", "ffffffff-ffff-ffff-ffff-ffffffffffff",
		"03000200-0400-0500-0006-000700080009", "----", "123456789",
	}
	for _, raw := range reject {
		if v, ok := Normalize(raw); ok {
			t.Errorf("Normalize(%q) = %q, want rejected", raw, v)
		}
	}
	accept := map[string]string{
		"  ABC123  ":                           "ABC123",
		`"ABC123"`:                             "ABC123",
		"07E5910_P11B057522":                   "07E5910_P11B057522",
		"9d259af7-e00e-d318-a73a-345a606f1530": "9d259af7-e00e-d318-a73a-345a606f1530",
	}
	for raw, want := range accept {
		got, ok := Normalize(raw)
		if !ok || got != want {
			t.Errorf("Normalize(%q) = %q, %v; want %q, true", raw, got, ok, want)
		}
	}
}

func TestResolveReturnsNonEmptyOnCurrentHost(t *testing.T) {
	got := Resolve()
	if got.ID == "" || got.Source == "" {
		t.Fatalf("Resolve() = %+v, want non-empty ID and source", got)
	}
	b, _ := os.ReadFile("/sys/class/dmi/id/product_serial")
	t.Logf("host machine-id=%q source=%q product_serial=%q", got.ID, got.Source, string(b))
}
