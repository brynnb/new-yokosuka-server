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

// This is one connected content boundary, not a mock of the generated Yarn.
// Only its earlier Goro prerequisite is seeded; all three new outcomes must
// be earned through the actual compiler, engine and settlement transaction.
func TestWarehouseEightRefusalWindowAndOverheardClue(t *testing.T) {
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
	account, err := db.GetOrCreateGuest(ctx, store.HashToken(suffix))
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB().Exec("DELETE FROM accounts WHERE id=$1", account.ID)
	character, err := db.CreateCharacter(ctx, account.ID, "Warehouse"+suffix, "ryo", "mfsy", -6, 0, 132, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	character, err = db.CompleteOpening(ctx, account.ID, character.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	// CompleteOpening correctly puts Ryo in his bedroom. This boundary
	// fixture starts after the earlier earned harbor travel, not there.
	if err = db.SaveLocation(ctx, character.ID, store.Location{WorldID: "mfsy", X: -6, Y: 0, Z: 132, ModeRevision: character.ModeRevision}, 0); err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateCharacter(ctx, account.ID, "Other"+suffix, "ryo", "mfsy", -6, 0, 132, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.goro-harbor.completed',true)", character.ID); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		slug, bounds, flag string
		choice             bool
	}{
		{"warehouse-eight-refusal", "s1.mfsy.warehouse-eight-front", "story.s1.warehouse-eight-refusal.completed", false},
		{"warehouse-eight-window", "s1.mfsy.warehouse-eight-window", "story.s1.warehouse-eight-window.completed", true},
		{"warehouse-eight-overheard", "", "story.s1.warehouse-eight-overheard.completed", false},
	} {
		def, found := Lookup(step.slug)
		if !found {
			t.Fatal("missing authored import", step.slug)
		}
		def.Slug += "-" + suffix
		def.Triggers[0].Area += "_TEST_" + suffix
		def.NativeSources[0].Locator += "?test=" + suffix
		detail, err := db.ImportOfficialYarnScript(ctx, def)
		if err != nil {
			t.Fatal(step.slug, err)
		}
		defer func(id int64) {
			db.DB().Exec("UPDATE scripts SET current_published_version_id=NULL WHERE id=$1", id)
			db.DB().Exec("DELETE FROM scripts WHERE id=$1", id)
		}(detail.ID)
		previewOfficialFixtures(t, ctx, db, bridge, detail.ID, detail.Versions[0], map[string]string{"Eligible personal investigation": "complete"})
		selector := scriptcontent.TriggerSelector{Kind: def.Triggers[0].Kind, Area: def.Triggers[0].Area}
		// The real presence evaluator supplies every region in the area,
		// including false candidates; omitting one is deliberately an error.
		facts := scriptevent.WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {
			"s1.mfsy.warehouse-eight-front":  false,
			"s1.mfsy.warehouse-eight-window": false,
		}}}
		if step.bounds != "" {
			facts.ActorBounds["AKIR"][step.bounds] = true
		}
		start := func() scriptevent.Yield {
			t.Helper()
			y, e := engine.Start(ctx, account.ID, character.ID, selector, facts)
			if e != nil {
				t.Fatal(step.slug, e)
			}
			return y
		}
		advance := func(y scriptevent.Yield, input scriptruntime.Input) scriptevent.Yield {
			t.Helper()
			next, e := engine.Advance(ctx, account.ID, character.ID, y.RunID, input)
			if e != nil {
				t.Fatal(step.slug, e)
			}
			return next
		}
		drain := func(y scriptevent.Yield, kind string) scriptevent.Yield {
			t.Helper()
			for i := 0; i < 70 && y.RuntimeEvent.Type != kind; i++ {
				if y.RuntimeEvent.Type != "line" && y.RuntimeEvent.Type != "command" {
					t.Fatal("unexpected yield", step.slug, y)
				}
				y = advance(y, scriptruntime.Continue())
			}
			if y.RuntimeEvent.Type != kind {
				t.Fatal("missing yield", step.slug, kind, y)
			}
			return y
		}
		unchanged := func() {
			t.Helper()
			s, e := db.CharacterState(ctx, account.ID, character.ID)
			if e != nil || s.Character.StoryFlags[step.flag] {
				t.Fatal("unfinished event settled", step.slug, e, s)
			}
			if step.choice && s.Character.WorldID != "mfsy" {
				t.Fatal("unfinished window moved player", s)
			}
		}
		if step.bounds != "" {
			facts.ActorBounds["AKIR"][step.bounds] = false
			assertYield(t, start(), "declined", "pass_trigger")
			facts.ActorBounds["AKIR"][step.bounds] = true
		}
		first := start()
		advance(first, scriptruntime.Cancel())
		unchanged()
		retry := start()
		if _, e := engine.Advance(ctx, account.ID, character.ID, first.RunID, scriptruntime.Continue()); e == nil {
			t.Fatal("stale acknowledgement accepted")
		}
		if step.choice {
			options := drain(retry, "options")
			assertYield(t, advance(options, scriptruntime.Select(options.Options[1].ID)), "complete", "")
			unchanged()
			options = drain(start(), "options")
			climb := advance(options, scriptruntime.Select(options.Options[0].ID))
			advance(climb, scriptruntime.Cancel())
			unchanged()
			options = drain(start(), "options")
			retry = advance(options, scriptruntime.Select(options.Options[0].ID))
		}
		settled := drain(retry, "complete")
		if !settled.State.Flags[step.flag] {
			t.Fatal("missing completed milestone", step.slug, settled)
		}
		state, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || state.Character.Yen != character.Yen || state.Character.CurrentHP != character.CurrentHP {
			t.Fatal("unexpected economy/HP mutation", e, state)
		}
		if step.choice && (state.Character.WorldID != "ms8s" || state.Character.X != -17 || state.Character.Y != 4.275000095367432 || state.Character.Z != 152.24000549316406) {
			t.Fatal("window arrival not atomic/exact", state)
		}
		assertYield(t, start(), "declined", "pass_trigger")
	}
	state, err := db.CharacterState(ctx, account.ID, character.ID)
	if err != nil || !state.Character.StoryFlags["notebook.s1.old-warehouse-eight"] {
		t.Fatal("missing saved warehouse clue", err, state)
	}
	isolated, err := db.CharacterState(ctx, account.ID, other.ID)
	if err != nil || isolated.Character.StoryFlags["notebook.s1.old-warehouse-eight"] {
		t.Fatal("clue leaked to another character", err, isolated)
	}
}
