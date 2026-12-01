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

func TestFirstAllowanceRealYarnAndPostgresSettlement(t *testing.T) {
	url, compilerPath := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL"), os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if url == "" || compilerPath == "" {
		t.Skip("isolated PostgreSQL and official Yarn compiler required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	db.SetScriptCompiler(compiler)
	definition, _ := Lookup("jomo-first-allowance")
	suffix := fmt.Sprint(time.Now().UnixNano())
	definition.Slug += "-" + suffix
	definition.Triggers[0].Area = "JOMO_TEST_" + suffix
	definition.NativeSources[0].Locator += "?test=" + suffix
	detail, err := db.ImportOfficialYarnScript(ctx, definition)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.DB().Exec("UPDATE scripts SET current_published_version_id=NULL WHERE id=$1", detail.ID)
		db.DB().Exec("DELETE FROM scripts WHERE id=$1", detail.ID)
	})
	account, err := db.GetOrCreateGuest(ctx, store.HashToken(suffix))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.DB().Exec("DELETE FROM accounts WHERE id=$1", account.ID) })
	character, err := db.CreateCharacter(ctx, account.ID, "Allowance"+suffix, "ryo", "interior", -16.75, 0, 1, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	bridge, err := scriptruntime.NewBridge(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := scriptevent.New(db, bridge)
	if err != nil {
		t.Fatal(err)
	}
	date := scriptevent.CalendarDate{Year: 1986, Month: 12, Day: 3}
	dojo, _ := Lookup("jhd0-first-dojo")
	dojo.Slug += "-" + suffix
	dojo.Triggers[0].Area = "JHD0_TEST_" + suffix
	dojo.NativeSources[0].Locator += "?test=" + suffix
	dojoDetail, err := db.ImportOfficialYarnScript(ctx, dojo)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.DB().Exec("UPDATE scripts SET current_published_version_id=NULL WHERE id=$1", dojoDetail.ID)
		db.DB().Exec("DELETE FROM scripts WHERE id=$1", dojoDetail.ID)
	})
	dojoSelector := scriptcontent.TriggerSelector{Kind: "enter", Area: dojo.Triggers[0].Area}
	dojoFacts := scriptevent.WorldFacts{GameDate: &date, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jhd0.first-dojo.entrance": true}}}
	dojoYield, err := engine.Start(ctx, account.ID, character.ID, dojoSelector, dojoFacts)
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, dojoYield, "declined", "pass_trigger")
	facts := scriptevent.WorldFacts{GameDate: &date, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jomo.first-allowance.hall": true}}}
	selector := scriptcontent.TriggerSelector{Kind: "enter", Area: definition.Triggers[0].Area}
	yield, err := engine.Start(ctx, account.ID, character.ID, selector, facts)
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, yield, "declined", "pass_trigger")
	if _, err := db.CompleteOpening(ctx, account.ID, character.ID, 0); err != nil {
		t.Fatal(err)
	}
	facts.ActorBounds["AKIR"]["s1.jomo.first-allowance.hall"] = false
	yield, err = engine.Start(ctx, account.ID, character.ID, selector, facts)
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, yield, "declined", "pass_trigger")
	facts.ActorBounds["AKIR"]["s1.jomo.first-allowance.hall"] = true
	yield, err = engine.Start(ctx, account.ID, character.ID, selector, facts)
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, yield, "command", "start_activity")
	if _, err = engine.Advance(ctx, account.ID, character.ID, yield.RunID, scriptruntime.Cancel()); err != nil {
		t.Fatal(err)
	}
	unchanged, _ := db.CharacterForAccount(ctx, account.ID, character.ID)
	if unchanged.Yen != character.Yen || unchanged.StoryFlags["notebook.s1.allowance"] || unchanged.AllowanceLastPaidDay != 0 {
		t.Fatal("cancelled scene paid or unlocked notebook")
	}
	yield, err = engine.Start(ctx, account.ID, character.ID, selector, facts)
	if err != nil {
		t.Fatal(err)
	}
	run := yield.RunID
	yield, err = engine.Advance(ctx, account.ID, character.ID, run, scriptruntime.Continue())
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, yield, "complete", "")
	if yield.State == nil || yield.State.Yen != character.Yen+500 || !yield.State.Flags["notebook.s1.allowance"] ||
		!yield.State.Flags["story.s1.first-allowance.completed"] || yield.State.NativeDialogue == nil || yield.State.NativeDialogue.State.Banks.Bank2[104]&1 == 0 {
		t.Fatalf("bad settlement: %+v", yield.State)
	}
	if day := yield.State.Progress["story.s1.allowance.last-paid-day"]; day != float64(time.Date(1986, 12, 3, 0, 0, 0, 0, time.UTC).Unix()/86400) {
		t.Fatalf("paid day=%v", day)
	}
	if _, err = engine.Advance(ctx, account.ID, character.ID, run, scriptruntime.Continue()); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("duplicate completion=%v", err)
	}
	yield, err = engine.Start(ctx, account.ID, character.ID, selector, facts)
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, yield, "declined", "pass_trigger")
	reloaded, err := db.CharacterForAccount(ctx, account.ID, character.ID)
	if err != nil || reloaded.Yen != character.Yen+500 || !reloaded.StoryFlags["notebook.s1.allowance"] ||
		reloaded.AllowanceLastPaidDay != float64(time.Date(1986, 12, 3, 0, 0, 0, 0, time.UTC).Unix()/86400) {
		t.Fatalf("reload=%+v %v", reloaded, err)
	}
	dojoYield, err = engine.Start(ctx, account.ID, character.ID, dojoSelector, dojoFacts)
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, dojoYield, "command", "start_activity")
	if _, err = engine.Advance(ctx, account.ID, character.ID, dojoYield.RunID, scriptruntime.Cancel()); err != nil {
		t.Fatal(err)
	}
	unchanged, err = db.CharacterForAccount(ctx, account.ID, character.ID)
	if err != nil || unchanged.StoryFlags["notebook.s1.men-in-black"] {
		t.Fatalf("cancelled dojo settled: %v", err)
	}
	dojoYield, err = engine.Start(ctx, account.ID, character.ID, dojoSelector, dojoFacts)
	if err != nil {
		t.Fatal(err)
	}
	dojoYield, err = engine.Advance(ctx, account.ID, character.ID, dojoYield.RunID, scriptruntime.Continue())
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, dojoYield, "complete", "")
	if !dojoYield.State.Flags["story.s1.first-dojo.completed"] || !dojoYield.State.Flags["notebook.s1.men-in-black"] || dojoYield.State.Yen != character.Yen+500 {
		t.Fatalf("dojo settlement: %+v", dojoYield.State)
	}
	dojoYield, err = engine.Start(ctx, account.ID, character.ID, dojoSelector, dojoFacts)
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, dojoYield, "declined", "pass_trigger")
	kitten, _ := Lookup("ju00-first-kitten")
	kitten.Slug += "-" + suffix
	kitten.Triggers[0].Area = "JU00_TEST_" + suffix
	kitten.NativeSources[0].Locator += "?test=" + suffix
	kittenDetail, err := db.ImportOfficialYarnScript(ctx, kitten)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.DB().Exec("UPDATE scripts SET current_published_version_id=NULL WHERE id=$1", kittenDetail.ID)
		db.DB().Exec("DELETE FROM scripts WHERE id=$1", kittenDetail.ID)
	})
	kittenSelector := scriptcontent.TriggerSelector{Kind: "enter", Area: kitten.Triggers[0].Area}
	kittenFacts := scriptevent.WorldFacts{GameDate: &date, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.ju00.first-kitten.shrine": true}}}
	// Both branches run through the real compiler, choice protocol and activity
	// receipt. Cancel the tofu attempt; retry fish and verify only earned clues.
	for _, choice := range []int{1, 0} {
		current, e := engine.Start(ctx, account.ID, character.ID, kittenSelector, kittenFacts)
		if e != nil {
			t.Fatal(e)
		}
		assertYield(t, current, "command", "start_activity")
		current, e = engine.Advance(ctx, account.ID, character.ID, current.RunID, scriptruntime.Continue())
		if e != nil {
			t.Fatal(e)
		}
		assertYield(t, current, "command", "play_sequence")
		current, e = engine.Advance(ctx, account.ID, character.ID, current.RunID, scriptruntime.Continue())
		if e != nil || current.RuntimeEvent.Type != "options" || len(current.Options) != 2 {
			t.Fatalf("food choices: %+v %v", current, e)
		}
		current, e = engine.Advance(ctx, account.ID, character.ID, current.RunID, scriptruntime.Select(current.Options[choice].ID))
		if e != nil {
			t.Fatal(e)
		}
		assertYield(t, current, "command", "play_sequence")
		current, e = engine.Advance(ctx, account.ID, character.ID, current.RunID, scriptruntime.Continue())
		if e != nil {
			t.Fatal(e)
		}
		assertYield(t, current, "command", "start_activity")
		if choice == 1 {
			_, e = engine.Advance(ctx, account.ID, character.ID, current.RunID, scriptruntime.Cancel())
			if e != nil {
				t.Fatal(e)
			}
			state, e := db.CharacterForAccount(ctx, account.ID, character.ID)
			if e != nil || state.StoryFlags["notebook.s1.black-car"] || state.StoryFlags["notebook.s1.yamagishi-witness"] {
				t.Fatalf("cancelled kitten settled: %v", e)
			}
			var recorded int
			if e = db.DB().QueryRowContext(ctx, `SELECT count(*) FROM character_story_progress WHERE character_id=$1 AND key='story.s1.first-kitten.day'`, character.ID).Scan(&recorded); e != nil || recorded != 0 {
				t.Fatalf("cancelled kitten recorded a day: %d %v", recorded, e)
			}
			continue
		}
		current, e = engine.Advance(ctx, account.ID, character.ID, current.RunID, scriptruntime.Continue())
		if e != nil {
			t.Fatal(e)
		}
		assertYield(t, current, "complete", "")
		if !current.State.Flags["story.s1.first-kitten.completed"] || !current.State.Flags["notebook.s1.black-car"] || !current.State.Flags["notebook.s1.yamagishi-witness"] || current.State.Progress["story.s1.first-kitten.day"] != float64(time.Date(1986, 12, 3, 0, 0, 0, 0, time.UTC).Unix()/86400) || current.State.Yen != character.Yen+500 {
			t.Fatalf("kitten settlement: %+v", current.State)
		}
	}
	current, err := engine.Start(ctx, account.ID, character.ID, kittenSelector, kittenFacts)
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, current, "declined", "pass_trigger")
	// A separate saved character demonstrates that the tofu branch does not
	// inherit the first character's witness clue. Seed only its prior milestone.
	other, err := db.CreateCharacter(ctx, account.ID, "Tofu"+suffix, "ryo", "yamanose", 36, 2.6, 42, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CompleteOpening(ctx, account.ID, other.ID, 0); err != nil {
		t.Fatal(err)
	}
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags (character_id,key,value) VALUES ($1,'story.s1.first-dojo.completed',true)", other.ID); err != nil {
		t.Fatal(err)
	}
	current, err = engine.Start(ctx, account.ID, other.ID, kittenSelector, kittenFacts)
	if err != nil {
		t.Fatal(err)
	}
	current, err = engine.Advance(ctx, account.ID, other.ID, current.RunID, scriptruntime.Continue())
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, current, "command", "play_sequence")
	current, err = engine.Advance(ctx, account.ID, other.ID, current.RunID, scriptruntime.Continue())
	if err != nil || len(current.Options) != 2 {
		t.Fatalf("tofu choices: %+v %v", current, err)
	}
	current, err = engine.Advance(ctx, account.ID, other.ID, current.RunID, scriptruntime.Select(current.Options[1].ID))
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, current, "command", "play_sequence")
	current, err = engine.Advance(ctx, account.ID, other.ID, current.RunID, scriptruntime.Continue())
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, current, "command", "start_activity")
	current, err = engine.Advance(ctx, account.ID, other.ID, current.RunID, scriptruntime.Continue())
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, current, "complete", "")
	if !current.State.Flags["notebook.s1.black-car"] || current.State.Flags["notebook.s1.yamagishi-witness"] || current.State.Yen != other.Yen {
		t.Fatalf("tofu earned wrong clue/reward: %+v", current.State)
	}
	if _, err = db.ChangePlayMode(ctx, account.ID, character.ID, store.FreeRoamMode, 0); err != nil {
		t.Fatal(err)
	}
	yield, err = engine.Start(ctx, account.ID, character.ID, selector, facts)
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, yield, "declined", "pass_trigger")
	dojoYield, err = engine.Start(ctx, account.ID, character.ID, dojoSelector, dojoFacts)
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, dojoYield, "declined", "pass_trigger")
}
