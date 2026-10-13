package worldstate

import (
	"errors"
	"time"
)

// NewPersonalClock uses the same accelerated waking-day calculation as the
// public clock. Only the saved game instant is restored, never elapsed offline
// wall time. Compiled schedules can therefore consume either clock unchanged.
func NewPersonalClock(gameTime time.Time) *Clock {
	gameTime = gameTime.UTC()
	date := time.Date(gameTime.Year(), gameTime.Month(), gameTime.Day(), 8, 30, 0, 0, time.UTC)
	days := date.Sub(gameCalendarStart) / (24 * time.Hour)
	active := 15 * time.Hour
	elapsedGame := time.Duration(days)*active + gameTime.Sub(date)
	elapsedReal := time.Duration(float64(elapsedGame) * float64(ShenmueDayLength) / float64(24*time.Hour))
	clock, _ := NewClock(time.Now().Add(-elapsedReal), "summer")
	clock.calendarSeason = true
	return clock
}

func (c *Clock) Pause() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.resume != nil {
		return
	}
	originalNow := c.now
	now := c.now()
	c.now = func() time.Time { return now }
	c.resume = func() {
		c.epoch = c.epoch.Add(originalNow().Sub(now))
		c.now = originalNow
	}
}

func (c *Clock) Resume() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.resume == nil {
		return
	}
	c.resume()
	c.resume = nil
}

// AdvancePersonalTime keeps the existing clock object and paused state so an
// in-flight checkpoint or event cleanup cannot restore a pre-wait epoch.
func (c *Clock) AdvancePersonalTime(target time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.calendarSeason {
		return errors.New("time transition requires a personal clock")
	}
	target = target.UTC()
	date := time.Date(target.Year(), target.Month(), target.Day(), 8, 30, 0, 0, time.UTC)
	if target.Before(date) || !target.Before(date.Add(15*time.Hour)) {
		return errors.New("target is outside the waking day")
	}
	days := date.Sub(gameCalendarStart) / (24 * time.Hour)
	elapsedGame := time.Duration(days)*15*time.Hour + target.Sub(date)
	elapsedReal := time.Duration(float64(elapsedGame) * float64(c.dayLength) / float64(24*time.Hour))
	c.epoch = c.now().Add(-elapsedReal)
	return nil
}
