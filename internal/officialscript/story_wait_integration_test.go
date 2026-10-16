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

func TestStoryWaitingRealSettlementAndStaleCheckpoint(t *testing.T) {
	url, path := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL"), os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if url == "" || path == "" {
		t.Skip("isolated database and Yarn compiler required")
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
	account, err := db.GetOrCreateGuest(ctx, store.HashToken(suffix))
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB().Exec("DELETE FROM accounts WHERE id=$1", account.ID)
	character, err := db.CreateCharacter(ctx, account.ID, "Waiter"+suffix, "ryo", "interior", -17.6, 0, 4.1, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	character, err = db.CompleteOpening(ctx, account.ID, character.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateCharacter(ctx, account.ID, "Other"+suffix, "ryo", "interior", 0, 0, 0, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	hour := 8.5
	date := scriptevent.CalendarDate{Year: 1986, Month: 12, Day: 3}
	facts := scriptevent.WorldFacts{GameHour: &hour, GameDate: &date}
	for _, target := range []struct {
		id         string
		beforeHour float64
		expected   time.Time
	}{
		{"s1.wait.late-morning", 8.5, time.Date(1986, 12, 3, 10, 0, 0, 0, time.UTC)},
		{"s1.wait.lunch", 10, time.Date(1986, 12, 3, 11, 30, 0, 0, time.UTC)},
		{"s1.wait.afternoon", 10, time.Date(1986, 12, 3, 13, 0, 0, 0, time.UTC)},
		{"s1.wait.two-pm", 13, time.Date(1986, 12, 3, 14, 0, 0, 0, time.UTC)},
		{"s1.wait.evening", 14, time.Date(1986, 12, 3, 19, 0, 0, 0, time.UTC)},
		{"s1.wait.night", 19, time.Date(1986, 12, 3, 20, 0, 0, 0, time.UTC)},
		{"s1.wait.morning", 19, time.Date(1986, 12, 4, 8, 30, 0, 0, time.UTC)},
	} {
		id := target.id
		hour = target.beforeHour
		definition, _ := Lookup(id)
		definition.Slug += "-" + suffix
		definition.Triggers[0].Activity += "-" + suffix
		definition.NativeSources[0].Locator += "?test=" + suffix
		detail, err := db.ImportOfficialYarnScript(ctx, definition)
		if err != nil {
			t.Fatal(err)
		}
		defer func(id int64) {
			db.DB().Exec("UPDATE scripts SET current_published_version_id=NULL WHERE id=$1", id)
			db.DB().Exec("DELETE FROM scripts WHERE id=$1", id)
		}(detail.ID)
		selector := scriptcontent.TriggerSelector{Kind: "activity", Activity: definition.Triggers[0].Activity}
		for _, ending := range []string{"cancel", "keep-exploring", "wait"} {
			before, err := db.CharacterForAccount(ctx, account.ID, character.ID)
			if err != nil {
				t.Fatal(err)
			}
			yield, err := engine.Start(ctx, account.ID, character.ID, selector, facts)
			if err != nil {
				t.Fatal(err)
			}
			assertYield(t, yield, "options", "")
			input := scriptruntime.Cancel()
			if ending == "wait" {
				input = scriptruntime.Select(yield.Options[0].ID)
			}
			if ending == "keep-exploring" {
				input = scriptruntime.Select(yield.Options[1].ID)
			}
			yield, err = engine.Advance(ctx, account.ID, character.ID, yield.RunID, input)
			if err != nil {
				t.Fatal(err)
			}
			saved, err := db.CharacterForAccount(ctx, account.ID, character.ID)
			if err != nil {
				t.Fatal(err)
			}
			if ending != "wait" {
				if saved.StoryTimeMs != before.StoryTimeMs || yield.State != nil && yield.State.StoryTimeMs != nil {
					t.Fatal("cancelled wait changed personal time")
				}
				continue
			}
			expected := target.expected
			assertYield(t, yield, "complete", "")
			if yield.State.StoryTimeMs == nil || *yield.State.StoryTimeMs != expected.UnixMilli() || saved.StoryTimeMs != expected.UnixMilli() || saved.Yen != before.Yen || saved.WorldID != before.WorldID || saved.X != before.X || saved.Z != before.Z {
				t.Fatalf("bad waiting settlement: %+v", saved)
			}
			// An old periodic writer must not undo the committed time jump.
			if err = db.SaveLocation(ctx, character.ID, store.Location{WorldID: saved.WorldID, X: saved.X, Y: saved.Y, Z: saved.Z, Yaw: saved.Yaw, ModeRevision: saved.ModeRevision, StoryTimeMs: before.StoryTimeMs}, 0); err != nil {
				t.Fatal(err)
			}
			reloaded, err := db.CharacterForAccount(ctx, account.ID, character.ID)
			if err != nil || reloaded.StoryTimeMs != expected.UnixMilli() {
				t.Fatal("stale checkpoint rewound waiting")
			}
			if _, err = engine.Advance(ctx, account.ID, character.ID, yield.RunID, input); err == nil {
				t.Fatal("finished waiting accepted duplicate choice")
			}
		}
		if id != "s1.wait.morning" {
			// WorldFacts.GameHour includes minutes:11:00 is not an already
			// reached11:30 target. Preserve the settled clock in this fixture.
			hour = float64(target.expected.Hour()) + float64(target.expected.Minute())/60
			repeat, err := engine.Start(ctx, account.ID, character.ID, selector, facts)
			if err != nil {
				t.Fatal(err)
			}
			assertYield(t, repeat, "declined", "pass_trigger")
		}
	}
	untouched, err := db.CharacterForAccount(ctx, account.ID, other.ID)
	if err != nil || untouched.StoryTimeMs != other.StoryTimeMs {
		t.Fatal("waiting changed another character")
	}
}
