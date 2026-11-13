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

// The published catalog contains both JHD0 entries. Testing them in separate
// areas misses a priority tie: the database rejects it before Yarn can inspect
// either script's mutually exclusive prerequisites or different bounds.
func TestFirstDojoDispatchWithOptionalMoveLesson(t *testing.T) {
	url, compilerPath := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL"), os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if url == "" || compilerPath == "" {
		t.Skip("isolated PostgreSQL and official Yarn compiler required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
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
	bridge, err := scriptruntime.NewBridge(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := scriptevent.New(db, bridge)
	if err != nil {
		t.Fatal(err)
	}

	suffix := fmt.Sprint(time.Now().UnixNano())
	selector := scriptcontent.TriggerSelector{Kind: "enter", Area: "JHD0_PRIORITY_TEST_" + suffix}
	slugs := map[string]string{}
	for _, name := range []string{"jhd0-first-dojo", "pit-blow"} {
		definition, found := Lookup(name)
		if !found || len(definition.Triggers) != 1 || definition.Triggers[0].Kind != "enter" || definition.Triggers[0].Area != "JHD0" {
			t.Fatalf("missing JHD0 entry %s", name)
		}
		definition.Slug += "-" + suffix
		definition.Triggers[0].Area = selector.Area
		definition.NativeSources[0].Locator += "?test=" + suffix
		detail, err := db.ImportOfficialYarnScript(ctx, definition)
		if err != nil {
			t.Fatal(name, err)
		}
		slugs[name] = definition.Slug
		t.Cleanup(func() {
			db.DB().Exec("UPDATE scripts SET current_published_version_id=NULL WHERE id=$1", detail.ID)
			db.DB().Exec("DELETE FROM scripts WHERE id=$1", detail.ID)
		})
	}

	account, err := db.GetOrCreateGuest(ctx, store.HashToken("dojo-priority-"+suffix))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.DB().Exec("DELETE FROM accounts WHERE id=$1", account.ID) })
	character, err := db.CreateCharacter(ctx, account.ID, "Dojo"+suffix, "ryo", "exterior", 4.6, .96, -18.01, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	character, err = db.CompleteOpening(ctx, account.ID, character.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.first-allowance.completed',true)", character.ID); err != nil {
		t.Fatal(err)
	}

	hour := 10.0
	facts := scriptevent.WorldFacts{GameHour: &hour, ActorBounds: map[string]map[string]bool{"AKIR": {
		"s1.jhd0.first-dojo.entrance": true,
		"s1.jhd0.pit-blow":            false,
	}}}
	var activeRun int64
	t.Cleanup(func() {
		if activeRun != 0 {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cleanupCancel()
			_, _ = engine.Advance(cleanupCtx, account.ID, character.ID, activeRun, scriptruntime.Cancel())
		}
	})
	remember := func(yield scriptevent.Yield) scriptevent.Yield {
		activeRun = yield.RunID
		if yield.RuntimeEvent.Type == "complete" || yield.RuntimeEvent.Type == "declined" || yield.RuntimeEvent.Type == "cancelled" {
			activeRun = 0
		}
		return yield
	}
	start := func() scriptevent.Yield {
		t.Helper()
		yield, err := engine.Start(ctx, account.ID, character.ID, selector, facts)
		if err != nil {
			t.Fatalf("dispatch with both official JHD0 entries: %v", err)
		}
		return remember(yield)
	}
	advance := func(yield scriptevent.Yield, input scriptruntime.Input) scriptevent.Yield {
		t.Helper()
		next, err := engine.Advance(ctx, account.ID, character.ID, yield.RunID, input)
		if err != nil {
			t.Fatal(err)
		}
		return remember(next)
	}

	// The reported entrance is outside Pit Blow's bounds. Its ineligible Yarn
	// guard must not block the required first dojo scene from being dispatched.
	yield := start()
	assertYield(t, yield, "command", "start_activity")
	if yield.ScriptSlug != slugs["jhd0-first-dojo"] {
		t.Fatalf("first entry selected %s", yield.ScriptSlug)
	}
	advance(yield, scriptruntime.Cancel())
	unchanged, err := db.CharacterForAccount(ctx, account.ID, character.ID)
	if err != nil || unchanged.StoryFlags["story.s1.first-dojo.completed"] || unchanged.StoryFlags["notebook.s1.men-in-black"] {
		t.Fatalf("cancelled first dojo settled: %v", err)
	}
	yield = start()
	assertYield(t, yield, "command", "start_activity")
	yield = advance(yield, scriptruntime.Continue())
	assertYield(t, yield, "complete", "")
	if yield.State == nil || !yield.State.Flags["story.s1.first-dojo.completed"] || !yield.State.Flags["notebook.s1.men-in-black"] {
		t.Fatal("first dojo did not save its milestone and notebook")
	}
	assertYield(t, start(), "declined", "pass_trigger")

	// With the first conversation saved, its guard passes to the lower-priority
	// lesson. Lowering the optional band must not make the lesson unreachable.
	facts.ActorBounds["AKIR"]["s1.jhd0.pit-blow"] = true
	yield = start()
	assertYield(t, yield, "line", "")
	if yield.ScriptSlug != slugs["pit-blow"] {
		t.Fatalf("completed dojo selected %s instead of its optional lesson", yield.ScriptSlug)
	}
	yield = advance(yield, scriptruntime.Continue())
	assertYield(t, yield, "options", "")
	if len(yield.Options) != 2 {
		t.Fatalf("lesson offered %d choices", len(yield.Options))
	}
	yield = advance(yield, scriptruntime.Select(yield.Options[1].ID))
	assertYield(t, yield, "complete", "")
	reloaded, err := db.CharacterForAccount(ctx, account.ID, character.ID)
	if err != nil || !reloaded.StoryFlags["story.s1.first-dojo.completed"] || !reloaded.StoryFlags["notebook.s1.men-in-black"] || reloaded.StoryFlags["story.s1.pit-blow.completed"] || reloaded.StoryFlags["story.s1.pit-blow.learned"] || reloaded.Yen != character.Yen {
		t.Fatalf("declined lesson changed the earned Story state or taught a move: %v", err)
	}
	hour = 20
	assertYield(t, start(), "declined", "pass_trigger")
}
