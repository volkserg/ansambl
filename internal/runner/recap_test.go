package runner

import (
	"reflect"
	"testing"

	"ansambl/internal/ansi"
)

func TestRecapParser(t *testing.T) {
	lines := []string{
		"PLAY [Configure webservers] ****************************************************",
		"ok: [web-01]",
		"\x1b[0;32mPLAY RECAP *********************************************************************\x1b[0m",
		"\x1b[0;32mweb-01\x1b[0m                     : \x1b[0;32mok=3\x1b[0m    \x1b[0;33mchanged=1\x1b[0m    unreachable=0    failed=0    skipped=1    rescued=0    ignored=0   ",
		"db-01                      : ok=2    changed=0    unreachable=0    failed=1    skipped=0    rescued=1    ignored=2   ",
		"",
		"unrelated: ok=99",
	}

	p := NewRecapParser()
	updates := 0
	for _, raw := range lines {
		if p.Feed(ansi.Strip(raw)) {
			updates++
		}
	}
	if updates != 2 {
		t.Fatalf("updates = %d, want 2", updates)
	}

	got := p.Snapshot()
	want := &Recap{
		Hosts: []RecapHost{
			{Host: "web-01", OK: 3, Changed: 1, Skipped: 1},
			{Host: "db-01", OK: 2, Failed: 1, Rescued: 1, Ignored: 2},
		},
		Totals: RecapTotals{
			OK:      5,
			Changed: 1,
			Failed:  1,
			Skipped: 1,
			Rescued: 1,
			Ignored: 2,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Recap = %#v, want %#v", got, want)
	}
}
