package proto

import (
	"strconv"
	"strings"
)

// Health is what a PC knows about the condition of its disks and batteries. The agent only reports what the hardware
// says; the server decides what deserves a warning. Values that the hardware does not give are left out.
type Health struct {
	Disks     []DiskHealth    `json:"disks"`
	Batteries []BatteryHealth `json:"batteries"`
	NeedsTool bool            `json:"needsTool,omitempty"` // Linux: smartmontools is missing, so the disks could not be asked
}

// DiskHealth is one physical drive.
type DiskHealth struct {
	ID       string `json:"id"` // stays the same between reports: the serial number where there is one
	Model    string `json:"model"`
	Serial   string `json:"serial,omitempty"`
	Bus      string `json:"bus,omitempty"`  // NVMe, SATA, USB...
	Kind     string `json:"kind,omitempty"` // ssd | hdd
	Size     uint64 `json:"size,omitempty"`
	Verdict  string `json:"verdict,omitempty"`  // what the drive or the system says overall: ok | warning | failing; empty when it says nothing
	Critical int    `json:"critical,omitempty"` // NVMe critical warning bits

	Wear      *int    `json:"wear,omitempty"`      // percent of the rated life that is used
	Spare     *int    `json:"spare,omitempty"`     // percent of the reserve blocks that is left
	Realloc   *uint64 `json:"realloc,omitempty"`   // sectors the drive replaced
	Pending   *uint64 `json:"pending,omitempty"`   // sectors that could not be read and wait for replacement
	Uncorrect *uint64 `json:"uncorrect,omitempty"` // sectors or reads that could not be corrected
	Temp      *int    `json:"temp,omitempty"`      // Celsius
	Hours     *uint64 `json:"hours,omitempty"`     // time switched on
}

// BatteryHealth is one battery of the PC itself.
type BatteryHealth struct {
	ID       string `json:"id"`
	Model    string `json:"model,omitempty"`
	Capacity *int   `json:"capacity,omitempty"` // full charge as a percentage of what it held when new
	Cycles   *int   `json:"cycles,omitempty"`
	Service  bool   `json:"service,omitempty"` // the system itself says the battery needs service
}

const (
	maxHealthDisks     = 64
	maxHealthBatteries = 8
)

// Sanitize bounds what an agent reports (see Hello.Sanitize).
func (h Health) Sanitize() Health {
	cut := func(s string, n int) string {
		s = strings.TrimSpace(strings.Map(func(r rune) rune {
			if r < 0x20 || r == 0x7f {
				return -1
			}
			return r
		}, s))
		if r := []rune(s); len(r) > n {
			s = string(r[:n])
		}
		return s
	}
	pct := func(p *int, hi int) *int {
		if p == nil || *p < 0 {
			return nil
		}
		v := min(*p, hi)
		return &v
	}
	if len(h.Disks) > maxHealthDisks {
		h.Disks = h.Disks[:maxHealthDisks]
	}
	if len(h.Batteries) > maxHealthBatteries {
		h.Batteries = h.Batteries[:maxHealthBatteries]
	}
	out := Health{Disks: []DiskHealth{}, Batteries: []BatteryHealth{}, NeedsTool: h.NeedsTool}
	seen := map[string]bool{}
	id := func(s, fallback string) string {
		s = cut(s, 80)
		if s == "" {
			s = fallback
		}
		for base, n := s, 2; seen[s]; n++ {
			s = base + "#" + strconv.Itoa(n)
		}
		seen[s] = true
		return s
	}
	for _, d := range h.Disks {
		d.ID, d.Model, d.Serial, d.Bus, d.Kind = id(d.ID, "disk"), cut(d.Model, 80), cut(d.Serial, 60), cut(d.Bus, 20), cut(d.Kind, 10)
		switch d.Verdict {
		case "ok", "warning", "failing":
		default:
			d.Verdict = ""
		}
		d.Wear, d.Spare, d.Temp = pct(d.Wear, 255), pct(d.Spare, 100), pct(d.Temp, 200)
		out.Disks = append(out.Disks, d)
	}
	for _, b := range h.Batteries {
		b.ID, b.Model = id(b.ID, "battery"), cut(b.Model, 80)
		b.Capacity, b.Cycles = pct(b.Capacity, 100), pct(b.Cycles, 100000)
		out.Batteries = append(out.Batteries, b)
	}
	return out
}
