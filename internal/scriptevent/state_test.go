package scriptevent

import (
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestPersonalMinuteRecordUsesExactAuthoritativeClock(t *testing.T) {
	date := CalendarDate{Year: 1986, Month: 12, Day: 23}
	hour := 13.5
	state := eventState{CharacterScriptState: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Progress: map[string]float64{}}, facts: WorldFacts{GameDate: &date, GameHour: &hour}}
	want := time.Date(1986, 12, 23, 13, 30, 0, 0, time.UTC).Unix() / 60
	query := scriptruntime.Event{Name: "game_minute"}
	value, err := state.resolveQuery(query)
	got, parseErr := strconv.ParseFloat(value.Value, 64)
	if err != nil || parseErr != nil || got != float64(want) {
		t.Fatal(value, err)
	}
	record := scriptruntime.Event{Name: "record_game_minute", Sequence: 9, Arguments: []scriptcontent.CompiledArgument{staticEventArgument("string", "story.s1.ticket.minute")}}
	if err := state.stage(record); err != nil {
		t.Fatal(err)
	}
	if state.Progress["story.s1.ticket.minute"] != float64(want) || len(state.effects) != 1 || state.effects[0].Name != "set_progress" {
		t.Fatal("minute bypassed ordinary transaction", state.effects, state.Progress)
	}
	// A full four-hour boundary survives the midnight/day change exactly.
	hour = 23.5
	date.Day = 24
	before, _ := state.resolveQuery(query)
	b, _ := strconv.ParseFloat(before.Value, 64)
	date.Day = 25
	hour = 3.5
	after, _ := state.resolveQuery(query)
	a, _ := strconv.ParseFloat(after.Value, 64)
	if a-b != 240 {
		t.Fatal("calendar minute discontinuity", a, b)
	}
	for _, invalid := range []float64{-1, 24, math.NaN(), math.Inf(1)} {
		hour = invalid
		if _, err := state.resolveQuery(query); err == nil {
			t.Fatal("invalid hour accepted", invalid)
		}
	}
	hour = 10
	state.facts.GameDate = nil
	if _, err := state.resolveQuery(query); err == nil {
		t.Fatal("missing date accepted")
	}
	state.facts.GameDate = &date
	state.PlayMode = store.FreeRoamMode
	if err := state.stage(record); err == nil {
		t.Fatal("free roam recorded personal appointment")
	}
}

func TestPersonalActorPresenceUsesSavedFlagsWithoutMutatingAnotherView(t *testing.T) {
	facts := WorldFacts{ActorPresence: map[string]bool{"TOM_": true, "TOMH": true}}
	a := eventState{CharacterScriptState: store.CharacterScriptState{PlayMode: store.StoryMode, Flags: map[string]bool{"story.s1.tom-farewell.completed": true}}, facts: facts}
	b := eventState{CharacterScriptState: store.CharacterScriptState{PlayMode: store.StoryMode, Flags: map[string]bool{}}, facts: facts}
	query := func(state *eventState, actor string) string {
		t.Helper()
		v, err := state.resolveQuery(scriptruntime.Event{Name: "actor_present", Arguments: []scriptcontent.CompiledArgument{staticEventArgument("string", actor)}})
		if err != nil {
			t.Fatal(err)
		}
		return v.Value
	}
	if query(&a, "TOM_") != "false" || query(&b, "TOM_") != "true" || query(&a, "TOMH") != "true" || !facts.ActorPresence["TOM_"] {
		t.Fatal("personal absence leaked or wrong actor hidden")
	}
	a.PlayMode = store.FreeRoamMode
	if query(&a, "TOM_") != "true" {
		t.Fatal("free roam hid Tom")
	}
	a.PlayMode = store.StoryMode
	a.Flags = map[string]bool{}
	if query(&a, "TOM_") != "true" {
		t.Fatal("changed viewer did not restore Tom")
	}
}

func TestEventStateIncrementProgressStagesExactDelta(t *testing.T) {
	state := eventState{CharacterScriptState: store.CharacterScriptState{
		Progress: map[string]float64{"native.counter": 2},
	}}
	event := scriptruntime.Event{
		Type: "command", Name: "increment_progress", Sequence: 7,
		Arguments: []scriptcontent.CompiledArgument{
			staticEventArgument("string", "native.counter"),
			staticEventArgument("number", "1.5"),
		},
	}
	if err := state.stage(event); err != nil {
		t.Fatal(err)
	}
	if state.Progress["native.counter"] != 3.5 || len(state.effects) != 1 {
		t.Fatalf("state=%#v effects=%#v", state.Progress, state.effects)
	}
	if got := *state.effects[0].Arguments[1].Value; got != "1.5" {
		t.Fatalf("staged delta=%q, want 1.5", got)
	}
}

func TestEventStateRandomIntegerUsesAuthoritativeSource(t *testing.T) {
	called := false
	state := eventState{randomInteger: func(minimum, maximum int64) (int64, error) {
		called = true
		if minimum != -3 || maximum != 3 {
			t.Fatalf("range=[%d,%d], want [-3,3]", minimum, maximum)
		}
		return 2, nil
	}}
	event := scriptruntime.Event{
		Type: "query", Name: "random_integer",
		Arguments: []scriptcontent.CompiledArgument{
			staticEventArgument("number", "-3"),
			staticEventArgument("number", "3"),
		},
	}
	value, err := state.resolveQuery(event)
	if err != nil {
		t.Fatal(err)
	}
	if !called || value.Type != "number" || value.Value != "2" {
		t.Fatalf("called=%v value=%#v", called, value)
	}
}

