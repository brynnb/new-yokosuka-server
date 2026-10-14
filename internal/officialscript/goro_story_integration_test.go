package officialscript

import (
	"context"
	"fmt"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
	"os"
	"testing"
	"time"
)

func TestFirstGoroEncounterRequiresRealQTEBeforeWarehouseClue(t *testing.T) {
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
	engine, err := scriptevent.New(db, bridge)
	if err != nil {
		t.Fatal(err)
	}
	suffix := fmt.Sprint(time.Now().UnixNano())
	def, found := Lookup("goro-harbor-encounter")
	if !found {
		t.Fatal("missing Goro import")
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
	previewOfficialFixtures(t, ctx, db, bridge, detail.ID, detail.Versions[0], map[string]string{"Eligible personal investigation": "complete"})
	account, err := db.GetOrCreateGuest(ctx, store.HashToken(suffix))
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB().Exec("DELETE FROM accounts WHERE id=$1", account.ID)
	character, err := db.CreateCharacter(ctx, account.ID, "Goro"+suffix, "ryo", "mfsy", 116, 0, 125, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	character, err = db.CompleteOpening(ctx, account.ID, character.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateCharacter(ctx, account.ID, "Other"+suffix, "ryo", "mfsy", 116, 0, 125, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	selector := scriptcontent.TriggerSelector{Kind: "enter", Area: def.Triggers[0].Area}
	facts := scriptevent.WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy.goro-encounter": true}}}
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
		next, e := engine.Advance(ctx, account.ID, character.ID, y.RunID, input)
		if e != nil {
			t.Fatal(e)
		}
		return next
	}
	until := func(y scriptevent.Yield, kind string) scriptevent.Yield {
		t.Helper()
		for i := 0; i < 60 && y.RuntimeEvent.Type != kind; i++ {
			if y.RuntimeEvent.Type != "line" && y.RuntimeEvent.Type != "command" {
				t.Fatal("unexpected yield", y)
			}
			y = advance(y, scriptruntime.Continue())
		}
		if y.RuntimeEvent.Type != kind {
			t.Fatal("missing yield", kind, y)
		}
		return y
	}
	unchanged := func() {
		t.Helper()
		saved, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || saved.Character.StoryFlags["notebook.s1.goro-directions"] || saved.Character.StoryFlags["story.s1.goro-harbor.completed"] {
			t.Fatal("unfinished QTE settled clue", e, saved)
		}
	}
	assertYield(t, start(), "declined", "pass_trigger")
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.harbor-arrival.completed',true)", character.ID); err != nil {
		t.Fatal(err)
	}
	facts.ActorBounds["AKIR"]["s1.mfsy.goro-encounter"] = false
	assertYield(t, start(), "declined", "pass_trigger")
	facts.ActorBounds["AKIR"]["s1.mfsy.goro-encounter"] = true
	first := until(start(), "challenge")
	advance(first, scriptruntime.Cancel())
	unchanged()
	wrong := until(start(), "challenge")
	wrong = advance(wrong, scriptruntime.Input{Type: "challengeReady", ChallengeToken: wrong.Challenge.Token})
	wrong = advance(wrong, scriptruntime.Input{Type: "challengeInput", ChallengeToken: wrong.Challenge.Token, Button: "Right"})
	wrong = until(wrong, "options")
	assertYield(t, advance(wrong, scriptruntime.Select(wrong.Options[1].ID)), "complete", "")
	unchanged()
	partial := until(start(), "challenge")
	for _, button := range []string{"Left", "A"} {
		partial = advance(partial, scriptruntime.Input{Type: "challengeReady", ChallengeToken: partial.Challenge.Token})
		partial = advance(partial, scriptruntime.Input{Type: "challengeInput", ChallengeToken: partial.Challenge.Token, Button: button})
	}
	advance(partial, scriptruntime.Cancel())
	unchanged()
	success := until(start(), "challenge")
	if _, e := engine.Advance(ctx, account.ID, character.ID, partial.RunID, scriptruntime.Input{Type: "challengeReady", ChallengeToken: partial.Challenge.Token}); e == nil {
		t.Fatal("stale challenge response accepted")
	}
	for _, button := range []string{"Left", "A", "B"} {
		success = advance(success, scriptruntime.Input{Type: "challengeReady", ChallengeToken: success.Challenge.Token})
		if success.Challenge.Button != button {
			t.Fatal("wrong original button order", success.Challenge)
		}
		success = advance(success, scriptruntime.Input{Type: "challengeInput", ChallengeToken: success.Challenge.Token, Button: button})
	}
	// Real success yields presentation, not an immediate clue/reward. Completion
	// must still acknowledge the winning motion and the original directions.
	unchanged()
	success = until(success, "complete")
	if !success.State.Flags["notebook.s1.goro-directions"] {
		t.Fatal("successful directions not settled")
	}
	saved, err := db.CharacterState(ctx, account.ID, character.ID)
	if err != nil || saved.Character.Yen != character.Yen || saved.Character.CurrentHP != character.CurrentHP {
		t.Fatal("encounter changed economy/HP", err, saved)
	}
	assertYield(t, start(), "declined", "pass_trigger")
	isolated, err := db.CharacterState(ctx, account.ID, other.ID)
	if err != nil || isolated.Character.StoryFlags["notebook.s1.goro-directions"] {
		t.Fatal("clue leaked to another character", err, isolated)
	}
}
