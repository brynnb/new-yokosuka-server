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

func TestEarlyInvestigationConnectedSettlement(t *testing.T) {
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
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.first-dojo.completed',true)", character.ID); err != nil {
		t.Fatal(err)
	}
	hour := 10.0
	facts := scriptevent.WorldFacts{GameHour: &hour}
	routes := []struct{ name, flag string }{
		{"sumiya-witness", "notebook.s1.yamagishi-witness"},
		{"yamagishi-black-car", "notebook.s1.dobuita-black-car"},
		{"nozomi-black-car", "notebook.s1.tom-witness"},
		{"tom-black-car", "notebook.s1.chinese-community"},
	}
	for _, route := range routes {
		definition, _ := Lookup(route.name)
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
		selector := scriptcontent.TriggerSelector{Kind: "talk", Area: trigger.Area, Actor: trigger.Actor}
		facts.ActorPresence = map[string]bool{trigger.Actor: false}
		absent, e := engine.Start(ctx, account.ID, character.ID, selector, facts)
		if e != nil {
			t.Fatal(e)
		}
		assertYield(t, absent, "declined", "pass_trigger")
		facts.ActorPresence[trigger.Actor] = true
		ineligible, e := engine.Start(ctx, account.ID, other.ID, selector, facts)
		if e != nil {
			t.Fatal(e)
		}
		assertYield(t, ineligible, "declined", "pass_trigger")
		if route.name == "yamagishi-black-car" {
			hour = 20
			closed, e := engine.Start(ctx, account.ID, character.ID, selector, facts)
			if e != nil {
				t.Fatal(e)
			}
			assertYield(t, closed, "declined", "pass_trigger")
			hour = 10
		}
		for _, complete := range []bool{false, true} {
			current, e := engine.Start(ctx, account.ID, character.ID, selector, facts)
			if e != nil {
				t.Fatal(e)
			}
			assertYield(t, current, "command", "look_at_actor")
			current, e = engine.Advance(ctx, account.ID, character.ID, current.RunID, scriptruntime.Continue())
			if e != nil {
				t.Fatal(e)
			}
			if current.RuntimeEvent.Type != "line" {
				t.Fatalf("missing original dialogue: %+v", current)
			}
			if !complete {
				if _, e = engine.Advance(ctx, account.ID, character.ID, current.RunID, scriptruntime.Cancel()); e != nil {
					t.Fatal(e)
				}
				saved, e := db.CharacterForAccount(ctx, account.ID, character.ID)
				if e != nil || saved.StoryFlags[route.flag] {
					t.Fatalf("cancelled witness granted clue: %v", e)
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
}