func TestEventStateGameDateComparisonUsesAuthoritativeCalendar(t *testing.T) {
	date := CalendarDate{Year: 1986, Month: 4, Day: 1}
	state := eventState{facts: WorldFacts{GameDate: &date}}
	event := scriptruntime.Event{
		Type: "query", Name: "game_date_on_or_after",
		Arguments: []scriptcontent.CompiledArgument{
			staticEventArgument("number", "4"),
			staticEventArgument("number", "1"),
		},
	}
	value, err := state.resolveQuery(event)
	if err != nil {
		t.Fatal(err)
	}
	if value.Type != "bool" || value.Value != "true" {
		t.Fatalf("value=%#v, want true", value)
	}

	state.facts.GameDate = nil
	if _, err := state.resolveQuery(event); err == nil {
		t.Fatal("missing authoritative game date must fail closed")
	}
	event.Arguments[1] = staticEventArgument("number", "31")
	if _, err := state.resolveQuery(event); err == nil {
		t.Fatal("impossible calendar date must be rejected")
	}
}

func TestEventIntegerRejectsValuesYarnCannotRepresentExactly(t *testing.T) {
	event := scriptruntime.Event{Name: "random_integer", Arguments: []scriptcontent.CompiledArgument{
		staticEventArgument("number", "9007199254740992"),
	}}
	if _, err := eventInteger(event, 0); err == nil {
		t.Fatal("expected unsafe integer to be rejected")
	}
}

func TestStoryActorPresenceAllowsS1AndS2Prefixes(t *testing.T) {
	valid := []byte(`{
		"schema": "new-yokosuka-story-actor-presence-v1",
		"rules": [
			{"actorCode": "TOM_", "excludedFlags": ["story.s1.tom-farewell.completed"]},
			{"actorCode": "JOY_", "excludedFlags": ["story.s2.aberdeen-intro.completed"], "replacedWhen": {"requiredFlags": ["story.s2.opening.completed"], "excludedFlags": ["story.s2.joy-departed"]}}
		]
	}`)
	rules, err := parseStoryActorPresence(valid)
	if err != nil {
		t.Fatalf("parseStoryActorPresence failed for S1/S2 rules: %v", err)
	}
	if len(rules["JOY_"]) != 1 || rules["JOY_"][0] != "story.s2.aberdeen-intro.completed" {
		t.Fatalf("unexpected JOY_ rule: %#v", rules["JOY_"])
	}

	invalid := []byte(`{
		"schema": "new-yokosuka-story-actor-presence-v1",
		"rules": [
			{"actorCode": "JOY_", "excludedFlags": ["story.s3.invalid.flag"]}
		]
	}`)
	if _, err := parseStoryActorPresence(invalid); err == nil {
		t.Fatal("expected non-S1/S2 actor presence flag to be rejected")
	}
}

func TestEventStateHKDIsIsolatedFromYen(t *testing.T) {
	state := eventState{CharacterScriptState: store.CharacterScriptState{
		PlayMode:         store.StoryMode,
		OpeningCompleted: true,
		Yen:              22836,
		HKD:              100,
	}}

	hkdVal, err := state.resolveQuery(scriptruntime.Event{Name: "hkd"})
	if err != nil || hkdVal.Type != "number" || hkdVal.Value != "100" {
		t.Fatalf("hkd query = %+v, err=%v", hkdVal, err)
	}

	grant := scriptruntime.Event{
		Type: "command", Name: "grant_hkd", Sequence: 1,
		Arguments: []scriptcontent.CompiledArgument{
			staticEventArgument("number", "500"),
			staticEventArgument("string", "hong kong exchange"),
		},
	}
	if err := state.stage(grant); err != nil {
		t.Fatalf("grant_hkd failed: %v", err)
	}
	if state.HKD != 600 || state.Yen != 22836 {
		t.Fatalf("after grant_hkd: HKD=%d Yen=%d, want HKD=600 Yen=22836", state.HKD, state.Yen)
	}

	spend := scriptruntime.Event{
		Type: "command", Name: "spend_hkd", Sequence: 2,
		Arguments: []scriptcontent.CompiledArgument{
			staticEventArgument("number", "250"),
			staticEventArgument("string", "guest house"),
		},
	}
	if err := state.stage(spend); err != nil {
		t.Fatalf("spend_hkd failed: %v", err)
	}
	if state.HKD != 350 || state.Yen != 22836 {
		t.Fatalf("after spend_hkd: HKD=%d Yen=%d, want HKD=350 Yen=22836", state.HKD, state.Yen)
	}

	overspend := scriptruntime.Event{
		Type: "command", Name: "spend_hkd", Sequence: 3,
		Arguments: []scriptcontent.CompiledArgument{
			staticEventArgument("number", "500"),
			staticEventArgument("string", "too expensive"),
		},
	}
	if err := state.stage(overspend); err != store.ErrInsufficient {
		t.Fatalf("overspend err = %v, want ErrInsufficient", err)
	}
	if state.HKD != 350 || state.Yen != 22836 {
		t.Fatalf("after failed spend_hkd: HKD=%d Yen=%d", state.HKD, state.Yen)
	}

	if err := ValidatePreviewFixture(PreviewFixture{Yen: 2000, HKD: -1}); err == nil {
		t.Fatal("expected negative preview HKD to be rejected")
	}
}

func staticEventArgument(kind, value string) scriptcontent.CompiledArgument {
	return scriptcontent.CompiledArgument{Type: kind, IsStatic: true, Value: &value}
}
