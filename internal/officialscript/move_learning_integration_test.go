package officialscript

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

// The real Yarn compiler, event engine and database, not string assertions about
// authored routes. Combat motion/input is exercised separately by the client.
func TestOptionalMoveLessonsAndScrollEvents(t *testing.T) {
	url, path := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL"), os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if url == "" || path == "" {
		t.Skip("isolated PostgreSQL and Yarn compiler required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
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
	for _, name := range []string{"pit-blow", "double-blow", "swallow-dive", "shadow-step", "shadow-blade", "cross-charge", "twin-blades-scroll", "shadow-reaper-scroll", "stab-armor-scroll", "stab-armor-translation", "mysterious-scroll-pickup", "poetry-translation", "bunkado-move-scrolls"} {
		t.Run(name, func(t *testing.T) {
			suffix := fmt.Sprint(time.Now().UnixNano())
			def, ok := Lookup(name)
			if !ok {
				t.Fatal("missing learning route")
			}
			var fixture scriptevent.PreviewFixture
			if err = json.Unmarshal(def.TestFixtures[0].Fixture, &fixture); err != nil {
				t.Fatal(err)
			}
			def.Slug += "-" + suffix
			def.Triggers[0].Area += "_TEST_" + suffix
			def.NativeSources[0].Locator += "?test=" + suffix
			detail, err := db.ImportOfficialYarnScript(ctx, def)
			if err != nil {
				t.Fatal(name, err)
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
			c, err := db.CreateCharacter(ctx, account.ID, "Learner"+suffix, "ryo", "interior", 0, 0, 0, 0, 100)
			if err != nil {
				t.Fatal(err)
			}
			c, err = db.CompleteOpening(ctx, account.ID, c.ID, 0)
			if err != nil {
				t.Fatal(err)
			}
			for key := range fixture.Flags {
				if _, err = db.DB().Exec("INSERT INTO character_story_flags(character_id,key,value) VALUES($1,$2,true)", c.ID, key); err != nil {
					t.Fatal(err)
				}
			}
			for key, quantity := range fixture.Inventory {
				if _, err = db.DB().Exec("INSERT INTO character_inventory(character_id,item_key,quantity) VALUES($1,$2,$3)", c.ID, key, quantity); err != nil {
					t.Fatal(err)
				}
			}
			tr := def.Triggers[0]
			selector := scriptcontent.TriggerSelector{Kind: tr.Kind, Area: tr.Area, Actor: tr.Actor, Object: tr.Object}
			facts := scriptevent.WorldFacts{GameHour: fixture.GameHour, ActorPresence: fixture.ActorPresence, ActorBounds: fixture.ActorBounds}
			start := func() scriptevent.Yield {
				t.Helper()
				y, e := engine.Start(ctx, account.ID, c.ID, selector, facts)
				if e != nil {
					t.Fatal(e)
				}
				return y
			}
			advance := func(y scriptevent.Yield, input scriptruntime.Input) scriptevent.Yield {
				t.Helper()
				next, e := engine.Advance(ctx, account.ID, c.ID, y.RunID, input)
				if e != nil {
					t.Fatal(e)
				}
				return next
			}
			drain := func(y scriptevent.Yield, kind string) scriptevent.Yield {
				t.Helper()
				for i := 0; i < 96 && y.RuntimeEvent.Type != kind; i++ {
					if y.RuntimeEvent.Type != "line" && y.RuntimeEvent.Type != "command" {
						t.Fatalf("expected %s, got %+v", kind, y)
					}
					y = advance(y, scriptruntime.Continue())
				}
				if y.RuntimeEvent.Type != kind {
					t.Fatal("missing yield", kind)
				}
				return y
			}
			if name == "bunkado-move-scrolls" {
				// Insufficient funds and cancel-after-selection charge nothing.
				if _, err = db.DB().Exec("UPDATE characters SET yen=0 WHERE id=$1", c.ID); err != nil {
					t.Fatal(err)
				}
				options := drain(start(), "options")
				drain(advance(options, scriptruntime.Select(options.Options[0].ID)), "complete")
				state, _ := db.CharacterState(ctx, account.ID, c.ID)
				if len(state.Inventory) != 0 || state.Character.Yen != 0 {
					t.Fatal("unfunded purchase")
				}
				if _, err = db.DB().Exec("UPDATE characters SET yen=10000 WHERE id=$1", c.ID); err != nil {
					t.Fatal(err)
				}
				options = drain(start(), "options")
				receipt := advance(options, scriptruntime.Select(options.Options[0].ID))
				advance(receipt, scriptruntime.Cancel())
				state, _ = db.CharacterState(ctx, account.ID, c.ID)
				if len(state.Inventory) != 0 || state.Character.Yen != 10000 {
					t.Fatal("cancelled purchase charged")
				}
				options = drain(start(), "options")
				drain(advance(options, scriptruntime.Select(options.Options[0].ID)), "complete")
				state, _ = db.CharacterState(ctx, account.ID, c.ID)
				if len(state.Inventory) != 1 || state.Character.Yen != 9500 || state.Character.StoryFlags["story.s1.rising-flash.learned"] {
					t.Fatal("purchase learned move or wrong price", state)
				}
				if err = db.ReadMoveScroll(ctx, account.ID, c.ID, c.ModeRevision, "scroll_rising_flash"); err != nil {
					t.Fatal(err)
				}
				options = drain(start(), "options")
				// An already-owned row is disabled/omitted by Yarn, not purchasable.
				for _, option := range options.Options {
					if option.Line.Text != nil && *option.Line.Text == "Rising Flash — 500 yen" && option.IsAvailable {
						t.Fatal("duplicate purchase offered")
					}
				}
				if err = db.ReadMoveScroll(ctx, account.ID, c.ID, c.ModeRevision, "scroll_rising_flash"); !errors.Is(err, store.ErrScriptEventActive) {
					t.Fatalf("read during event: %v", err)
				}
				advance(options, scriptruntime.Cancel())
				return
			}
			// A declined offer is still eligible next time; a failed lesson too.
			options := drain(start(), "options")
			before, _ := db.CharacterState(ctx, account.ID, c.ID)
			drain(advance(options, scriptruntime.Select(options.Options[1].ID)), "complete")
			options = drain(start(), "options")
			advance(options, scriptruntime.Cancel())
			// The original possession bit alone must admit an imported save.
			// Accepting the reading materializes its still-owned Story item.
			if name == "poetry-translation" || name == "stab-armor-translation" {
				bit := 548
				if name == "stab-armor-translation" {
					bit = 969
				}
				if _, err := db.DB().Exec("DELETE FROM character_inventory WHERE character_id=$1", c.ID); err != nil {
					t.Fatal(err)
				}
				assertYield(t, start(), "declined", "pass_trigger")
				snapshot, err := db.DialogueState(ctx, account.ID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				snapshot.State.Banks.Bank2[bit/8] |= 1 << (bit % 8)
				if _, err := db.SaveDialogueState(ctx, account.ID, c.ID, snapshot); err != nil {
					t.Fatal(err)
				}
			}
			options = drain(start(), "options")
			next := advance(options, scriptruntime.Select(options.Options[0].ID))
			lesson := next.RuntimeEvent.Type == "challenge"
			if lesson {
				next = advance(next, scriptruntime.Input{Type: "challengeReady", ChallengeToken: next.Challenge.Token})
				next = advance(next, scriptruntime.Input{Type: "challengeResult", ChallengeToken: next.Challenge.Token, ChallengeOutcome: "failure"})
				options = drain(next, "options")
				drain(advance(options, scriptruntime.Select(options.Options[1].ID)), "complete")
				options = drain(start(), "options")
				next = advance(options, scriptruntime.Select(options.Options[0].ID))
				next = advance(next, scriptruntime.Input{Type: "challengeReady", ChallengeToken: next.Challenge.Token})
				next = advance(next, scriptruntime.Input{Type: "challengeResult", ChallengeToken: next.Challenge.Token, ChallengeOutcome: "success"})
			}
			saved, _ := db.CharacterState(ctx, account.ID, c.ID)
			if saved.Character.ScriptStateRevision != before.Character.ScriptStateRevision {
				t.Fatal("unacknowledged lesson/pickup settled")
			}
			done := drain(next, "complete")
			if !done.State.Flags["story.s1."+name+".completed"] {
				t.Fatal("missing completion flag")
			}
			switch name {
			case "mysterious-scroll-pickup", "poetry-translation", "stab-armor-scroll", "stab-armor-translation":
				native, err := db.DialogueState(ctx, account.ID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				receipts := map[string][]int{
					"mysterious-scroll-pickup": {548, 903}, "poetry-translation": {547},
					"stab-armor-scroll": {969}, "stab-armor-translation": {549},
				}
				for _, bit := range receipts[name] {
					if native.State.Banks.Bank2[bit/8]&(1<<(bit%8)) == 0 {
						t.Fatalf("%s lost native receipt 2:%d", name, bit)
					}
				}
				state, err := db.CharacterState(ctx, account.ID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				item := "mysterious_scroll"
				if name == "stab-armor-scroll" || name == "stab-armor-translation" {
					item = "scroll_stab_armor"
				}
				found := false
				for _, row := range state.Inventory {
					if row.Key == item && row.Quantity == 1 {
						found = true
					}
				}
				if !found || state.Character.StoryFlags["story.s1.stab-armor.learned"] {
					t.Fatalf("%s lost the scroll or prematurely taught a move", name)
				}
				if (name == "poetry-translation" || name == "stab-armor-translation") && state.Character.WorldID != "mfsy" {
					t.Fatalf("%s failed to return to the old-district gate: %s", name, state.Character.WorldID)
				}
			}
			if lesson && !done.State.Flags["story.s1."+name+".learned"] {
				t.Fatal("lesson did not teach move")
			}
			if _, e := engine.Advance(ctx, account.ID, c.ID, done.RunID, scriptruntime.Continue()); e == nil {
				t.Fatal("stale acknowledgement accepted")
			}
			assertYield(t, start(), "declined", "pass_trigger")
		})
	}
}
