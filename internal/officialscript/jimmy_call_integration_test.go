package officialscript

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

// This focused chapter fixture supplies the prior earned promise, not a new
// alternate progression path. The browser continuation earns it through Asia.
func TestJimmyCallUsesSavedPromiseDayAndSettlesOnce(t *testing.T) {
	url, compilerPath := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL"), os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if url == "" || compilerPath == "" {
		t.Skip("isolated PostgreSQL and Yarn compiler required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	db, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	db.SetScriptCompiler(compiler)
	bridge, err := scriptruntime.NewBridge(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := scriptevent.New(db, bridge)
	if err != nil {
		t.Fatal(err)
	}
	suffix := fmt.Sprint(time.Now().UnixNano())
	imports := map[string]scriptcontent.TriggerSelector{}
	for _, name := range []string{"jimmy-night-dream", "jimmy-morning-call"} {
		def, ok := Lookup(name)
		if !ok {
			t.Fatal("missing chapter import", name)
		}
		def.Slug += "-" + suffix
		def.Triggers[0].Area += "_TEST_" + name + suffix
		def.NativeSources[0].Locator += "?test=" + suffix
		detail, err := db.ImportOfficialYarnScript(ctx, def)
		if err != nil {
			t.Fatal(err)
		}
		defer func(id int64) {
			db.DB().Exec("UPDATE scripts SET current_published_version_id=NULL WHERE id=$1", id)
			db.DB().Exec("DELETE FROM scripts WHERE id=$1", id)
		}(detail.ID)
		imports[name] = scriptcontent.TriggerSelector{Kind: "enter", Area: def.Triggers[0].Area}
	}
	account, err := db.GetOrCreateGuest(ctx, store.HashToken(suffix))
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB().Exec("DELETE FROM accounts WHERE id=$1", account.ID)
	character, err := db.CreateCharacter(ctx, account.ID, "Jimmy"+suffix, "ryo", "interior", -17.6, 0, 4.1, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CompleteOpening(ctx, account.ID, character.ID, 0); err != nil {
		t.Fatal(err)
	}
	clock := time.Date(1986, 12, 23, 20, 0, 0, 0, time.UTC)
	if _, err = db.DB().ExecContext(ctx, "UPDATE characters SET world_id='interior',story_time_ms=$2 WHERE id=$1", character.ID, clock.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	hour := 20.0
	date := scriptevent.CalendarDate{Year: 1986, Month: 12, Day: 23}
	facts := scriptevent.WorldFacts{GameHour: &hour, GameDate: &date, ActorBounds: map[string]map[string]bool{"AKIR": {
		"s1.jomo.jimmy-night-dream": true, "s1.jomo.jimmy-morning-call": true,
	}}}
	start := func(name string) scriptevent.Yield {
		t.Helper()
		y, e := engine.Start(ctx, account.ID, character.ID, imports[name], facts)
		if e != nil {
			t.Fatal(e)
		}
		return y
	}
	advance := func(y scriptevent.Yield, input scriptruntime.Input) scriptevent.Yield {
		t.Helper()
		n, e := engine.Advance(ctx, account.ID, character.ID, y.RunID, input)
		if e != nil {
			t.Fatal(e)
		}
		return n
	}
	state := func() store.CharacterState {
		t.Helper()
		s, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil {
			t.Fatal(e)
		}
		return s
	}
	before := state()
	unchanged := func() {
		t.Helper()
		s := state()
		if s.Character.StoryTimeMs != before.Character.StoryTimeMs || s.Character.Yen != before.Character.Yen || !reflect.DeepEqual(s.Inventory, before.Inventory) || s.Character.StoryFlags["story.s1.snow-dream.completed"] || s.Character.StoryFlags["story.s1.jimmy-morning-call.completed"] {
			t.Fatal("unfinished chapter settled", s)
		}
	}
	for _, name := range []string{"jimmy-night-dream", "jimmy-morning-call"} {
		assertYield(t, start(name), "declined", "pass_trigger")
	}
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.boat-ticket-collection.completed',true)", character.ID); err != nil {
		t.Fatal(err)
	}
	// A missing appointment record never turns into an epoch-date shortcut.
	assertYield(t, start("jimmy-morning-call"), "declined", "pass_trigger")
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_progress(character_id,key,value) VALUES($1,'story.s1.jimmy-promise.day',$2)", character.ID, clock.Unix()/86400); err != nil {
		t.Fatal(err)
	}
	assertYield(t, start("jimmy-morning-call"), "declined", "pass_trigger")
	hour = 19.99
	assertYield(t, start("jimmy-night-dream"), "declined", "pass_trigger")
	hour = 20
	options := start("jimmy-night-dream")
	assertYield(t, options, "options", "")
	assertYield(t, advance(options, scriptruntime.Select(options.Options[1].ID)), "complete", "")
	unchanged()
	options = start("jimmy-night-dream")
	live := advance(options, scriptruntime.Select(options.Options[0].ID))
	assertYield(t, live, "command", "start_activity")
	advance(live, scriptruntime.Cancel())
	unchanged()
	options = start("jimmy-night-dream")
	live = advance(options, scriptruntime.Select(options.Options[0].ID))
	assertYield(t, advance(live, scriptruntime.Continue()), "complete", "")
	afterSleep := state()
	if !afterSleep.Character.StoryFlags["story.s1.snow-dream.completed"] || afterSleep.Character.StoryTimeMs != time.Date(1986, 12, 24, 8, 30, 0, 0, time.UTC).UnixMilli() || afterSleep.Character.WorldID != "interior" || afterSleep.Character.X != -17.600000381469727 || afterSleep.Character.Yen != before.Character.Yen || !reflect.DeepEqual(afterSleep.Inventory, before.Inventory) {
		t.Fatal("sleep outcome not atomic", afterSleep)
	}
	date.Day = 24
	hour = 8.5
	assertYield(t, start("jimmy-night-dream"), "declined", "pass_trigger")
	facts.ActorBounds["AKIR"]["s1.jomo.jimmy-morning-call"] = false
	assertYield(t, start("jimmy-morning-call"), "declined", "pass_trigger")
	facts.ActorBounds["AKIR"]["s1.jomo.jimmy-morning-call"] = true
	live = start("jimmy-morning-call")
	assertYield(t, live, "command", "start_activity")
	advance(live, scriptruntime.Cancel())
	if state().Character.StoryFlags["story.s1.jimmy-morning-call.completed"] {
		t.Fatal("cancelled call settled")
	}
	if _, err = engine.Advance(ctx, account.ID, character.ID, live.RunID, scriptruntime.Continue()); err == nil {
		t.Fatal("stale call acknowledgement accepted")
	}
	live = start("jimmy-morning-call")
	assertYield(t, advance(live, scriptruntime.Continue()), "complete", "")
	called := state()
	if !called.Character.StoryFlags["notebook.s1.jimmy-arcade-appointment"] || !called.Character.StoryFlags["story.s1.jimmy-morning-call.completed"] || called.Character.StoryTimeMs != afterSleep.Character.StoryTimeMs || called.Character.Yen != before.Character.Yen || !reflect.DeepEqual(called.Inventory, before.Inventory) {
		t.Fatal("call changed unrelated state or lost appointment", called)
	}
	assertYield(t, start("jimmy-morning-call"), "declined", "pass_trigger")
	// Another character can arrive days late without having watched the dream.
	// Its appointment is personal; the first character's receipt cannot satisfy it.
	other, err := db.CreateCharacter(ctx, account.ID, "Late"+suffix, "ryo", "interior", -17, 0, 2, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CompleteOpening(ctx, account.ID, other.ID, 0); err != nil {
		t.Fatal(err)
	}
	date.Day = 26
	hour = 10
	lateTime := time.Date(1986, 12, 26, 10, 0, 0, 0, time.UTC).UnixMilli()
	if _, err = db.DB().ExecContext(ctx, "UPDATE characters SET story_time_ms=$2 WHERE id=$1", other.ID, lateTime); err != nil {
		t.Fatal(err)
	}
	y, err := engine.Start(ctx, account.ID, other.ID, imports["jimmy-morning-call"], facts)
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, y, "declined", "pass_trigger")
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.boat-ticket-collection.completed',true)", other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_progress(character_id,key,value) VALUES($1,'story.s1.jimmy-promise.day',$2)", other.ID, clock.Unix()/86400); err != nil {
		t.Fatal(err)
	}
	y, err = engine.Start(ctx, account.ID, other.ID, imports["jimmy-morning-call"], facts)
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, y, "command", "start_activity")
	y, err = engine.Advance(ctx, account.ID, other.ID, y.RunID, scriptruntime.Continue())
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, y, "complete", "")
	late, err := db.CharacterState(ctx, account.ID, other.ID)
	if err != nil || !late.Character.StoryFlags["notebook.s1.jimmy-arcade-appointment"] || late.Character.StoryFlags["story.s1.snow-dream.completed"] || late.Character.StoryTimeMs != lateTime {
		t.Fatal("late call required dream or changed date", err, late)
	}
}
