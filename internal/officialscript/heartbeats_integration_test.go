package officialscript

import (
	"context"
	"encoding/json"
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

// Compile and execute the real Yarn branches. This checks scene/input ordering
// and staged effects, not rendered motion or durable database settlement.
func TestHeartbeatsAlleySeparatesMotionFromChallengeOutcome(t *testing.T) {
	path := os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if path == "" {
		t.Skip("Yarn compiler required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	compiler, err := scriptcontent.NewProcessCompiler(path)
	if err != nil {
		t.Fatal(err)
	}
	definition := heartbeatsAlley()
	compiled, err := compiler.Compile(ctx, "heartbeats-alley.yarn", definition.SourceText)
	if err != nil || !compiled.Valid {
		t.Fatal(err, compiled.Diagnostics)
	}
	bridge, err := scriptruntime.NewBridge(path)
	if err != nil {
		t.Fatal(err)
	}
	runner, err := scriptevent.NewPreviewRunner(bridge)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		name, first, second string
		won                 bool
		scenes              []string
	}{
		{"first miss", "failure", "success", false, []string{"prompt.start", "failure.start", "failure.finish"}},
		{"second miss", "success", "failure", false, []string{"prompt.start", "success.start", "second-setup.start", "second-prompt.start", "second-failure.start", "second-failure.finish"}},
		{"both correct", "success", "success", true, []string{"prompt.start", "success.start", "second-setup.start", "second-prompt.start", "second-success.start", "second-success.finish"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			var fixture scriptevent.PreviewFixture
			if err := json.Unmarshal(definition.TestFixtures[0].Fixture, &fixture); err != nil {
				t.Fatal(err)
			}
			fixture.ActivityResults = map[string]string{"s1.heartbeats.alley.defend": row.first, "s1.heartbeats.alley.finish": row.second}
			fixture.OptionSelections = []int{1} // Leave after a failed attempt.
			result, err := runner.Preview(ctx, scriptevent.PreviewRequest{Program: compiled.Program, StartNode: "Start", Lines: compiled.Lines, Fixture: fixture})
			if err != nil {
				t.Fatal(err)
			}
			if result.Outcome != "complete" || result.State.Flags["story.s1.heartbeats-alley.completed"] != row.won {
				t.Fatalf("wrong outcome: %+v", result)
			}
			var scenes []string
			for _, step := range result.Steps {
				if step.Event.Name == "play_sequence" {
					scenes = append(scenes, *step.Event.Arguments[0].Value)
				}
			}
			want := make([]string, len(row.scenes))
			for i, suffix := range row.scenes {
				want[i] = "s1.heartbeats.alley.defense." + suffix
			}
			if !reflect.DeepEqual(scenes, want) {
				t.Fatalf("scene lifecycle %v; want %v", scenes, want)
			}
		})
	}
}

func TestHeartbeatsBarRealChallengeAndSettlement(t *testing.T) {
	for _, tc := range []struct {
		name               string
		sailors, completed bool
	}{
		{"native-sailors", true, false},
		{"named-only", false, false},
		{"already-completed-native-bar", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testHeartbeatsBarSettlement(t, tc.sailors, tc.completed)
		})
	}
}

func testHeartbeatsBarSettlement(t *testing.T, nativeSailors, nativeBar bool) {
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
	native, err := db.DialogueState(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	for bit, set := range map[int]bool{70: nativeSailors, 90: false, 100: nativeBar} {
		mask := byte(1 << uint(bit%8))
		native.State.Banks.Bank2[bit/8] &^= mask
		if set {
			native.State.Banks.Bank2[bit/8] |= mask
		}
	}
	if _, err := db.SaveDialogueState(ctx, account.ID, character.ID, native); err != nil {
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
				y = advance(y, scriptruntime.Input{Type: "challengeResult", ChallengeToken: y.Challenge.Token, ChallengeOutcome: "failure"})
				assertYield(t, y, "command", "play_sequence")
				y = advance(y, scriptruntime.Continue())
				if len(y.Options) != 2 {
					t.Fatal("missing retry/leave choices")
				}
				y = advance(y, scriptruntime.Select(y.Options[1].ID))
				assertYield(t, y, "complete", "")
			} else {
				y = advance(y, scriptruntime.Input{Type: "challengeResult", ChallengeToken: y.Challenge.Token, ChallengeOutcome: "success"})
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
		snapshot, err := db.DialogueState(ctx, account.ID, character.ID)
		if err != nil {
			t.Fatal(err)
		}
		nativeFinish := outcome == "success" && nativeSailors && !nativeBar
		for bit, want := range map[int]bool{70: nativeSailors, 90: nativeFinish, 100: nativeBar || nativeFinish} {
			got := snapshot.State.Banks.Bank2[bit/8]&(1<<uint(bit%8)) != 0
			if got != want {
				t.Fatalf("%s: native bit %d = %v, want %v", outcome, bit, got, want)
			}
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
