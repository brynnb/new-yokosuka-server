package officialscript

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestFirstChenMeetingSettlesOnlyAfterAllSegments(t *testing.T) {
	url, compilerPath := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL"), os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if url == "" || compilerPath == "" {
		t.Skip("isolated PostgreSQL and Yarn compiler required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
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
	def, ok := Lookup("master-chen-first-meeting")
	if !ok {
		t.Fatal("missing Chen import")
	}
	def.Slug += "-" + suffix
	def.Triggers[0].Area += "_TEST_" + suffix
	def.NativeSources[0].Locator += "?test=" + suffix
	detail, err := db.ImportOfficialYarnScript(ctx, def)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		db.DB().Exec("UPDATE scripts SET current_published_version_id=NULL WHERE id=$1", detail.ID)
		db.DB().Exec("DELETE FROM scripts WHERE id=$1", detail.ID)
	}()
	account, err := db.GetOrCreateGuest(ctx, store.HashToken(suffix))
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB().Exec("DELETE FROM accounts WHERE id=$1", account.ID)
	character, err := db.CreateCharacter(ctx, account.ID, "Chen"+suffix, "ryo", "ms08", 19, 0, -11, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	character, err = db.CompleteOpening(ctx, account.ID, character.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(1986, 12, 4, 19, 0, 0, 0, time.UTC).UnixMilli()
	_, err = db.DB().ExecContext(ctx, "UPDATE characters SET world_id='ms08',x=19,y=0,z=-11,story_time_ms=$2 WHERE id=$1", character.ID, stamp)
	if err != nil {
		t.Fatal(err)
	}
	bounds := map[string]map[string]bool{"AKIR": {"s1.ms08.master-chen-plate": true}}
	selector := scriptcontent.TriggerSelector{Kind: "enter", Area: def.Triggers[0].Area}
	hour := 19.0
	date := scriptevent.CalendarDate{Year: 1986, Month: 12, Day: 4}
	facts := scriptevent.WorldFacts{ActorBounds: bounds, GameHour: &hour, GameDate: &date}
	start := func() scriptevent.Yield {
		t.Helper()
		y, e := engine.Start(ctx, account.ID, character.ID, selector, facts)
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
	unchanged := func() {
		t.Helper()
		s, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || s.Character.WorldID != "ms08" || s.Character.StoryTimeMs != stamp || s.Character.StoryFlags["story.s1.master-chen.completed"] || s.Character.StoryFlags["notebook.s1.master-chen"] {
			t.Fatal("unfinished scene changed durable outcome", e, s)
		}
	}
	assertYield(t, start(), "declined", "pass_trigger")
	_, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.old-district-stealth.completed',true)", character.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, start(), "declined", "pass_trigger")
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_inventory(character_id,item_key,quantity) VALUES($1,'chinese_letter',1)", character.ID); err != nil {
		t.Fatal(err)
	}
	bounds["AKIR"]["s1.ms08.master-chen-plate"] = false
	assertYield(t, start(), "declined", "pass_trigger")
	bounds["AKIR"]["s1.ms08.master-chen-plate"] = true
	choices := start()
	if choices.RuntimeEvent.Type != "options" || len(choices.Options) != 2 {
		t.Fatal("missing plate confirmation", choices)
	}
	declined := advance(choices, scriptruntime.Select(choices.Options[1].ID))
	assertYield(t, declined, "complete", "")
	unchanged()
	segments := []string{"s1.ms08.master-chen.plate", "s1.ms08.master-chen.arrival", "s1.ms08.master-chen.lan-di", "s1.ms08.master-chen.phoenix"}
	// Every acknowledged early segment remains presentation, never an earned
	// clue or overnight teleport. Cancellation stays retryable at each boundary.
	for stop := 0; stop < len(segments); stop++ {
		y := start()
		y = advance(y, scriptruntime.Select(y.Options[0].ID))
		for i := 0; i < stop; i++ {
			y = advance(y, scriptruntime.Continue())
		}
		assertYield(t, y, "command", "start_activity")
		unchanged()
		advance(y, scriptruntime.Cancel())
		unchanged()
		if _, e := engine.Advance(ctx, account.ID, character.ID, y.RunID, scriptruntime.Continue()); e == nil {
			t.Fatal("late cancelled acknowledgement accepted")
		}
	}
	y := start()
	y = advance(y, scriptruntime.Select(y.Options[0].ID))
	for _, segment := range segments {
		assertYield(t, y, "command", "start_activity")
		if len(y.RuntimeEvent.Arguments) != 1 || y.RuntimeEvent.Arguments[0].Value == nil || *y.RuntimeEvent.Arguments[0].Value != segment {
			t.Fatal("wrong scene order", y.RuntimeEvent)
		}
		unchanged()
		y = advance(y, scriptruntime.Continue())
	}
	for i := 0; i < 15 && y.RuntimeEvent.Type != "complete"; i++ {
		unchanged()
		assertYield(t, y, "command", "")
		y = advance(y, scriptruntime.Continue())
	}
	assertYield(t, y, "complete", "")
	s, err := db.CharacterState(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	destination := store.InitialLocation(store.StoryMode)
	if s.Character.WorldID != destination.WorldID || s.Character.X != destination.X || s.Character.Z != destination.Z || s.Character.StoryTimeMs != time.Date(1986, 12, 5, 8, 30, 0, 0, time.UTC).UnixMilli() || !s.Character.StoryFlags["story.s1.master-chen.completed"] || !s.Character.StoryFlags["notebook.s1.phoenix-mirror-search"] {
		t.Fatal("meeting/calendar/home did not settle together", s)
	}
	if s.Character.Yen != character.Yen || s.Character.CurrentHP != character.CurrentHP || s.Character.StoryFlags["story.s1.phoenix-mirror.completed"] {
		t.Fatal("meeting granted unrelated gameplay result", s)
	}
	if _, e := engine.Advance(ctx, account.ID, character.ID, y.RunID, scriptruntime.Continue()); e == nil {
		t.Fatal("completed scene accepted another settlement")
	}
	assertYield(t, start(), "declined", "pass_trigger")
}
