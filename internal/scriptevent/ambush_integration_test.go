package scriptevent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

// Exercise the actual generated import, compiler, event engine and SQL store.
// Gameplay outcomes are client-trusted; the server still gates the attempt,
// owns cancellation and settles story progress once after acknowledgement.
func TestParkingLotAmbushPostgresSettlement(t *testing.T) {
	url, path := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL"), os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if url == "" || path == "" {
		t.Skip("isolated PostgreSQL and Yarn compiler required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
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
	engine, err := New(db, bridge)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	engine.now = func() time.Time { return now }

	// officialscript depends on this package. Read its canonical generated data
	// here rather than importing it cyclically or duplicating the Yarn fixture.
	encoded, err := os.ReadFile("../officialscript/early_investigation.generated.json")
	if err != nil {
		t.Fatal(err)
	}
	var catalog []store.OfficialYarnImport
	if err := json.Unmarshal(encoded, &catalog); err != nil {
		t.Fatal(err)
	}
	var definition store.OfficialYarnImport
	for _, candidate := range catalog {
		if candidate.Slug == "story-s1-parking-lot-ambush" {
			definition = candidate
		}
	}
	if definition.SourceText == "" {
		t.Fatal("missing canonical ambush import")
	}
	suffix := fmt.Sprint(time.Now().UnixNano())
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
	character, err := db.CreateCharacter(ctx, account.ID, "Fight"+suffix, "ryo", "dobuita", -19.76, 0, 29.2, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CompleteOpening(ctx, account.ID, character.ID, 0); err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateCharacter(ctx, account.ID, "Other"+suffix, "ryo", "dobuita", -19.76, 0, 29.2, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	selector := scriptcontent.TriggerSelector{Kind: "enter", Area: definition.Triggers[0].Area}
	hour := 19.0
	date := CalendarDate{Year: 1986, Month: 12, Day: 3}
	facts := WorldFacts{GameHour: &hour, GameDate: &date, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.d000.arcade-ambush": true}}}
	start := func() Yield {
		t.Helper()
		y, err := engine.Start(ctx, account.ID, character.ID, selector, facts)
		if err != nil {
			t.Fatal(err)
		}
		return y
	}
	advance := func(y Yield, input scriptruntime.Input) Yield {
		t.Helper()
		next, err := engine.Advance(ctx, account.ID, character.ID, y.RunID, input)
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	assertType := func(y Yield, kind string) {
		t.Helper()
		if y.RuntimeEvent.Type != kind {
			t.Fatalf("wanted %s, got %+v", kind, y)
		}
	}
	ambushBit, err := dialoguestate.ParseValueAddress("2:110")
	if err != nil {
		t.Fatal(err)
	}
	assertSaved := func(won bool) {
		t.Helper()
		saved, err := db.CharacterForAccount(ctx, account.ID, character.ID)
		if err != nil {
			t.Fatal(err)
		}
		snapshot, err := db.DialogueState(ctx, account.ID, character.ID)
		if err != nil {
			t.Fatal(err)
		}
		bit, err := ambushBit.Read(snapshot)
		if err != nil || (bit == 1) != won {
			t.Fatalf("ambush bit 110 = %d, win settled = %t, error = %v", bit, won, err)
		}
		if saved.StoryFlags["story.s1.parking-lot-ambush.completed"] != won || saved.StoryFlags["notebook.s1.tattoo-parlor"] != won || saved.Yen != character.Yen || saved.CurrentHP != character.CurrentHP {
			t.Fatalf("wrong ambush settlement: %+v", saved)
		}
	}
	assertType(start(), "declined")
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.heartbeats-bar.completed',true),($1,'notebook.s1.charlie-evening',true)", character.ID); err != nil {
		t.Fatal(err)
	}
	// Old prototype saves explicitly establish a conservative date, not a win.
	y := start()
	assertType(y, "line")
	advance(y, scriptruntime.Cancel())
	y = start()
	assertType(y, "line")
	assertType(advance(y, scriptruntime.Continue()), "complete")
	assertSaved(false)
	assertType(start(), "declined") // Same day as the dating baseline.
	date.Day = 4
	hour = 18
	assertType(start(), "declined")
	hour = 19
	facts.ActorBounds["AKIR"]["s1.d000.arcade-ambush"] = false
	assertType(start(), "declined")
	facts.ActorBounds["AKIR"]["s1.d000.arcade-ambush"] = true

	toFight := func() Yield {
		t.Helper()
		y := start()
		for i := 0; i < 8 && y.Combat == nil; i++ {
			assertType(y, "command")
			y = advance(y, scriptruntime.Continue())
		}
		if y.Combat == nil || y.Combat.Ready {
			t.Fatal("missing unready combat boundary")
		}
		return y
	}
	y = toFight()
	if _, err = engine.Advance(ctx, account.ID, other.ID, y.RunID, scriptruntime.Continue()); err != store.ErrNotFound {
		t.Fatal("another character could advance the fight")
	}
	advance(y, scriptruntime.Cancel())
	assertSaved(false)

	// The client owns combat timing. Elapsed server time and Continue cannot
	// finish a fight; only the client's failure result offers retry/leave.
	y = toFight()
	y = advance(y, scriptruntime.Input{Type: "combatReady", CombatToken: y.Combat.Token})
	y = advance(y, scriptruntime.Continue())
	assertType(y, "combat")
	now = now.Add(5 * time.Minute)
	y = advance(y, scriptruntime.Continue())
	assertType(y, "combat")
	assertSaved(false)
	y = advance(y, scriptruntime.Input{Type: "combatResult", CombatToken: y.Combat.Token, Combat: &scriptruntime.CombatResult{Outcome: "failure"}})
	assertType(y, "options")
	assertType(advance(y, scriptruntime.Select(y.Options[1].ID)), "complete")
	assertSaved(false)

	for _, finish := range []bool{false, true} {
		y = toFight()
		token := y.Combat.Token
		y = advance(y, scriptruntime.Input{Type: "combatReady", CombatToken: token})
		y = advance(y, scriptruntime.Input{Type: "combatResult", CombatToken: y.Combat.Token, Combat: &scriptruntime.CombatResult{Outcome: "success"}})
		assertType(y, "command") // Won, start the interrogation.
		y = advance(y, scriptruntime.Continue())
		assertType(y, "options")
		assertSaved(false) // The clue conversation is not settled yet.
		if !finish {
			advance(y, scriptruntime.Cancel())
			assertSaved(false)
			continue
		}
		y = advance(y, scriptruntime.Select(y.Options[0].ID))
		for i := 0; i < 30 && y.RuntimeEvent.Type != "complete"; i++ {
			y = advance(y, scriptruntime.Continue())
		}
		assertType(y, "complete")
		assertSaved(true)
		if _, err = engine.Advance(ctx, account.ID, character.ID, y.RunID, scriptruntime.Input{Type: "combatResult", CombatToken: token, Combat: &scriptruntime.CombatResult{Outcome: "success"}}); err == nil {
			t.Fatal("late input reopened a settled fight")
		}
	}
	assertType(start(), "declined")
	untouched, err := db.CharacterForAccount(ctx, account.ID, other.ID)
	if err != nil || untouched.StoryFlags["notebook.s1.tattoo-parlor"] {
		t.Fatal("clue leaked to the other character")
	}
	var ordinal float64
	if err := db.DB().QueryRowContext(ctx, "SELECT value FROM character_story_progress WHERE character_id=$1 AND key='story.s1.parking-lot-ambush.day'", character.ID).Scan(&ordinal); err != nil || ordinal != float64(time.Date(1986, 12, 4, 0, 0, 0, 0, time.UTC).Unix()/86400) {
		t.Fatalf("incorrect saved fight date: %v %v", ordinal, err)
	}
}
