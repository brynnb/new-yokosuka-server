package worldstate

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
)

// Shenmue I advances one in-game hour every four real minutes.
const ShenmueDayLength = 96 * time.Minute

const (
	gameDayStartHour = 8.5
	gameDayEndHour   = 23.5
	sunsetStartHour  = 18.0

	sunriseToDayHours    = 0.75
	dayToSunsetHours     = 1.0
	sunsetToEveningHours = 0.75
	eveningToNightHours  = 0.75
)

var timeOfDayNames = [...]string{"day", "sunset", "evening", "night"}
var weatherNames = [...]string{"clear", "overcast", "rain", "snow"}

var gameCalendarStart = time.Date(
	1986,
	time.June,
	9,
	8,
	30,
	0,
	0,
	time.UTC,
)

func timeOfDayForTime(gameTime time.Time) int {
	gameHour := float64(gameTime.Hour()) +
		float64(gameTime.Minute())/60 +
		float64(gameTime.Second())/3600
	switch {
	case gameHour < gameDayStartHour:
		return 3
	case gameHour < gameDayStartHour+sunriseToDayHours/2:
		return 1
	case gameHour < sunsetStartHour+dayToSunsetHours/2:
		return 0
	case gameHour < sunsetStartHour+dayToSunsetHours+
		sunsetToEveningHours/2:
		return 1
	case gameHour < sunsetStartHour+dayToSunsetHours+
		sunsetToEveningHours+eveningToNightHours/2:
		return 2
	default:
		return 3
	}
}

type Clock struct {
	mu               sync.RWMutex
	epoch            time.Time
	dayLength        time.Duration
	season           string
	weather          string
	revision         uint64
	now              func() time.Time
	pausedAt         *time.Time
	personalCalendar bool
}

// Public exploration retains its waking-day skip. A saved Story calendar must
// represent every hour: late-night calls, travel and rescues cross midnight.
// The same bounds drive snapshot interpolation and clock adjustments.
func calendarBounds(personal bool) (time.Time, float64, float64) {
	if personal {
		return gameCalendarStart.Truncate(24 * time.Hour), 0, 24
	}
	return gameCalendarStart, gameDayStartHour, gameDayEndHour
}

func NewClock(epoch time.Time, season string) (*Clock, error) {
	return newClock(epoch, ShenmueDayLength, season)
}

func newClock(epoch time.Time, dayLength time.Duration, season string) (*Clock, error) {
	if dayLength <= 0 {
		return nil, fmt.Errorf("day length must be positive")
	}
	normalizedSeason := strings.ToLower(strings.TrimSpace(season))
	if normalizedSeason != "summer" && normalizedSeason != "winter" {
		return nil, fmt.Errorf("season must be summer or winter")
	}
	return &Clock{
		epoch:     epoch,
		dayLength: dayLength,
		season:    normalizedSeason,
		weather:   "clear",
		revision:  1,
		now:       time.Now,
	}, nil
}

