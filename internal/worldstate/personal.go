package worldstate

import (
	"errors"
	"time"
)

// NewPersonalClock retains the public clock's four-real-minutes-per-game-hour
// pace, but not its automatic bedtime skip. Original late-night story events
// require a continuous calendar. Restore the saved instant, never offline time.
func NewPersonalClock(gameTime time.Time) *Clock {
	gameTime = gameTime.UTC()
	calendarStart, _, _ := calendarBounds(true)
	elapsedGame := gameTime.Sub(calendarStart)
	elapsedReal := time.Duration(float64(elapsedGame) * float64(ShenmueDayLength) / float64(24*time.Hour))
	clock, _ := NewClock(time.Now().Add(-elapsedReal), "summer")
	clock.personalCalendar = true
	return clock
}

func (c *Clock) Pause() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pausedAt != nil {
		return
	}
	now := c.now()
	c.pausedAt = &now
	c.revision++
}

func (c *Clock) Resume() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pausedAt == nil {
		return
	}
	c.epoch = c.epoch.Add(c.now().Sub(*c.pausedAt))
	c.pausedAt = nil
	c.revision++
}

// AdvancePersonalTime keeps the existing clock object and paused state so an
// in-flight checkpoint or event cleanup cannot restore a pre-wait epoch.
func (c *Clock) AdvancePersonalTime(target time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.personalCalendar {
		return errors.New("time transition requires a personal clock")
	}
	target = target.UTC()
	calendarStart, _, _ := calendarBounds(true)
	if target.Before(calendarStart) {
		return errors.New("target precedes the personal calendar")
	}
	elapsedGame := target.Sub(calendarStart)
	elapsedReal := time.Duration(float64(elapsedGame) * float64(c.dayLength) / float64(24*time.Hour))
	c.epoch = c.gameNowLocked(c.now()).Add(-elapsedReal)
	return nil
}
