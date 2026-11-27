package officialscript

import (
	"context"
	"fmt"
	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
	"os"
	"testing"
	"time"
)

func TestHarborBusSettlesDestinationAndMilestoneTogether(t *testing.T) {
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
	def, found := Lookup("harbor-bus")
	if !found {
		t.Fatal("missing bus import")
	}
	def.Slug += "-" + suffix
	def.NativeSources[0].Locator += "?test=" + suffix
	def.Triggers[0].Object += "_TEST_" + suffix
	detail, err := db.ImportOfficialYarnScript(ctx, def)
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
	character, err := db.CreateCharacter(ctx, account.ID, "Bus"+suffix, "ryo", "dobuita", -50, 0, 6, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	character, err = db.CompleteOpening(ctx, account.ID, character.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	selector := scriptcontent.TriggerSelector{Kind: "use", Area: "D000", Object: def.Triggers[0].Object}
	facts := scriptevent.WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.d000.harbor-bus": true}}}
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
	unchanged := func() {
		t.Helper()
		assertHarborStoryBit(t, db, ctx, account.ID, character.ID, "2:210", 0)
		state, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || state.Character.WorldID != character.WorldID || state.Character.StoryFlags["story.s1.harbor-arrival.completed"] || state.Character.StoryFlags["story.s1.harbor-arrival-film.pending"] {
			t.Fatal("uncommitted departure saved", e, state)
		}
	}
	assertYield(t, start(), "declined", "pass_trigger")
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.amihama-directory.completed',true)", character.ID); err != nil {
		t.Fatal(err)
	}
	facts.ActorBounds["AKIR"]["s1.d000.harbor-bus"] = false
	assertYield(t, start(), "declined", "pass_trigger")
	facts.ActorBounds["AKIR"]["s1.d000.harbor-bus"] = true
	options := start()
	assertYield(t, options, "options", "")
	assertYield(t, advance(options, scriptruntime.Select(options.Options[1].ID)), "complete", "")
	unchanged()
	options = start()
	boarding := advance(options, scriptruntime.Select(options.Options[0].ID))
	assertYield(t, boarding, "command", "start_activity")
	advance(boarding, scriptruntime.Cancel())
	unchanged()
	options = start()
	retry := advance(options, scriptruntime.Select(options.Options[0].ID))
	if _, e := engine.Advance(ctx, account.ID, character.ID, boarding.RunID, scriptruntime.Continue()); e == nil {
		t.Fatal("stale boarding acknowledgement accepted")
	}
	done := advance(retry, scriptruntime.Continue())
	assertYield(t, done, "complete", "")
	if done.State.Destination == nil || done.State.Destination.WorldID != "mfsy" || !done.State.Flags["story.s1.harbor-arrival.completed"] || !done.State.Flags["story.s1.harbor-arrival-film.pending"] {
		t.Fatal("missing atomic arrival", done.State)
	}
	assertHarborStoryBit(t, db, ctx, account.ID, character.ID, "2:210", 1)
	saved, err := db.CharacterState(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Character.WorldID != "mfsy" || saved.Character.X != 130.5 || saved.Character.Yen != character.Yen || saved.Character.CurrentHP != character.CurrentHP || !saved.Character.StoryFlags["story.s1.harbor-arrival.completed"] || !saved.Character.StoryFlags["story.s1.harbor-arrival-film.pending"] {
		t.Fatal("bad saved arrival", saved)
	}
	// A source-room position writer captured before settlement must not rewind it.
	stale := int64(0)
	if err = db.SaveLocation(ctx, character.ID, store.Location{WorldID: "dobuita", ModeRevision: 0, ScriptStateRevision: &stale}, 0); err != nil {
		t.Fatal(err)
	}
	saved, err = db.CharacterState(ctx, account.ID, character.ID)
	if err != nil || saved.Character.WorldID != "mfsy" {
		t.Fatal("stale location flush rewound arrival", err, saved)
	}
	assertYield(t, start(), "declined", "pass_trigger")
	if _, err = db.ChangePlayMode(ctx, account.ID, character.ID, store.FreeRoamMode, 0); err != nil {
		t.Fatal(err)
	}
	assertYield(t, start(), "declined", "pass_trigger")
	restored, err := db.ChangePlayMode(ctx, account.ID, character.ID, store.StoryMode, 1)
	if err != nil || restored.WorldID != "mfsy" {
		t.Fatal("mode switch lost saved arrival", err, restored)
	}
	// ChangePlayMode returns the swapped character row; the ordinary full-state
	// reader hydrates notebook/Story flags from the restored context.
	saved, err = db.CharacterState(ctx, account.ID, character.ID)
	if err != nil || !saved.Character.StoryFlags["story.s1.harbor-arrival.completed"] {
		t.Fatal("mode switch lost arrival milestone", err, saved)
	}
}

func assertHarborStoryBit(t *testing.T, db *store.Store, ctx context.Context, accountID, characterID int64, address string, want int64) {
	t.Helper()
	snapshot, err := db.DialogueState(ctx, accountID, characterID)
	if err != nil {
		t.Fatal(err)
	}
	flag, err := dialoguestate.ParseValueAddress(address)
	if err != nil {
		t.Fatal(err)
	}
	got, err := flag.Read(snapshot)
	if err != nil || got != want {
		t.Fatalf("saved native %s = %d, want %d (%v)", address, got, want, err)
	}
}
