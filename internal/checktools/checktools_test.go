package checktools

import (
	"errors"
	"testing"

	"aisuan/internal/contract"
)

func TestDetectAndStatus(t *testing.T) {
	fake := func(name string) (string, error) {
		if name == "lscpu" {
			return "/usr/bin/lscpu", nil
		}
		return "", errors.New("not found")
	}

	tools := Detect([]string{"lscpu", "storcli"}, fake)

	if !tools["lscpu"].Present {
		t.Errorf("lscpu.Present = false, want true")
	}
	if tools["storcli"].Present {
		t.Errorf("storcli.Present = true, want false")
	}

	if got := Status(tools); got != contract.ExitPartial {
		t.Errorf("Status() = %d, want ExitPartial (%d)", got, contract.ExitPartial)
	}
}

func TestStatusAllPresent(t *testing.T) {
	fake := func(string) (string, error) { return "/bin/tool", nil }
	tools := Detect([]string{"lscpu", "dmidecode"}, fake)
	if got := Status(tools); got != contract.ExitOK {
		t.Errorf("Status() = %d, want ExitOK (%d)", got, contract.ExitOK)
	}
}
