package scriptevent

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestPatrolYarnSettlesOnlyRealDoorSuccessAndCaptureRecovery(t *testing.T) {
	url, path := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL"), os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if url == "" || path == "" {
		t.Skip("isolated PostgreSQL/Yarn compiler required")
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
	engine, err := New(db, bridge)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(100000, 0)
	engine.now = func() time.Time { return now }
	suffix := fmt.Sprint(time.Now().UnixNano())
	// Read the canonical generated import directly: officialscript itself
	// depends on this engine, so importing its package would form a test cycle.
	bytes, e := os.ReadFile("../officialscript/early_investigation.generated.json")
	if e != nil {
		t.Fatal(e)
	}
	var imports []store.OfficialYarnImport
	if e = json.Unmarshal(bytes, &imports); e != nil {
		t.Fatal(e)
	}
	var def store.OfficialYarnImport
	for _, entry := range imports {
		if entry.Slug == "story-s1-old-district-stealth" {
			def = entry
			break
		}
	}
	if def.Slug == "" {
		t.Fatal("missing patrol content")
	}
	def.Slug += "-" + suffix
	def.Triggers[0].Area += "_TEST_" + suffix
	def.NativeSources[0].Locator += "?test=" + suffix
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
	character, err := db.CreateCharacter(ctx, account.ID, "Patrol"+suffix, "ryo", "mksg", 17, 0, -15, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	character, err = db.CompleteOpening(ctx, account.ID, character.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(1986, 12, 4, 19, 0, 0, 0, time.UTC).UnixMilli()
	_, err = db.DB().ExecContext(ctx, "UPDATE characters SET world_id='mksg',x=17,y=0,z=-15,story_time_ms=$2 WHERE id=$1", character.ID, stamp)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.old-district-entry.completed',true)", character.ID)
	if err != nil {
		t.Fatal(err)
	}
	hour := 19.0
	date := CalendarDate{Year: 1986, Month: 12, Day: 4}
	facts := WorldFacts{GameHour: &hour, GameDate: &date}
	selector := scriptcontent.TriggerSelector{Kind: "automatic", Area: def.Triggers[0].Area}
	start := func() Yield {
		t.Helper()
		y, e := engine.Start(ctx, account.ID, character.ID, selector, facts)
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
	drain := func(y Yield, kind string) Yield {
		t.Helper()
		for i := 0; i < 50 && y.RuntimeEvent.Type != kind; i++ {
			if y.RuntimeEvent.Type != "command" && y.RuntimeEvent.Type != "line" {
				t.Fatal("unexpected yield", y)
			}
			y = advance(y, scriptruntime.Continue())
		}
		if y.RuntimeEvent.Type != kind {
			t.Fatal("missing yield", kind, y)
		}
		return y
	}
	unchanged := func() {
		t.Helper()
		s, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || s.Character.WorldID != "mksg" || s.Character.StoryFlags["story.s1.old-district-stealth.completed"] || s.Character.StoryTimeMs != stamp {
			t.Fatal("unfinished attempt changed durable outcome", e, s)
		}
	}
	first := drain(start(), "challenge")
	advance(first, scriptruntime.Cancel())
	unchanged()
	interrupted := drain(start(), "challenge")
	interrupted = advance(interrupted, scriptruntime.Input{Type: "challengeReady", ChallengeToken: interrupted.Challenge.Token})
	now = now.Add(4 * time.Second)
	interrupted = advance(interrupted, scriptruntime.Input{Type: "challengePoll", ChallengeToken: interrupted.Challenge.Token})
	interrupted = drain(interrupted, "options")
	advance(interrupted, scriptruntime.Select(interrupted.Options[1].ID))
	unchanged()
	attempt := drain(start(), "challenge")
	attempt = advance(attempt, scriptruntime.Input{Type: "challengeReady", ChallengeToken: attempt.Challenge.Token})
	seq := int64(0)
	move := func(x, z float64, hide, sprint, use bool) {
		t.Helper()
		seq++
		now = now.Add(50 * time.Millisecond)
		attempt = advance(attempt, scriptruntime.Input{Type: "challengeMove", ChallengeToken: attempt.Challenge.Token, Navigation: &scriptruntime.NavigationIntent{Sequence: seq, MoveX: x, MoveZ: z, Hide: hide, Sprint: sprint, Use: use}})
		if attempt.RuntimeEvent.Type != "challenge" {
			t.Fatal("route failed", attempt)
		}
	}
	player := func() NavigationActorView { return attempt.Challenge.Navigation.Actors[0] }
	walk := func(x, z float64, sprint bool) {
		t.Helper()
		for n := 0; n < 1200 && math.Hypot(x-player().X, z-player().Z) > .15; n++ {
			p := player()
			dx, dz := x-p.X, z-p.Z
			length := math.Max(1, math.Hypot(dx, dz))
			move(dx/length, dz/length, false, sprint, false)
		}
		if math.Hypot(x-player().X, z-player().Z) > .2 {
			t.Fatal("route blocked", player())
		}
	}
	walk(17, -23.5, false)
	walk(26, -23.5, false)
	walk(23.1, -32.5, false)
	for n := 0; n < 600 && attempt.Challenge.Navigation.Actors[2].Z < player().Z+1; n++ {
		move(0, 0, true, false, false)
	}
	walk(26, -51.8, true)
	walk(24, -55.8, true)
	walk(22.9, -60.5, true)
	unchanged()
	seq++
	now = now.Add(50 * time.Millisecond)
	won := advance(attempt, scriptruntime.Input{Type: "challengeMove", ChallengeToken: attempt.Challenge.Token, Navigation: &scriptruntime.NavigationIntent{Sequence: seq, Use: true}})
	won = drain(won, "complete")
	if !won.State.Flags["story.s1.old-district-stealth.completed"] {
		t.Fatal("real door use did not settle")
	}
	s, err := db.CharacterState(ctx, account.ID, character.ID)
	if err != nil || s.Character.WorldID != "ms08" || s.Character.Yen != character.Yen || s.Character.CurrentHP != 100 || s.Character.StoryFlags["story.s1.master-chen.completed"] {
		t.Fatal("wrong success settlement", err, s)
	}
	// Repeating the accepted receipt cannot move/pay twice.
	if _, e := engine.Advance(ctx, account.ID, character.ID, won.RunID, scriptruntime.Continue()); e == nil {
		t.Fatal("closed run accepted another response")
	}
	winnerID := character.ID
	character, err = db.CreateCharacter(ctx, account.ID, "Caught"+suffix, "ryo", "mksg", 17, 0, -15, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	character, err = db.CompleteOpening(ctx, account.ID, character.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.DB().ExecContext(ctx, "UPDATE characters SET world_id='mksg',x=17,y=0,z=-15,story_time_ms=$2 WHERE id=$1", character.ID, stamp)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.old-district-entry.completed',true)", character.ID)
	if err != nil {
		t.Fatal(err)
	}
	caught := drain(start(), "challenge")
	caught = advance(caught, scriptruntime.Input{Type: "challengeReady", ChallengeToken: caught.Challenge.Token})
	seq = 0
	// Cross the first patrol's forward sight cone, rather than following it
	// from behind (which is legitimately safe) or injecting a failure.
	for n := 0; n < 400 && caught.RuntimeEvent.Type == "challenge"; n++ {
		p := caught.Challenge.Navigation.Actors[0]
		dx, dz := 32-p.X, -22.9-p.Z
		length := math.Max(1, math.Hypot(dx, dz))
		seq++
		now = now.Add(50 * time.Millisecond)
		caught = advance(caught, scriptruntime.Input{Type: "challengeMove", ChallengeToken: caught.Challenge.Token, Navigation: &scriptruntime.NavigationIntent{Sequence: seq, MoveX: dx / length, MoveZ: dz / length}})
	}
	if caught.RuntimeEvent.Type == "challenge" {
		t.Fatal("open approach was never detected")
	}
	caught = drain(caught, "complete")
	recovery, err := db.CharacterState(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	if recovery.Character.WorldID != "mfsy" || recovery.Character.StoryTimeMs != time.Date(1986, 12, 5, 8, 30, 0, 0, time.UTC).UnixMilli() || recovery.Character.StoryFlags["story.s1.old-district-entry.completed"] || recovery.Character.StoryFlags["story.s1.old-district-stealth.completed"] || caught.State.Progress["story.s1.old-district.caught-count"] != 1 {
		t.Fatal("capture recovery was not atomic/correct", recovery, caught.State)
	}
	winner, err := db.CharacterState(ctx, account.ID, winnerID)
	if err != nil || winner.Character.WorldID != "ms08" || !winner.Character.StoryFlags["story.s1.old-district-stealth.completed"] {
		t.Fatal("capture leaked into another character", err, winner)
	}
}
