package server

import (
	"errors"
	"net/http"
	"os"
)

// handleHealthz is for uptime monitors: no sign-in, no details beyond ok/not ok and the version.
// It answers 503 when the data directory cannot be written, which is the failure that matters on a Pi
// (full or read-only SD card).
func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if err := s.dataWritable(); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "unhealthy", "version": s.cfg.Version})
		return
	}
	writeJSON(w, 200, map[string]any{"status": "ok", "version": s.cfg.Version})
}

func (s *Server) dataWritable() error {
	f, err := os.CreateTemp(s.cfg.DataDir, ".healthz-*") // a name of its own: two checks may run at the same time
	if err != nil {
		return err
	}
	_, werr := f.Write([]byte("ok"))
	cerr := f.Close()
	_ = os.Remove(f.Name())
	return errors.Join(werr, cerr)
}
