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

func TestCharlieParlorDirectionalChallengeAndSettlement(t *testing.T) {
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
	definition, _ := Lookup("charlie-tattoo-confrontation")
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
	character, err := db.CreateCharacter(ctx, account.ID, "Charlie"+suffix, "ryo", "tatq", -2.1, 0, 2, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CompleteOpening(ctx, account.ID, character.ID, 0); err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateCharacter(ctx, account.ID, "Other"+suffix, "ryo", "tatq", -2.1, 0, 2, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	selector := scriptcontent.TriggerSelector{Kind: "automatic", Area: definition.Triggers[0].Area}
	hour := 14.0
	date := scriptevent.CalendarDate{Year: 1986, Month: 12, Day: 3}
	facts := scriptevent.WorldFacts{GameHour: &hour, GameDate: &date, ActorPresence: map[string]bool{"HORS": true}}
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
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'notebook.s1.tattoo-parlor',true)", character.ID); err != nil {
		t.Fatal(err)
	}
	// Same-day exclusion is tied to the actual ambush, not a mandatory artist
	// conversation. A first arrival on a later day may go straight to Charlie.
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_progress(character_id,key,value) VALUES($1,'story.s1.parking-lot-ambush.day',$2)", character.ID, time.Date(1986, 12, 3, 0, 0, 0, 0, time.UTC).Unix()/86400); err != nil {
		t.Fatal(err)
	}
	assertYield(t, start(), "declined", "pass_trigger")
	date.Day = 4
	hour = 13
	assertYield(t, start(), "declined", "pass_trigger")
	hour = 14
	facts.ActorPresence["HORS"] = false
	assertYield(t, start(), "declined", "pass_trigger")
	facts.ActorPresence["HORS"] = true
	for _, ending := range []string{"cancel-prepare", "wrong", "cancel-after-win", "success"} {
		y := start()
		assertYield(t, y, "command", "start_activity")
		if ending == "cancel-prepare" {
			advance(y, scriptruntime.Cancel())
		} else {
			for i := 0; i < 30 && y.Challenge == nil; i++ {
				y = advance(y, scriptruntime.Continue())
			}
			if y.Challenge == nil {
				t.Fatal("missing Charlie challenge")
			}
			y = advance(y, scriptruntime.Continue())
			if y.Challenge == nil || y.Challenge.Ready {
				t.Fatal("Continue bypassed readiness")
			}
			y = advance(y, scriptruntime.Input{Type: "challengeReady", ChallengeToken: y.Challenge.Token})
			if ending == "wrong" {
				y = advance(y, scriptruntime.Input{Type: "challengeResult", ChallengeToken: y.Challenge.Token, ChallengeOutcome: "failure"})
				assertYield(t, y, "command", "play_sequence")
				y = advance(y, scriptruntime.Continue())
				if len(y.Options) != 2 {
					t.Fatal("missing retry/leave")
				}
				y = advance(y, scriptruntime.Select(y.Options[1].ID))
				assertYield(t, y, "complete", "")
			} else {
				y = advance(y, scriptruntime.Input{Type: "challengeResult", ChallengeToken: y.Challenge.Token, ChallengeOutcome: "success"})
				assertYield(t, y, "command", "play_sequence") // Release prompt staging before borrowing the film.
				y = advance(y, scriptruntime.Continue())
				assertYield(t, y, "command", "start_activity")
				pending, readErr := db.CharacterForAccount(ctx, account.ID, character.ID)
				if readErr != nil || pending.StoryFlags["notebook.s1.charlie-cartel-appointment"] {
					t.Fatal("winning the QTE must not settle an unfinished aftermath")
				}
				if ending == "cancel-after-win" {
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
		native, readErr := db.DialogueState(ctx, account.ID, character.ID)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if earned := native.State.Banks.Bank2[140/8]&(1<<(140%8)) != 0; earned != (ending == "success") {
			t.Fatalf("incorrect native 2:140 settlement: %v", earned)
		}
		if saved.StoryFlags["notebook.s1.charlie-cartel-appointment"] != (ending == "success") || saved.Yen != character.Yen || saved.CurrentHP != character.CurrentHP {
			t.Fatalf("incorrect %s settlement: %+v", ending, saved)
		}
		var count int
		if e = db.DB().QueryRowContext(ctx, "SELECT count(*) FROM character_story_progress WHERE character_id=$1 AND key='story.s1.charlie-parlor.day'", character.ID).Scan(&count); e != nil || count != map[bool]int{true: 1, false: 0}[ending == "success"] {
			t.Fatalf("partial appointment date: %v %d", e, count)
		}
	}
	assertYield(t, start(), "declined", "pass_trigger")
	untouched, err := db.CharacterForAccount(ctx, account.ID, other.ID)
	if err != nil || untouched.StoryFlags["notebook.s1.charlie-cartel-appointment"] {
		t.Fatal("appointment leaked to another character")
	}
}
