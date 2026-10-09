package worldstate

import "time"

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
