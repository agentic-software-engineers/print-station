package web

import (
	"context"
	"net/http"
	"time"
)

// updateTimeout is how long an update may take.
const updateTimeout = 10 * time.Minute

// Restart says when an update lies in place and the program has to start anew.
func (s *Server) Restart() <-chan struct{} { return s.restart }

// newer answers with the newer version, which is empty when none is known.
func (s *Server) newer(w http.ResponseWriter, _ *http.Request) error {
	return reply(w, http.StatusOK, map[string]string{"newer": s.updates.Newer()})
}

func (s *Server) checkUpdate(w http.ResponseWriter, r *http.Request) error {
	if err := s.updates.Check(r.Context()); err != nil {
		return err
	}
	return s.newer(w, r)
}

func (s *Server) update(w http.ResponseWriter, r *http.Request) error {
	release, err := s.fleet.Hold()
	if err != nil {
		return err
	}
	// The update goes on when the page that started it closes.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), updateTimeout)
	defer cancel()
	if err := s.updates.Install(ctx); err != nil {
		release()
		return err
	}
	// No print starts any more until the new version runs.
	s.restart <- struct{}{}
	return reply(w, http.StatusOK, map[string]string{})
}
