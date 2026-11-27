package scriptevent_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/officialscript"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestMasterChenPhoneChoicesAndSharedOnceOnlySettlement(t *testing.T) {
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
	selectors := map[string]scriptcontent.TriggerSelector{}
	preview, err := scriptevent.NewPreviewRunner(bridge)
	if err != nil {
		t.Fatal(err)
	}
	for _, builtin := range []string{"master-chen-phone-dobuita", "master-chen-phone-home", "amihama-directory"} {
		def, found := officialscript.Lookup(builtin)
		if !found {
			t.Fatalf("missing published telephone or directory script %q", builtin)
		}
		name := def.Slug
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
		tr := def.Triggers[0]
		selectors[name] = scriptcontent.TriggerSelector{Kind: tr.Kind, Area: tr.Area, Object: tr.Object}
		// Every orientation of both reciprocal pairs is checked deterministically
		// through real compiled Yarn. The database run below uses actual randomness.
		version := detail.Versions[0]
		variants, clue := [][]int64{{0, 0}, {0, 1}, {1, 0}, {1, 1}}, "notebook.s1.warehouse-eight-phone"
		if name == "story-s1-amihama-directory" {
			variants, clue = [][]int64{nil}, "notebook.s1.amihama"
		}
		for _, random := range variants {
			var fixture scriptevent.PreviewFixture
			if e = json.Unmarshal(def.TestFixtures[0].Fixture, &fixture); e != nil {
				t.Fatal(e)
			}
			fixture.RandomIntegers = random
			result, e := preview.Preview(ctx, scriptevent.PreviewRequest{Program: version.CompiledProgram, StartNode: "Start", Lines: version.CompilerLines, Fixture: fixture})
			if e != nil || result.Outcome != "complete" || !result.State.Flags[clue] {
				t.Fatal("password pair failed", random, e, result.Outcome)
			}
		}
	}
	account, err := db.GetOrCreateGuest(ctx, store.HashToken(suffix))
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB().Exec("DELETE FROM accounts WHERE id=$1", account.ID)
	character, err := db.CreateCharacter(ctx, account.ID, "Phone"+suffix, "ryo", "dobuita", -38, 0, 10, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CompleteOpening(ctx, account.ID, character.ID, 0); err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateCharacter(ctx, account.ID, "Other"+suffix, "ryo", "dobuita", -38, 0, 10, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	facts := scriptevent.WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.d000.master-chen-phone": true, "s1.jomo.master-chen-phone": true, "s1.d000.amihama-directory": true}}}
	start := func(name string) scriptevent.Yield {
		t.Helper()
		y, e := engine.Start(ctx, account.ID, character.ID, selectors[name], facts)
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
	choose := func(y scriptevent.Yield, index int) scriptevent.Yield {
		t.Helper()
		if y.RuntimeEvent.Type != "options" || len(y.Options) <= index {
			t.Fatal("missing choice", y)
		}
		return advance(y, scriptruntime.Select(y.Options[index].ID))
	}
	until := func(y scriptevent.Yield, kind string) scriptevent.Yield {
		t.Helper()
		for i := 0; i < 40 && y.RuntimeEvent.Type != kind; i++ {
			if y.RuntimeEvent.Type != "command" && y.RuntimeEvent.Type != "line" {
				t.Fatal("unexpected yield", y)
			}
			y = advance(y, scriptruntime.Continue())
		}
		if y.RuntimeEvent.Type != kind {
			t.Fatal("no terminal/choice", kind)
		}
		return y
	}
	passwordBit, err := dialoguestate.ParseValueAddress("2:190")
	if err != nil {
		t.Fatal(err)
	}
	checkPasswordBit := func(want int64) {
		t.Helper()
		state, err := db.DialogueState(ctx, account.ID, character.ID)
		if err != nil {
			t.Fatal(err)
		}
		got, err := passwordBit.Read(state)
		if err != nil || got != want {
			t.Fatalf("saved phone password bit = %d, want %d (%v)", got, want, err)
		}
	}
	unchanged := func() {
		t.Helper()
		checkPasswordBit(0)
		state, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || state.Character.StoryFlags["notebook.s1.warehouse-eight-phone"] {
			t.Fatal("unsuccessful call settled", e)
		}
	}
	dobuita, home := "story-s1-master-chen-phone-dobuita", "story-s1-master-chen-phone-home"
	directory := "story-s1-amihama-directory"
	if start(directory).RuntimeEvent.Type != "declined" {
		t.Fatal("directory before successful phone call")
	}
	if start(dobuita).RuntimeEvent.Type != "declined" {
		t.Fatal("call before translation")
	}
	// Only prerequisites are supplied in this isolated boundary fixture. The
	// browser continuation starts with the genuinely earned Xia checkpoint.
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.xia-letter-translation.completed',true)", character.ID); err != nil {
		t.Fatal(err)
	}
	if start(dobuita).RuntimeEvent.Type != "declined" {
		t.Fatal("call without the letter")
	}
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_inventory(character_id,item_key,quantity) VALUES($1,'chinese_letter',1)", character.ID); err != nil {
		t.Fatal(err)
	}
	facts.ActorBounds["AKIR"]["s1.d000.master-chen-phone"] = false
	if start(dobuita).RuntimeEvent.Type != "declined" {
		t.Fatal("remote telephone use")
	}
	facts.ActorBounds["AKIR"]["s1.d000.master-chen-phone"] = true
	before, err := db.CharacterState(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	cancelled := choose(start(dobuita), 0)
	cancelled = until(cancelled, "options")
	advance(cancelled, scriptruntime.Cancel())
	unchanged()
	wrong := choose(start(home), 0)
	wrong = until(wrong, "options")
	wrong = choose(wrong, 1)
	wrong = until(wrong, "options")
	unchanged()
	wrong = choose(wrong, 1)
	if wrong.RuntimeEvent.Type != "complete" {
		t.Fatal("leaving failed call did not finish")
	}
	unchanged()
	retry := choose(start(dobuita), 0)
	retry = until(retry, "options")
	retry = choose(retry, 0)
	retry = until(retry, "options")
	advance(retry, scriptruntime.Cancel())
	unchanged()
	success := choose(start(home), 0)
	success = until(success, "options")
	if _, e := engine.Advance(ctx, account.ID, character.ID, retry.RunID, scriptruntime.Continue()); e == nil {
		t.Fatal("stale phone response accepted")
	}
	success = choose(success, 0)
	success = until(success, "options")
	success = choose(success, 0)
	until(success, "complete")
	checkPasswordBit(1)
	for _, name := range []string{home, dobuita} {
		if start(name).RuntimeEvent.Type != "declined" {
			t.Fatal("duplicate call completion", name)
		}
	}
	after, err := db.CharacterState(ctx, account.ID, character.ID)
	if err != nil || !after.Character.StoryFlags["notebook.s1.warehouse-eight-phone"] || !after.Character.StoryFlags["story.s1.master-chen-phone.completed"] || after.Character.Yen != before.Character.Yen || after.Character.CurrentHP != before.Character.CurrentHP || len(after.Inventory) != 1 || after.Inventory[0].Quantity != 1 {
		t.Fatal("call settlement changed economy/possession", err)
	}
	// The lookup uses the actual saved result of the calls above, rather than
	// a fabricated warehouse lead. Its cinematic acknowledgement only authorizes
	// the noninteractive notebook outcome, not a fight or QTE success.
	facts.ActorBounds["AKIR"]["s1.d000.amihama-directory"] = false
	if start(directory).RuntimeEvent.Type != "declined" {
		t.Fatal("remote directory use")
	}
	facts.ActorBounds["AKIR"]["s1.d000.amihama-directory"] = true
	lookup := start(directory)
	if lookup.RuntimeEvent.Type != "command" || lookup.RuntimeEvent.Name != "start_activity" || *lookup.RuntimeEvent.Arguments[0].Value != "s1.d000.amihama-directory.scene" {
		t.Fatal("wrong directory presentation")
	}
	advance(lookup, scriptruntime.Cancel())
	cancelledLookup, e := db.CharacterState(ctx, account.ID, character.ID)
	if e != nil || cancelledLookup.Character.StoryFlags["notebook.s1.amihama"] {
		t.Fatal("cancelled directory settled", e)
	}
	lookupRetry := start(directory)
	if _, e := engine.Advance(ctx, account.ID, character.ID, lookup.RunID, scriptruntime.Continue()); e == nil {
		t.Fatal("stale directory acknowledgement accepted")
	}
	if advance(lookupRetry, scriptruntime.Continue()).RuntimeEvent.Type != "complete" {
		t.Fatal("directory did not complete")
	}
	if start(directory).RuntimeEvent.Type != "declined" {
		t.Fatal("directory replayed")
	}
	lookedUp, e := db.CharacterState(ctx, account.ID, character.ID)
	if e != nil || !lookedUp.Character.StoryFlags["notebook.s1.amihama"] || !lookedUp.Character.StoryFlags["story.s1.amihama-directory.completed"] || lookedUp.Character.Yen != before.Character.Yen || lookedUp.Character.CurrentHP != before.Character.CurrentHP || len(lookedUp.Inventory) != 1 || lookedUp.Inventory[0].Quantity != 1 {
		t.Fatal("directory settlement changed economy/possession", e)
	}
	untouched, err := db.CharacterState(ctx, account.ID, other.ID)
	if err != nil || untouched.Character.StoryFlags["notebook.s1.warehouse-eight-phone"] || untouched.Character.StoryFlags["notebook.s1.amihama"] {
		t.Fatal("phone clue leaked", err)
	}
}
