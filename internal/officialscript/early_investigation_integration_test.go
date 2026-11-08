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

func TestEarlyInvestigationConnectedSettlement(t *testing.T) {
	url, path := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL"), os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if url == "" || path == "" {
		t.Skip("isolated PostgreSQL and Yarn compiler required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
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
	character, err := db.CreateCharacter(ctx, account.ID, "Witness"+suffix, "ryo", "sakuragaoka", -12, 0, 38, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CompleteOpening(ctx, account.ID, character.ID, 0); err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateCharacter(ctx, account.ID, "Other"+suffix, "ryo", "sakuragaoka", -12, 0, 38, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CompleteOpening(ctx, account.ID, other.ID, 0); err != nil {
		t.Fatal(err)
	}
	branch, err := db.CreateCharacter(ctx, account.ID, "Branch"+suffix, "ryo", "dobuita", -12, 0, 38, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CompleteOpening(ctx, account.ID, branch.ID, 0); err != nil {
		t.Fatal(err)
	}
	// This focused conversation suite supplies earlier encounter outcomes.
	// Opening/dojo and the bar challenge each have separate real-boundary tests;
	// the browser continuation earns the Charlie and ambush prerequisites first.
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.first-dojo.completed',true),($1,'notebook.s1.charlie',true),($1,'notebook.s1.tattoo-parlor',true)", character.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_progress(character_id,key,value) VALUES($1,'story.s1.parking-lot-ambush.day',$2)", character.ID, time.Date(1986, 12, 4, 0, 0, 0, 0, time.UTC).Unix()/86400); err != nil {
		t.Fatal(err)
	}
	hour := 10.0
	date := scriptevent.CalendarDate{Year: 1986, Month: 12, Day: 4}
	facts := scriptevent.WorldFacts{GameHour: &hour, GameDate: &date}
	selectors := map[string]scriptcontent.TriggerSelector{}
	completeBranch := func(name, actor string) {
		t.Helper()
		branchFacts := scriptevent.WorldFacts{GameHour: &hour, GameDate: &date, ActorPresence: map[string]bool{actor: true}}
		current, err := engine.Start(ctx, account.ID, branch.ID, selectors[name], branchFacts)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 100 && current.RuntimeEvent.Type != "complete"; i++ {
			if current.RuntimeEvent.Type != "line" && current.RuntimeEvent.Type != "command" {
				t.Fatalf("unexpected %s branch event: %+v", name, current)
			}
			current, err = engine.Advance(ctx, account.ID, branch.ID, current.RunID, scriptruntime.Continue())
			if err != nil {
				t.Fatal(err)
			}
		}
		assertYield(t, current, "complete", "")
	}
	routes := []struct {
		name, flag   string
		participants []string
		closing      float64
	}{
		{"sumiya-witness", "notebook.s1.yamagishi-witness", nil, 0},
		{"yamagishi-black-car", "notebook.s1.dobuita-black-car", nil, 19},
		{"nozomi-black-car", "notebook.s1.tom-witness", nil, 0},
		{"tom-black-car", "notebook.s1.chinese-community", nil, 0},
		{"tao-three-blades", "notebook.s1.three-blades", []string{"RNKT"}, 21},
		{"itoi-liu-referral", "notebook.s1.liu-barber", nil, 20},
		{"maeda-liu-referral", "notebook.s1.liu-barber", nil, 18},
		{"liu-barber-father", "notebook.s1.liu-senior", []string{"ONRR"}, 19},
		{"liu-senior-sailors", "notebook.s1.sailors", nil, 20.5},
		{"junko-yong-wu", "notebook.s1.yong-wu", nil, 4},
		{"yong-wu-liu-referral", "notebook.s1.liu-barber", []string{"ECHO"}, 3},
		{"saijo-sailor-bars", "notebook.s1.heartbeats", nil, 3},
		{"ono-charlie-jackets", "notebook.s1.charlie-jackets", nil, 21},
		{"tsuruoka-charlie-evening", "notebook.s1.charlie-evening", nil, 20},
		{"kurita-charlie-evening", "notebook.s1.charlie-evening", nil, 20.5},
		{"kinuyo-nagai-referral", "notebook.s1.nagai-industries", nil, 20},
		{"nagai-charlie-inquiry", "notebook.s1.nagai-younger-men", nil, 23.5},
		{"hasegawa-charlie-inquiry", "notebook.s1.toshiki-charlie", nil, 23.5},
		{"toshiki-charlie-hangouts", "notebook.s1.charlie-hangouts", nil, 23.5},
		{"saijo-tattoo-location", "notebook.s1.okayama-heights", nil, 3},
		{"kurita-okayama-location", "notebook.s1.okayama-second-floor", nil, 20.5},
		{"first-tattoo-visit", "notebook.s1.charlie-return-tomorrow", nil, 0.1},
	}
	for _, route := range routes {
		definition, _ := Lookup(route.name)
		var fixture scriptevent.PreviewFixture
		if err := json.Unmarshal(definition.TestFixtures[0].Fixture, &fixture); err != nil || fixture.GameHour == nil {
			t.Fatalf("invalid eligible-hour fixture: %v", err)
		}
		eligibleHour := *fixture.GameHour
		hour = eligibleHour
		definition.Slug += "-" + suffix
		definition.Triggers[0].Area += "_TEST_" + suffix
		definition.NativeSources[0].Locator += "?test=" + suffix
		detail, e := db.ImportOfficialYarnScript(ctx, definition)
		if e != nil {
			t.Fatal(e)
		}
		defer func(id int64) {
			db.DB().Exec("UPDATE scripts SET current_published_version_id=NULL WHERE id=$1", id)
			db.DB().Exec("DELETE FROM scripts WHERE id=$1", id)
		}(detail.ID)
		trigger := definition.Triggers[0]
		selector := scriptcontent.TriggerSelector{Kind: trigger.Kind, Area: trigger.Area, Actor: trigger.Actor}
		selectors[route.name] = selector
		primaryActor := trigger.Actor
		if primaryActor == "" {
			if len(fixture.ActorPresence) != 1 {
				t.Fatal("automatic conversation needs one explicit primary actor fixture")
			}
			for actor := range fixture.ActorPresence {
				primaryActor = actor
			}
		}
		facts.ActorPresence = map[string]bool{primaryActor: false}
		for _, actor := range route.participants {
			facts.ActorPresence[actor] = true
		}
		absent, e := engine.Start(ctx, account.ID, character.ID, selector, facts)
		if e != nil {
			t.Fatal(e)
		}
		assertYield(t, absent, "declined", "pass_trigger")
		facts.ActorPresence[primaryActor] = true
		if route.name == "first-tattoo-visit" {
			date.Day = 5
			lateVisit, e := engine.Start(ctx, account.ID, character.ID, selector, facts)
			if e != nil {
				t.Fatal(e)
			}
			assertYield(t, lateVisit, "declined", "pass_trigger")
			date.Day = 4
		}
		for _, actor := range route.participants {
			facts.ActorPresence[actor] = false
			missing, e := engine.Start(ctx, account.ID, character.ID, selector, facts)
			if e != nil {
				t.Fatal(e)
			}
			assertYield(t, missing, "declined", "pass_trigger")
			facts.ActorPresence[actor] = true
		}
		ineligible, e := engine.Start(ctx, account.ID, other.ID, selector, facts)
		if e != nil {
			t.Fatal(e)
		}
		assertYield(t, ineligible, "declined", "pass_trigger")
		if route.name == "nozomi-black-car" {
			// A second playthrough can ask Nozomi before hearing Yamagishi's
			// lead, but not before the first dojo investigation is unlocked.
			beforeDojo, e := engine.Start(ctx, account.ID, branch.ID, selector, facts)
			if e != nil {
				t.Fatal(e)
			}
			assertYield(t, beforeDojo, "declined", "pass_trigger")
			if _, e = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.first-dojo.completed',true)", branch.ID); e != nil {
				t.Fatal(e)
			}
			cancelled, e := engine.Start(ctx, account.ID, branch.ID, selector, facts)
			if e != nil {
				t.Fatal(e)
			}
			assertYield(t, cancelled, "command", "look_at_actor")
			if _, e = engine.Advance(ctx, account.ID, branch.ID, cancelled.RunID, scriptruntime.Cancel()); e != nil {
				t.Fatal(e)
			}
			unchanged, e := db.CharacterForAccount(ctx, account.ID, branch.ID)
			if e != nil || unchanged.StoryFlags["notebook.s1.tom-witness"] {
				t.Fatalf("cancelled Nozomi branch changed progress: %v", e)
			}
			completeBranch("nozomi-black-car", "HRSK")
			savedBranch, e := db.CharacterForAccount(ctx, account.ID, branch.ID)
			if e != nil || !savedBranch.StoryFlags["notebook.s1.tom-witness"] || savedBranch.StoryFlags["story.s1.yamagishi-black-car.completed"] {
				t.Fatalf("Nozomi-first clue did not settle independently: %v", e)
			}
		}
		if route.name == "tom-black-car" {
			// Tom's authored lines name Nozomi, so retain that dependency.
			// The other lead remains playable later, in the opposite order.
			completeBranch("tom-black-car", "TOM_")
			completeBranch("sumiya-witness", "SUMI")
			completeBranch("yamagishi-black-car", "YAMA")
			savedBranch, e := db.CharacterForAccount(ctx, account.ID, branch.ID)
			if e != nil || !savedBranch.StoryFlags["notebook.s1.chinese-community"] || !savedBranch.StoryFlags["notebook.s1.dobuita-black-car"] || !savedBranch.StoryFlags["notebook.s1.tom-witness"] || savedBranch.Yen != branch.Yen {
				t.Fatalf("out-of-order leads did not persist together: %v", e)
			}
		}
		if route.closing != 0 {
			hour = route.closing
			closed, e := engine.Start(ctx, account.ID, character.ID, selector, facts)
			if e != nil {
				t.Fatal(e)
			}
			assertYield(t, closed, "declined", "pass_trigger")
			hour = eligibleHour
		}
		for _, complete := range []bool{false, true} {
			before, e := db.CharacterForAccount(ctx, account.ID, character.ID)
			if e != nil {
				t.Fatal(e)
			}
			beforeNative, e := db.DialogueState(ctx, account.ID, character.ID)
			if e != nil {
				t.Fatal(e)
			}
			current, e := engine.Start(ctx, account.ID, character.ID, selector, facts)
			if e != nil {
				t.Fatal(e)
			}
			firstCommand := "look_at_actor"
			if route.name == "first-tattoo-visit" || route.name == "yong-wu-liu-referral" {
				firstCommand = "play_sequence"
			}
			assertYield(t, current, "command", firstCommand)
			for current.RuntimeEvent.Type == "command" {
				current, e = engine.Advance(ctx, account.ID, character.ID, current.RunID, scriptruntime.Continue())
				if e != nil {
					t.Fatal(e)
				}
			}
			if current.RuntimeEvent.Type != "line" {
				t.Fatalf("missing original dialogue: %+v", current)
			}
			if !complete {
				if _, e = engine.Advance(ctx, account.ID, character.ID, current.RunID, scriptruntime.Cancel()); e != nil {
					t.Fatal(e)
				}
				saved, e := db.CharacterForAccount(ctx, account.ID, character.ID)
				if e != nil || saved.StoryFlags[route.flag] != before.StoryFlags[route.flag] || saved.StoryFlags["story.s1."+route.name+".completed"] {
					t.Fatalf("cancelled %s changed progress: %v", route.name, e)
				}
				cancelledNative, e := db.DialogueState(ctx, account.ID, character.ID)
				if e != nil || !reflect.DeepEqual(beforeNative, cancelledNative) {
					t.Fatalf("cancelled %s changed native schedule state: %v", route.name, e)
				}
				continue
			}
			for i := 0; i < 100 && current.RuntimeEvent.Type != "complete"; i++ {
				if current.RuntimeEvent.Type != "line" && current.RuntimeEvent.Type != "command" {
					t.Fatalf("unexpected event: %+v", current)
				}
				current, e = engine.Advance(ctx, account.ID, character.ID, current.RunID, scriptruntime.Continue())
				if e != nil {
					t.Fatal(e)
				}
			}
			assertYield(t, current, "complete", "")
			if !current.State.Flags[route.flag] || current.State.Yen != character.Yen {
				t.Fatalf("bad witness settlement: %+v", current.State)
			}
			if route.name == "liu-barber-father" && (current.State.NativeDialogue == nil || current.State.NativeDialogue.State.Banks.Bank2[8]&2 == 0) {
				t.Fatal("Liu Senior park schedule compatibility flag did not settle with the clue")
			}
			if route.name == "first-tattoo-visit" && current.State.Progress["story.s1.first-tattoo-visit.day"] != float64(time.Date(date.Year, time.Month(date.Month), date.Day, 0, 0, 0, 0, time.UTC).Unix()/86400) {
				t.Fatal("artist's tomorrow clue did not settle with the personal visit day")
			}
		}
		repeat, e := engine.Start(ctx, account.ID, character.ID, selector, facts)
		if e != nil {
			t.Fatal(e)
		}
		assertYield(t, repeat, "declined", "pass_trigger")
	}
	saved, err := db.CharacterForAccount(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range routes {
		if !saved.StoryFlags[route.flag] {
			t.Fatalf("lost saved clue %s", route.flag)
		}
	}
	untouched, err := db.CharacterForAccount(ctx, account.ID, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range routes {
		if untouched.StoryFlags[route.flag] {
			t.Fatalf("clue leaked to another character: %s", route.flag)
		}
	}
	otherNative, err := db.DialogueState(ctx, account.ID, other.ID)
	if err != nil || otherNative.State.Banks.Bank2[8]&2 != 0 {
		t.Fatalf("Liu schedule flag leaked to another character: %v", err)
	}
}
