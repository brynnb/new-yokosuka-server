package officialscript

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestNozomiAfterParlorPersonalEligibilityAndSettlement(t *testing.T) {
	url, path := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL"), os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if url == "" || path == "" {
		t.Skip("isolated PostgreSQL and Yarn compiler required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	compiler, err := scriptcontent.NewProcessCompiler(path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetScriptCompiler(compiler)
	bridge, err := scriptruntime.NewBridge(path)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := scriptevent.New(db, bridge)
	if err != nil {
		t.Fatal(err)
	}
	suffix := fmt.Sprint(time.Now().UnixNano())
	definition, _ := Lookup("nozomi-after-parlor")
	definition.Slug += "-" + suffix
	definition.Triggers[0].Area += "_TEST_" + suffix
	definition.NativeSources[0].Locator += "?test=" + suffix
	detail, err := db.ImportOfficialYarnScript(ctx, definition)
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
	character, err := db.CreateCharacter(ctx, account.ID, "Nozomi"+suffix, "ryo", "dobuita", 101.3, 0, 97.8, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CompleteOpening(ctx, account.ID, character.ID, 0); err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateCharacter(ctx, account.ID, "Other"+suffix, "ryo", "dobuita", 101.3, 0, 97.8, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	selector := scriptcontent.TriggerSelector{Kind: "enter", Area: definition.Triggers[0].Area}
	hour := 14.0
	date := scriptevent.CalendarDate{Year: 1986, Month: 12, Day: 4}
	facts := scriptevent.WorldFacts{GameHour: &hour, GameDate: &date,
		ActorBounds: map[string]map[string]bool{"AKIR": {"s1.d000.nozomi-after-parlor": true}}}
	start := func() scriptevent.Yield {
		t.Helper()
		y, e := engine.Start(ctx, account.ID, character.ID, selector, facts)
		if e != nil {
			t.Fatal(e)
		}
		return y
	}
	assertYield(t, start(), "declined", "pass_trigger")
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.charlie-tattoo-confrontation.completed',true)", character.ID); err != nil {
		t.Fatal(err)
	}
	// A flag without its atomically recorded encounter date is not a valid
	// same-day context. The optional scene must not invent that missing date.
	assertYield(t, start(), "declined", "pass_trigger")
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_progress(character_id,key,value) VALUES($1,'story.s1.charlie-parlor.day',$2)", character.ID, time.Date(1986, 12, 4, 0, 0, 0, 0, time.UTC).Unix()/86400); err != nil {
		t.Fatal(err)
	}
	date.Day = 5
	assertYield(t, start(), "declined", "pass_trigger")
	date.Day = 4
	hour = 23.5
	assertYield(t, start(), "declined", "pass_trigger")
	hour = 14
	facts.ActorBounds["AKIR"]["s1.d000.nozomi-after-parlor"] = false
	assertYield(t, start(), "declined", "pass_trigger")
	facts.ActorBounds["AKIR"]["s1.d000.nozomi-after-parlor"] = true
	y := start()
	assertYield(t, y, "command", "start_activity")
	if _, e := db.ChangePlayMode(ctx, account.ID, character.ID, store.FreeRoamMode, character.ModeRevision); !errors.Is(e, store.ErrModeBusy) {
		t.Fatalf("mode change bypassed presentation lease: %v", e)
	}
	if _, e := engine.Advance(ctx, account.ID, other.ID, y.RunID, scriptruntime.Continue()); e == nil {
		t.Fatal("another character advanced this scene")
	}
	if _, err = engine.Advance(ctx, account.ID, character.ID, y.RunID, scriptruntime.Cancel()); err != nil {
		t.Fatal(err)
	}
	saved, err := db.CharacterForAccount(ctx, account.ID, character.ID)
	if err != nil || saved.StoryFlags["notebook.s1.nozomi-worried"] || saved.StoryFlags["story.s1.nozomi-after-parlor.completed"] {
		t.Fatal("cancelled scene settled progress", err)
	}
	oldRun := y.RunID
	y = start()
	assertYield(t, y, "command", "start_activity")
	if _, e := engine.Advance(ctx, account.ID, character.ID, oldRun, scriptruntime.Continue()); e == nil {
		t.Fatal("stale acknowledgement succeeded")
	}
	y, err = engine.Advance(ctx, account.ID, character.ID, y.RunID, scriptruntime.Continue())
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, y, "complete", "")
	saved, err = db.CharacterForAccount(ctx, account.ID, character.ID)
	if err != nil || !saved.StoryFlags["notebook.s1.nozomi-worried"] || !saved.StoryFlags["story.s1.nozomi-after-parlor.completed"] || saved.Yen != character.Yen || saved.CurrentHP != character.CurrentHP {
		t.Fatalf("incorrect noninteractive settlement: %+v %v", saved, err)
	}
	assertYield(t, start(), "declined", "pass_trigger")
	untouched, err := db.CharacterForAccount(ctx, account.ID, other.ID)
	if err != nil || untouched.StoryFlags["notebook.s1.nozomi-worried"] {
		t.Fatal("Nozomi milestone leaked", err)
	}
}