func (c *Clock) Snapshot() protocol.WorldState {
	c.mu.RLock()
	now := c.now()
	gameNow := c.gameNowLocked(now)
	paused := c.pausedAt != nil
	epoch := c.epoch
	dayLength := c.dayLength
	season := c.season
	weather := c.weather
	revision := c.revision
	personalCalendar := c.personalCalendar
	c.mu.RUnlock()

	elapsed := gameNow.Sub(epoch)
	if elapsed < 0 {
		elapsed = 0
	}
	calendarStart, dayStartHour, dayEndHour := calendarBounds(personalCalendar)
	activeHours := time.Duration((dayEndHour - dayStartHour) * float64(time.Hour))
	activeDayLength := time.Duration(
		float64(dayLength) * float64(activeHours) / float64(24*time.Hour),
	)
	dayNumber := int64(elapsed / activeDayLength)
	withinDay := elapsed % activeDayLength
	progress := float64(withinDay) / float64(activeDayLength)
	seasonIndex := 0
	if season == "winter" {
		seasonIndex = 1
	}
	weatherIndex := 0
	for index, name := range weatherNames {
		if weather == name {
			weatherIndex = index
			break
		}
	}
	gameTime := calendarStart.AddDate(0, 0, int(dayNumber)).Add(
		time.Duration(progress * float64(activeHours)),
	)
	if personalCalendar {
		// Match the existing browser WorldClock.seasonIndexForDate policy.
		// This is the project's two-season rule, not a recovered weather table.
		season, seasonIndex = "summer", 0
		if gameTime.Month() >= time.November || gameTime.Month() <= time.March {
			season, seasonIndex = "winter", 1
		}
	}
	timeIndex := timeOfDayForTime(gameTime)

	return protocol.WorldState{
		ServerTimeMs:   now.UnixMilli(),
		GameTimeMs:     gameTime.UnixMilli(),
		EpochMs:        epoch.UnixMilli(),
		DayLengthMs:    dayLength.Milliseconds(),
		Paused:         paused,
		DayStartHour:   dayStartHour,
		DayEndHour:     dayEndHour,
		DayNumber:      dayNumber,
		DayProgress:    progress,
		TimeOfDay:      timeOfDayNames[timeIndex],
		TimeOfDayIndex: timeIndex,
		Season:         season,
		SeasonIndex:    seasonIndex,
		Weather:        weather,
		WeatherIndex:   weatherIndex,
		Revision:       revision,
	}
}

func (c *Clock) SetNowForTest(now func() time.Time) {
	c.mu.Lock()
	c.now = now
	c.mu.Unlock()
}

// The personal calendar can stop during a scene; wall time must keep moving
// for network timestamps, challenge deadlines and the browser clock offset.
// The caller holds c.mu.
func (c *Clock) gameNowLocked(wallNow time.Time) time.Time {
	if c.pausedAt != nil {
		return *c.pausedAt
	}
	return wallNow
}

func (c *Clock) SetSeason(season string) error {
	normalized := strings.ToLower(strings.TrimSpace(season))
	if normalized != "summer" && normalized != "winter" {
		return fmt.Errorf("season must be summer or winter")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.season != normalized {
		c.season = normalized
		c.revision++
	}
	return nil
}

func (c *Clock) SetGameSecond(gameSecond int) (protocol.WorldState, error) {
	c.mu.Lock()
	_, dayStartHour, dayEndHour := calendarBounds(c.personalCalendar)
	dayStartSecond := int(dayStartHour * 60 * 60)
	dayEndSecond := int(dayEndHour * 60 * 60)
	if gameSecond < dayStartSecond || gameSecond >= dayEndSecond {
		c.mu.Unlock()
		return protocol.WorldState{}, fmt.Errorf("game time must be within the clock's %g–%g hour range", dayStartHour, dayEndHour)
	}

	now := c.gameNowLocked(c.now())
	elapsed := now.Sub(c.epoch)
	if elapsed < 0 {
		elapsed = 0
	}
	activeHours := time.Duration((dayEndHour - dayStartHour) * float64(time.Hour))
	activeDayLength := time.Duration(
		float64(c.dayLength) * float64(activeHours) / float64(24*time.Hour),
	)
	dayNumber := elapsed / activeDayLength
	secondsIntoDay := time.Duration(gameSecond-dayStartSecond) * time.Second
	withinDay := time.Duration(
		float64(activeDayLength) * float64(secondsIntoDay) / float64(activeHours),
	)
	c.epoch = now.Add(-time.Duration(dayNumber)*activeDayLength - withinDay)
	c.revision++
	c.mu.Unlock()

	return c.Snapshot(), nil
}

func (c *Clock) SetWeather(weather string) error {
	normalized := strings.ToLower(strings.TrimSpace(weather))
	valid := false
	for _, name := range weatherNames {
		if normalized == name {
			valid = true
			break
		}
	}
	if !valid {
		return fmt.Errorf("weather must be clear, overcast, rain, or snow")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.weather != normalized {
		c.weather = normalized
		c.revision++
	}
	return nil
}
