package runner

import (
	"regexp"
	"strconv"
	"strings"
)

// RecapHost holds per-host task counters parsed from Ansible PLAY RECAP.
type RecapHost struct {
	Host        string `json:"host"`
	OK          int    `json:"ok"`
	Changed     int    `json:"changed"`
	Unreachable int    `json:"unreachable"`
	Failed      int    `json:"failed"`
	Skipped     int    `json:"skipped"`
	Rescued     int    `json:"rescued"`
	Ignored     int    `json:"ignored"`
}

// RecapTotals aggregates counters across all hosts in PLAY RECAP.
type RecapTotals struct {
	OK          int `json:"ok"`
	Changed     int `json:"changed"`
	Unreachable int `json:"unreachable"`
	Failed      int `json:"failed"`
	Skipped     int `json:"skipped"`
	Rescued     int `json:"rescued"`
	Ignored     int `json:"ignored"`
}

// Recap contains parsed PLAY RECAP host statistics and aggregated totals.
type Recap struct {
	Hosts  []RecapHost `json:"hosts"`
	Totals RecapTotals `json:"totals"`
}

var (
	recapLinePattern = regexp.MustCompile(`^\s*(\S+)\s*:\s+(.+)$`)
	recapStatPattern = regexp.MustCompile(`\b(ok|changed|unreachable|failed|skipped|rescued|ignored)=(\d+)\b`)
)

// RecapParser incrementally extracts Ansible PLAY RECAP summaries from plain log lines.
type RecapParser struct {
	inRecap bool
	hosts   []RecapHost
	byHost  map[string]int
}

// NewRecapParser creates a fresh incremental PLAY RECAP parser.
func NewRecapParser() *RecapParser {
	return &RecapParser{
		byHost: make(map[string]int),
	}
}

// Feed inspects a single ANSI-stripped output line and reports whether recap state changed.
func (rp *RecapParser) Feed(plainLine string) bool {
	trimmed := strings.TrimSpace(plainLine)
	if strings.HasPrefix(trimmed, "PLAY RECAP") {
		rp.inRecap = true
		return false
	}
	if !rp.inRecap {
		return false
	}
	if trimmed == "" {
		if len(rp.hosts) > 0 {
			rp.inRecap = false
		}
		return false
	}

	m := recapLinePattern.FindStringSubmatch(trimmed)
	if len(m) < 3 {
		if len(rp.hosts) > 0 {
			rp.inRecap = false
		}
		return false
	}

	stats := recapStatPattern.FindAllStringSubmatch(m[2], -1)
	if len(stats) == 0 {
		return false
	}

	entry := RecapHost{Host: m[1]}
	for _, kv := range stats {
		n, err := strconv.Atoi(kv[2])
		if err != nil {
			continue
		}
		switch kv[1] {
		case "ok":
			entry.OK = n
		case "changed":
			entry.Changed = n
		case "unreachable":
			entry.Unreachable = n
		case "failed":
			entry.Failed = n
		case "skipped":
			entry.Skipped = n
		case "rescued":
			entry.Rescued = n
		case "ignored":
			entry.Ignored = n
		}
	}

	if idx, exists := rp.byHost[entry.Host]; exists {
		rp.hosts[idx] = entry
	} else {
		rp.byHost[entry.Host] = len(rp.hosts)
		rp.hosts = append(rp.hosts, entry)
	}
	return true
}

// Snapshot returns a copy of the parsed Recap, or nil if no PLAY RECAP host lines were seen.
func (rp *RecapParser) Snapshot() *Recap {
	if len(rp.hosts) == 0 {
		return nil
	}
	hostsCopy := make([]RecapHost, len(rp.hosts))
	copy(hostsCopy, rp.hosts)

	var totals RecapTotals
	for _, h := range hostsCopy {
		totals.OK += h.OK
		totals.Changed += h.Changed
		totals.Unreachable += h.Unreachable
		totals.Failed += h.Failed
		totals.Skipped += h.Skipped
		totals.Rescued += h.Rescued
		totals.Ignored += h.Ignored
	}
	return &Recap{
		Hosts:  hostsCopy,
		Totals: totals,
	}
}
