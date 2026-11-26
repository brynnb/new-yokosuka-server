package scriptevent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestDojoPracticeAndChineseLetterConnectedSettlement(t *testing.T) {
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
	engine, err := New(db, bridge)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	engine.now = func() time.Time { return now }
	bytes, err := os.ReadFile("../officialscript/early_investigation.generated.json")
	if err != nil {
		t.Fatal(err)
	}
	var catalog []store.OfficialYarnImport
	if err = json.Unmarshal(bytes, &catalog); err != nil {
		t.Fatal(err)
	}
	suffix := fmt.Sprint(time.Now().UnixNano())
	selectors := map[string]scriptcontent.TriggerSelector{}
	for _, name := range []string{"cartel-dojo", "chinese-letter", "fuku-letter-gate", "xia-letter-translation", "gui-zhang-street"} {
		var def store.OfficialYarnImport
		for _, candidate := range catalog {
			if candidate.Slug == "story-s1-"+name {
				def = candidate
			}
		}
		if def.Slug == "" {
			t.Fatal("missing authored event", name)
		}
		def.Slug += "-" + suffix
		def.Triggers[0].Area += "_TEST_" + suffix
		def.NativeSources[0].Locator += "?test=" + suffix
		detail, e := db.ImportOfficialYarnScript(ctx, def)
		if e != nil {
			t.Fatal(e)
		}
		defer func(id int64) {
			db.DB().Exec("UPDATE scripts SET current_published_version_id=NULL WHERE id=$1", id)
			db.DB().Exec("DELETE FROM scripts WHERE id=$1", id)
		}(detail.ID)
		selectors[name] = scriptcontent.TriggerSelector{Kind: def.Triggers[0].Kind, Area: def.Triggers[0].Area}
	}
	account, err := db.GetOrCreateGuest(ctx, store.HashToken(suffix))
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB().Exec("DELETE FROM accounts WHERE id=$1", account.ID)
	character, err := db.CreateCharacter(ctx, account.ID, "Letter"+suffix, "ryo", "exterior", 4.6, 1, -20, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CompleteOpening(ctx, account.ID, character.ID, 0); err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateCharacter(ctx, account.ID, "Other"+suffix, "ryo", "exterior", 4.6, 1, -20, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	hour := 8.5
	date := CalendarDate{Year: 1986, Month: 12, Day: 4}
	facts := WorldFacts{GameHour: &hour, GameDate: &date, ActorPresence: map[string]bool{"ASDA": true}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jhd0.cartel-dojo.entrance": true, "s1.jhd0.fuku-letter-gate": false}}}
	start := func(name string) Yield {
		t.Helper()
		y, e := engine.Start(ctx, account.ID, character.ID, selectors[name], facts)
		if e != nil {
			t.Fatal(e)
		}
		return y
	}
	advance := func(y Yield, input scriptruntime.Input) Yield {
		t.Helper()
		next, e := engine.Advance(ctx, account.ID, character.ID, y.RunID, input)
		if e != nil {
			t.Fatal(e)
		}
		return next
	}
	assertType := func(y Yield, kind string) {
		t.Helper()
		if y.RuntimeEvent.Type != kind {
			t.Fatalf("expected %s, got %+v", kind, y)
		}
	}
	assertType(start("chinese-letter"), "declined")
	assertType(start("fuku-letter-gate"), "declined")
	assertType(start("xia-letter-translation"), "declined")
	// Earlier Charlie progression is supplied in this focused boundary test;
	// the rendered continuation starts from the genuinely earned checkpoint.
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.charlie-tattoo-confrontation.completed',true)", character.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_progress(character_id,key,value) VALUES($1,'story.s1.charlie-parlor.day',$2)", character.ID, time.Date(1986, 12, 4, 0, 0, 0, 0, time.UTC).Unix()/86400); err != nil {
		t.Fatal(err)
	}
	assertType(start("cartel-dojo"), "declined") // Same day; optional Nozomi is not required.
	date.Day = 5
	facts.ActorBounds["AKIR"]["s1.jhd0.cartel-dojo.entrance"] = false
	assertType(start("cartel-dojo"), "declined")
	facts.ActorBounds["AKIR"]["s1.jhd0.cartel-dojo.entrance"] = true
	for _, ending := range []string{"cancel-prepare", "cancel-after-practice", "complete"} {
		y := start("cartel-dojo")
		assertType(y, "combat")
		if ending == "cancel-prepare" {
			advance(y, scriptruntime.Cancel())
		} else {
			if _, e := engine.Advance(ctx, account.ID, other.ID, y.RunID, scriptruntime.Continue()); e == nil {
				t.Fatal("cross-character practice advance")
			}
			y = advance(y, scriptruntime.Input{Type: "combatReady", CombatToken: y.Combat.Token})
			y = advance(y, scriptruntime.Input{Type: "combatResult", CombatToken: y.Combat.Token, Combat: &scriptruntime.CombatResult{Outcome: "practiced"}})
			assertType(y, "command")
			if ending == "cancel-after-practice" {
				advance(y, scriptruntime.Cancel())
			} else {
				for i := 0; i < 5 && y.RuntimeEvent.Type == "command"; i++ {
					y = advance(y, scriptruntime.Continue())
				}
				assertType(y, "complete")
			}
		}
		saved, e := db.CharacterForAccount(ctx, account.ID, character.ID)
		if e != nil {
			t.Fatal(e)
		}
		if saved.StoryFlags["story.s1.ine-letter-invitation"] != (ending == "complete") || saved.StoryFlags["story.s1.cartel-dojo.completed"] != (ending == "complete") || saved.Yen != character.Yen || saved.CurrentHP != character.CurrentHP {
			t.Fatal("partial dojo settlement", ending)
		}
	}
	assertType(start("cartel-dojo"), "declined")
	for _, complete := range []bool{false, true} {
		y := start("chinese-letter")
		assertType(y, "command")
		if complete {
			assertType(advance(y, scriptruntime.Continue()), "complete")
		} else {
			advance(y, scriptruntime.Cancel())
		}
		state, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil {
			t.Fatal(e)
		}
		quantity := 0
		for _, item := range state.Inventory {
			if item.Key == "chinese_letter" {
				quantity = item.Quantity
			}
		}
		native, readErr := db.DialogueState(ctx, account.ID, character.ID)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if earned := native.State.Banks.Bank2[150/8]&(1<<(150%8)) != 0; earned != complete {
			t.Fatalf("incorrect native 2:150 settlement: %v", earned)
		}
		if state.Character.StoryFlags["notebook.s1.chinese-letter"] != complete || quantity != map[bool]int{false: 0, true: 1}[complete] {
			t.Fatal("letter item and notebook did not settle together")
		}
	}
	assertType(start("chinese-letter"), "declined")
	// The follow-up requires both the settled milestone and actual possession,
	// not a browser-reported flag or a replay that grants a second letter.
	assertType(start("fuku-letter-gate"), "declined") // Outside the grounds gate.
	facts.ActorBounds["AKIR"]["s1.jhd0.fuku-letter-gate"] = true
	hour = 23.5
	assertType(start("fuku-letter-gate"), "declined")
	hour = 9
	if _, err = db.DB().ExecContext(ctx, "DELETE FROM character_inventory WHERE character_id=$1 AND item_key='chinese_letter'", character.ID); err != nil {
		t.Fatal(err)
	}
	assertType(start("fuku-letter-gate"), "declined")
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_inventory(character_id,item_key,quantity) VALUES($1,'chinese_letter',1)", character.ID); err != nil {
		t.Fatal(err)
	}
	gate := start("fuku-letter-gate")
	assertType(gate, "command")
	advance(gate, scriptruntime.Cancel())
	state, e := db.CharacterState(ctx, account.ID, character.ID)
	if e != nil || state.Character.StoryFlags["story.s1.fuku-letter-gate.completed"] {
		t.Fatal("cancelled gate scene settled", e)
	}
	gateRetry := start("fuku-letter-gate")
	assertType(gateRetry, "command")
	if _, err = engine.Advance(ctx, account.ID, character.ID, gate.RunID, scriptruntime.Continue()); err == nil {
		t.Fatal("stale gate-scene acknowledgement accepted")
	}
	assertType(advance(gateRetry, scriptruntime.Continue()), "complete")
	assertType(start("fuku-letter-gate"), "declined")
	state, e = db.CharacterState(ctx, account.ID, character.ID)
	if e != nil || !state.Character.StoryFlags["story.s1.fuku-letter-gate.completed"] || state.Character.Yen != character.Yen || state.Character.CurrentHP != character.CurrentHP {
		t.Fatal("gate scene did not settle independently", e)
	}
	if len(state.Inventory) != 1 || state.Inventory[0].Key != "chinese_letter" || state.Inventory[0].Quantity != 1 {
		t.Fatal("gate conversation mutated letter possession", state.Inventory)
	}
	var grants int
	if err = db.DB().QueryRowContext(ctx, "SELECT count(*) FROM economy_events WHERE character_id=$1 AND item_key='chinese_letter' AND kind='item_grant'", character.ID).Scan(&grants); err != nil {
		t.Fatal(err)
	}
	if grants != 1 {
		t.Fatal("duplicate letter grant", grants)
	}
	// This boundary fixture supplies the preceding Gao milestone; the rendered
	// continuation uses the real save earned through his fight and QTE.
	facts.ActorPresence = map[string]bool{"ASDA": true}
	assertType(start("xia-letter-translation"), "declined")
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.gao-rescue.completed',true)", character.ID); err != nil {
		t.Fatal(err)
	}
	facts.ActorPresence["ASDA"] = false
	assertType(start("xia-letter-translation"), "declined")
	facts.ActorPresence["ASDA"] = true
	hour = 21
	assertType(start("xia-letter-translation"), "declined")
	hour = 9
	if _, err = db.DB().ExecContext(ctx, "DELETE FROM character_inventory WHERE character_id=$1 AND item_key='chinese_letter'", character.ID); err != nil {
		t.Fatal(err)
	}
	assertType(start("xia-letter-translation"), "declined")
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_inventory(character_id,item_key,quantity) VALUES($1,'chinese_letter',1)", character.ID); err != nil {
		t.Fatal(err)
	}
	beforeNative, e := db.DialogueState(ctx, account.ID, character.ID)
	if e != nil {
		t.Fatal(e)
	}
	translation := start("xia-letter-translation")
	assertType(translation, "command")
	if translation.RuntimeEvent.Name != "start_activity" || *translation.RuntimeEvent.Arguments[0].Value != "s1.drsa.xia-letter-translation.scene" {
		t.Fatal("translation did not select its reviewed original presentation")
	}
	advance(translation, scriptruntime.Cancel())
	state, e = db.CharacterState(ctx, account.ID, character.ID)
	if e != nil || state.Character.StoryFlags["notebook.s1.translated-letter"] || state.Character.StoryFlags["story.s1.xia-letter-translation.completed"] {
		t.Fatal("cancelled translation settled", e)
	}
	translationRetry := start("xia-letter-translation")
	if _, err = engine.Advance(ctx, account.ID, character.ID, translation.RunID, scriptruntime.Continue()); err == nil {
		t.Fatal("stale translation acknowledgement advanced the retry")
	}
	assertType(advance(translationRetry, scriptruntime.Continue()), "complete")
	assertType(start("xia-letter-translation"), "declined")
	state, e = db.CharacterState(ctx, account.ID, character.ID)
	if e != nil || !state.Character.StoryFlags["notebook.s1.translated-letter"] || !state.Character.StoryFlags["story.s1.xia-letter-translation.completed"] || state.Character.Yen != character.Yen || state.Character.CurrentHP != character.CurrentHP || len(state.Inventory) != 1 || state.Inventory[0].Quantity != 1 {
		t.Fatal("translation did not settle its clue without changing possession/economy", e)
	}
	afterNative, e := db.DialogueState(ctx, account.ID, character.ID)
	// TOKI/MAPINFO.BIN 0x1cf6 writes the translation milestone 2:180.
	expectedNative := beforeNative.Clone()
	expectedNative.State.Banks.Bank2[180/8] |= 1 << (180 % 8)
	expectedNative.Revision++
	if e != nil || !reflect.DeepEqual(expectedNative, afterNative) {
		t.Fatal("translation did not settle exactly the original 2:180 write", e)
	}
	untouched, e := db.CharacterState(ctx, account.ID, other.ID)
	if e != nil || len(untouched.Inventory) != 0 || untouched.Character.StoryFlags["notebook.s1.chinese-letter"] || untouched.Character.StoryFlags["story.s1.fuku-letter-gate.completed"] || untouched.Character.StoryFlags["notebook.s1.translated-letter"] {
		t.Fatal("letter leaked to another character", e)
	}
	// Reuse the nonlethal combat/transaction harness for the later encounter.
	// This focused fixture supplies prior Bunkado progress; the browser test
	// continues the actually earned handguard save.
	facts.ActorBounds["AKIR"]["s1.jd00.gui-zhang-street"] = true
	assertType(start("gui-zhang-street"), "declined")
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.bunkado-handguard.completed',true)", character.ID); err != nil {
		t.Fatal(err)
	}
	assertType(start("gui-zhang-street"), "declined")
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_inventory(character_id,item_key,quantity) VALUES($1,'sword_handguard',1)", character.ID); err != nil {
		t.Fatal(err)
	}
	facts.ActorBounds["AKIR"]["s1.jd00.gui-zhang-street"] = false
	assertType(start("gui-zhang-street"), "declined")
	facts.ActorBounds["AKIR"]["s1.jd00.gui-zhang-street"] = true
	beforeGui, err := db.CharacterState(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	guiUnchanged := func() {
		t.Helper()
		n, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || n.Character.StoryFlags["story.s1.gui-zhang-street.completed"] || n.Character.StoryFlags["notebook.s1.gui-zhang-bodyguard"] || n.Character.Yen != beforeGui.Character.Yen || n.Character.CurrentHP != beforeGui.Character.CurrentHP || n.Character.WorldID != beforeGui.Character.WorldID || n.Character.StoryTimeMs != beforeGui.Character.StoryTimeMs || !reflect.DeepEqual(n.Inventory, beforeGui.Inventory) {
			t.Fatal("unfinished Gui Zhang encounter changed saved gameplay", e, n)
		}
	}
	for _, ending := range []string{"cancel-introduction", "cancel-ready", "interrupted", "cancel-after-practice", "complete"} {
		y := start("gui-zhang-street")
		assertType(y, "command")
		if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.jd00.gui-zhang.introduction" {
			t.Fatal("wrong Gui Zhang introduction", y.RuntimeEvent)
		}
		guiUnchanged()
		if ending == "cancel-introduction" {
			advance(y, scriptruntime.Cancel())
			continue
		}
		y = advance(y, scriptruntime.Continue())
		assertType(y, "combat")
		if y.Combat.ID != "s1.jd00.gui-zhang-first" {
			t.Fatal("wrong nonlethal encounter", y.Combat)
		}
		// Unrelated movie acknowledgements are ignored, returning the pending
		// combat view rather than rejecting the run or advancing its outcome.
		pendingToken := y.Combat.Token
		y = advance(y, scriptruntime.Continue())
		assertType(y, "combat")
		if y.Combat.Token != pendingToken || y.Combat.Ready {
			t.Fatal("movie acknowledgement changed combat readiness")
		}
		guiUnchanged()
		if _, e := engine.Advance(ctx, account.ID, other.ID, y.RunID, scriptruntime.Input{Type: "combatReady", CombatToken: y.Combat.Token}); e == nil {
			t.Fatal("cross-character combat readiness accepted")
		}
		y = advance(y, scriptruntime.Input{Type: "combatReady", CombatToken: y.Combat.Token})
		if ending == "cancel-ready" {
			advance(y, scriptruntime.Cancel())
			guiUnchanged()
			continue
		}
		if ending == "interrupted" {
			oldToken := y.Combat.Token
			now = now.Add(5 * time.Minute)
			y = advance(y, scriptruntime.Input{Type: "combatPoll", CombatToken: y.Combat.Token})
			assertType(y, "combat")
			guiUnchanged()
			y = advance(y, scriptruntime.Input{Type: "combatResult", CombatToken: y.Combat.Token, Combat: &scriptruntime.CombatResult{Outcome: "failure"}})
			assertType(y, "options")
			if len(y.Options) != 2 {
				t.Fatal("missing interrupted retry/leave choice", y)
			}
			y = advance(y, scriptruntime.Select(y.Options[0].ID))
			assertType(y, "combat")
			if y.Combat.Token == oldToken || y.Combat.Ready {
				t.Fatal("retry did not create a fresh pending attempt")
			}
			y = advance(y, scriptruntime.Input{Type: "combatReady", CombatToken: oldToken})
			if y.Combat == nil || y.Combat.Ready {
				t.Fatal("stale readiness started the retry")
			}
			advance(y, scriptruntime.Cancel())
			guiUnchanged()
			continue
		}
		y = advance(y, scriptruntime.Input{Type: "combatResult", CombatToken: y.Combat.Token, Combat: &scriptruntime.CombatResult{Outcome: "practiced"}})
		assertType(y, "command")
		if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.jd00.gui-zhang.bodyguard" {
			t.Fatal("missing original post-combat scene", y.RuntimeEvent)
		}
		guiUnchanged()
		if ending == "cancel-after-practice" {
			advance(y, scriptruntime.Cancel())
			guiUnchanged()
			if _, e := engine.Advance(ctx, account.ID, character.ID, y.RunID, scriptruntime.Continue()); e == nil {
				t.Fatal("late cancelled scene acknowledged")
			}
		} else {
			assertType(advance(y, scriptruntime.Continue()), "complete")
		}
	}
	assertType(start("gui-zhang-street"), "declined")
	afterGui, err := db.CharacterState(ctx, account.ID, character.ID)
	if err != nil || !afterGui.Character.StoryFlags["story.s1.gui-zhang-street.completed"] || !afterGui.Character.StoryFlags["notebook.s1.gui-zhang-bodyguard"] || afterGui.Character.Yen != beforeGui.Character.Yen || afterGui.Character.CurrentHP != beforeGui.Character.CurrentHP || afterGui.Character.WorldID != beforeGui.Character.WorldID || afterGui.Character.StoryTimeMs != beforeGui.Character.StoryTimeMs || !reflect.DeepEqual(afterGui.Inventory, beforeGui.Inventory) {
		t.Fatal("Gui Zhang milestone did not settle independently", err, afterGui)
	}
}
