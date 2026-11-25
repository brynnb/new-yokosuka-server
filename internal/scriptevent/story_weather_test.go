package scriptevent

import "testing"

func TestMaiAlleyPersonalNativeForecast(t *testing.T) {
	for _, c := range []struct {
		day   int
		hour  float64
		class int
		admit bool
	}{
		{4, 12, 0, true}, {8, 15, 1, true}, {8, 12, 2, false}, {11, 12, 3, true},
	} {
		date := CalendarDate{Year: 1986, Month: 12, Day: c.day}
		got, ok := storyWeatherClass(&date, &c.hour)
		if !ok || got != c.class {
			t.Errorf("Dec %d %.2f class = %d, known %v", c.day, c.hour, got, ok)
		}
		facts := WorldFacts{GameDate: &date, GameHour: &c.hour}
		if forecastAllowsRegion("s1.mfsy.mai-alley", facts) != c.admit {
			t.Errorf("Dec %d %.2f admission, want %v", c.day, c.hour, c.admit)
		}
	}
	if forecastAllowsRegion("s1.mfsy.mai-alley", WorldFacts{}) {
		t.Error("missing personal date admitted Mai")
	}
	if !forecastAllowsRegion("s1.d000.drunkard", WorldFacts{}) {
		t.Error("weather affected an unrelated region")
	}
}
