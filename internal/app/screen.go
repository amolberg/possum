package app

import (
	"context"
	"sync"
	"time"

	"github.com/amolberg/possum/internal/display"
	"github.com/amolberg/possum/internal/input"
)

const (
	// lockScreenTime is how long the lock screen stays visible without input.
	lockScreenTime = time.Minute
	// settle is how long input doesn't count after going dark, for whoever
	// still has a hand on the mouse.
	settle = 2 * time.Second
	// again is how soon monitors have to light up once more to tell that
	// someone is there. Switching standby can keep the desktop busy for seconds.
	again = 10 * time.Second
)

// screen decides whether the monitors are dark while playing dead, or show the
// lock screen because someone wants to unlock the PC.
type screen struct {
	app       *App
	in        *input.Inputs // nil to stay dark no matter what
	started   bool
	visible   bool
	since     time.Time // when that last changed
	bumped    time.Time // when monitors last lit up by themselves
	refreshed time.Time
}

func (s *screen) check(ctx context.Context) {
	// Taken for the first time, this waits until everything is dark.
	unlock, err := s.app.Store.Lock()
	if err != nil {
		return
	}
	defer unlock()
	st, err := s.app.Store.Load()
	if err != nil || !st.Asleep() || len(st.Monitors) == 0 {
		return
	}
	if s.in == nil {
		if display.LitUp(st.Monitors) {
			display.StandbyAgain(ctx)
		}
		return
	}
	if !s.started {
		s.started, s.since = true, time.Now()
		s.in.Ignore(settle)
	}
	if time.Since(s.refreshed) > time.Second {
		s.in.Refresh()
		s.refreshed = time.Now()
	}
	if s.visible {
		if time.Since(s.since) > lockScreenTime && time.Since(s.in.Last()) > lockScreenTime {
			s.hide(ctx, st.Monitors)
		}
		return
	}
	lit := display.LitUp(st.Monitors)
	switch {
	case s.in.Insisting(), lit && time.Since(s.bumped) < again:
		s.show(ctx, st.Monitors)
	case lit:
		// Input from a device that couldn't be held. It may have been a bump,
		// but if it goes on, the monitors light up again right away.
		display.StandbyAgain(ctx)
		if time.Since(s.since) > settle {
			s.bumped = time.Now()
		}
	}
}

func (s *screen) show(ctx context.Context, monitors []display.Monitor) {
	var released sync.WaitGroup
	released.Go(func() { s.in.Release(ctx) })
	// If this fails, the password can still be typed in the dark.
	display.On(ctx, monitors)
	released.Wait()
	s.visible, s.since = true, time.Now()
}

func (s *screen) hide(ctx context.Context, monitors []display.Monitor) {
	s.in.Hold()
	display.Off(ctx, monitors)
	s.in.Ignore(settle)
	s.visible, s.since = false, time.Now()
}
