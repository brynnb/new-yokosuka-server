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
	if unchanged.Yen != character.Yen || unchanged.StoryFlags["notebook.s1.allowance"] {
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
	if err != nil || reloaded.Yen != character.Yen+500 || !reloaded.StoryFlags["notebook.s1.allowance"] {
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
