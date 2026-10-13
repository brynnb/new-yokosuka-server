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

func TestHeartbeatsBarRealChallengeAndSettlement(t *testing.T) {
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
	definition, _ := Lookup("heartbeats-bar")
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
	character, err := db.CreateCharacter(ctx, account.ID, "Bar"+suffix, "ryo", "dbhb", -.68, 0, -7.32, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CompleteOpening(ctx, account.ID, character.ID, 0); err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateCharacter(ctx, account.ID, "Other"+suffix, "ryo", "dbhb", -.68, 0, -7.32, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	selector := scriptcontent.TriggerSelector{Kind: "automatic", Area: definition.Triggers[0].Area}
	hour := 19.0
	date := scriptevent.CalendarDate{Year: 1986, Month: 12, Day: 3}
	facts := scriptevent.WorldFacts{GameHour: &hour, GameDate: &date, ActorPresence: map[string]bool{"HATO": true}}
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
	assertYield(t, start(), "declined", "pass_trigger")
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'notebook.s1.sailors',true),($1,'story.s1.heartbeats-alley.completed',true)", character.ID); err != nil {
		t.Fatal(err)
	}
	hour = 18
	assertYield(t, start(), "declined", "pass_trigger")
	hour = 19
	facts.ActorPresence["HATO"] = false
	assertYield(t, start(), "declined", "pass_trigger")
	facts.ActorPresence["HATO"] = true
	// Cancellation, a lost preparation, and cancelling after winning but before
	// the clue dialogue finishes must all leave the entire event retryable.
	for _, outcome := range []string{"cancel-prepare", "wrong", "cancel-after-win", "success"} {
		y := start()
		assertYield(t, y, "command", "play_sequence")
		if outcome == "cancel-prepare" {
			advance(y, scriptruntime.Cancel())
		} else {
			for i := 0; i < 20 && y.RuntimeEvent.Type != "challenge"; i++ {
				y = advance(y, scriptruntime.Continue())
			}
			if y.Challenge == nil {
				t.Fatal("missing bar challenge")
			}
			y = advance(y, scriptruntime.Input{Type: "challengeReady", ChallengeToken: y.Challenge.Token})
			if outcome == "wrong" {
				y = advance(y, scriptruntime.Input{Type: "challengeInput", ChallengeToken: y.Challenge.Token, Button: "A"})
				assertYield(t, y, "command", "play_sequence")
				y = advance(y, scriptruntime.Continue())
				if len(y.Options) != 2 {
					t.Fatal("missing retry/leave choices")
				}
				y = advance(y, scriptruntime.Select(y.Options[1].ID))
				assertYield(t, y, "complete", "")
			} else {
				for i, button := range []string{"B", "A", "B", "A"} {
					if y.Challenge == nil || y.Challenge.Index != i || y.Challenge.Button != button {
						t.Fatal("wrong prompt order")
					}
					y = advance(y, scriptruntime.Input{Type: "challengeInput", ChallengeToken: y.Challenge.Token, Button: button})
				}
				if y.RuntimeEvent.Type != "line" {
					t.Fatal("winning did not reach original clue dialogue")
				}
				if outcome == "cancel-after-win" {
					advance(y, scriptruntime.Cancel())
				} else {
					for i := 0; i < 30 && y.RuntimeEvent.Type != "complete"; i++ {
						y = advance(y, scriptruntime.Continue())
					}
					assertYield(t, y, "complete", "")
				}
			}
		}
		saved, e := db.CharacterForAccount(ctx, account.ID, character.ID)
		if e != nil {
			t.Fatal(e)
		}
		if saved.StoryFlags["notebook.s1.charlie"] != (outcome == "success") || saved.StoryFlags["story.s1.heartbeats-bar.completed"] != (outcome == "success") || saved.Yen != character.Yen {
			t.Fatalf("incorrect %s settlement: %+v", outcome, saved)
		}
	}
	assertYield(t, start(), "declined", "pass_trigger")
	untouched, err := db.CharacterForAccount(ctx, account.ID, other.ID)
	if err != nil || untouched.StoryFlags["notebook.s1.charlie"] {
		t.Fatal("clue leaked to other player")
	}
}
