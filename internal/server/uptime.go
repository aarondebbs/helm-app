package server

import (
	"net/http"
	"time"
)

// Reachability history. Once a minute every approved PC is counted as reachable or not. That gives each PC a strip of
// 30 days (one cell per day) and the whole fleet a line of hourly reachability for the last 7 days.

const (
	uptimeDays  = 30
	fleetHours  = 24 * 7
	downSoftPct = 1  // a day with at least this share of missed samples shows as degraded
	downHardPct = 10 // ... and as down from this share on
)

type dayCount struct {
	Day  int32 `json:"d"` // days since the Unix epoch, UTC
	Up   int32 `json:"u"`
	Down int32 `json:"x"`
}

type hourCount struct {
	Hour int64 `json:"h"` // hours since the Unix epoch, UTC
	On   int32 `json:"o"` // sum of PCs reachable over all samples in the hour
	Tot  int32 `json:"t"` // sum of PCs counted over all samples in the hour
}

// addSample counts one minute for one PC and keeps only the newest uptimeDays days.
func addSample(days []dayCount, day int32, up bool) []dayCount {
	if n := len(days); n == 0 || days[n-1].Day != day {
		days = append(days, dayCount{Day: day})
	}
	if up {
		days[len(days)-1].Up++
	} else {
		days[len(days)-1].Down++
	}
	if len(days) > uptimeDays {
		days = days[len(days)-uptimeDays:]
	}
	return days
}

// stripFor turns the counters into one character per day, oldest first, ending today:
// u reachable, d some downtime, x mostly down, n no data (before the PC was known).
func stripFor(days []dayCount, today int32) string {
	out := make([]byte, uptimeDays)
	for i := range out {
		out[i] = 'n'
	}
	for _, c := range days {
		idx := int(c.Day-today) + uptimeDays - 1
		if idx < 0 || idx >= uptimeDays {
			continue
		}
		tot := c.Up + c.Down
		switch {
		case tot == 0:
			out[idx] = 'n'
		case c.Down*100 >= tot*downHardPct:
			out[idx] = 'x'
		case c.Down*100 >= tot*downSoftPct:
			out[idx] = 'd'
		default:
			out[idx] = 'u'
		}
	}
	return string(out)
}

func (s *Server) sampleUptime() {
	now := time.Now().UTC()
	day, hour := int32(now.Unix()/86400), now.Unix()/3600
	online := s.hub.onlineIDs()
	type pc struct {
		id string
		up bool
	}
	var pcs []pc
	for _, d := range s.st.devices() {
		if d.Approved {
			pcs = append(pcs, pc{d.ID, online[d.ID] != nil})
		}
	}
	s.markSeen()
	s.db.later(func(d *dbData) {
		if d.Uptime == nil {
			d.Uptime = map[string][]dayCount{}
		}
		on := int32(0)
		for _, p := range pcs {
			d.Uptime[p.id] = addSample(d.Uptime[p.id], day, p.up)
			if p.up {
				on++
			}
		}
		if len(pcs) == 0 {
			return
		}
		if n := len(d.FleetHours); n == 0 || d.FleetHours[n-1].Hour != hour {
			d.FleetHours = append(d.FleetHours, hourCount{Hour: hour})
		}
		h := &d.FleetHours[len(d.FleetHours)-1]
		h.On += on
		h.Tot += int32(len(pcs))
		if len(d.FleetHours) > fleetHours {
			d.FleetHours = d.FleetHours[len(d.FleetHours)-fleetHours:]
		}
	})
}

type fleetPoint struct {
	T   int64   `json:"t"`   // unix seconds at the start of the hour
	Pct float64 `json:"pct"` // share of PCs that were reachable, 0 to 100
}

func (s *Server) handleUptime(w http.ResponseWriter, r *http.Request, sess *session) {
	today := int32(time.Now().UTC().Unix() / 86400)
	strips := map[string]string{}
	var fleet []fleetPoint
	s.db.view(func(d *dbData) {
		for id, days := range d.Uptime {
			strips[id] = stripFor(days, today)
		}
		for _, h := range d.FleetHours {
			if h.Tot > 0 {
				fleet = append(fleet, fleetPoint{T: h.Hour * 3600, Pct: float64(h.On) * 100 / float64(h.Tot)})
			}
		}
	})
	if fleet == nil {
		fleet = []fleetPoint{}
	}
	writeJSON(w, 200, map[string]any{"days": uptimeDays, "strips": strips, "fleet": fleet})
}
