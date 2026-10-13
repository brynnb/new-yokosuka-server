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

func TestGaoRescueRequiresFightAndQTEBeforeAtomicClue(t *testing.T) {
	url, compilerPath := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL"), os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if url == "" || compilerPath == "" {
		t.Skip("isolated PostgreSQL and Yarn compiler required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	db, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	db.SetScriptCompiler(compiler)
	bridge, err := scriptruntime.NewBridge(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := New(db, bridge)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(10000, 0)
	engine.now = func() time.Time { return now }
	data, err := os.ReadFile("../officialscript/early_investigation.generated.json")
	if err != nil {
		t.Fatal(err)
	}
	var catalog []store.OfficialYarnImport
	if err = json.Unmarshal(data, &catalog); err != nil {
		t.Fatal(err)
	}
	suffix := fmt.Sprint(time.Now().UnixNano())
	selectors := map[string]scriptcontent.TriggerSelector{}
	for _, name := range []string{"gao-rescue", "gao-translator"} {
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
		trigger := def.Triggers[0]
		selectors[name] = scriptcontent.TriggerSelector{Kind: trigger.Kind, Area: trigger.Area, Actor: trigger.Actor}
	}
	account, err := db.GetOrCreateGuest(ctx, store.HashToken(suffix))
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB().Exec("DELETE FROM accounts WHERE id=$1", account.ID)
	character, err := db.CreateCharacter(ctx, account.ID, "Rescue"+suffix, "ryo", "sakuragaoka", -8, 0, 21, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CompleteOpening(ctx, account.ID, character.ID, 0); err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateCharacter(ctx, account.ID, "Other"+suffix, "ryo", "sakuragaoka", -8, 0, 21, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	hour := 10.0
	date := CalendarDate{Year: 1986, Month: 12, Day: 5}
	facts := WorldFacts{GameHour: &hour, GameDate: &date, ActorPresence: map[string]bool{"KKBN": true}}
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
	kind := func(y Yield, want string) {
		t.Helper()
		if y.RuntimeEvent.Type != want {
			t.Fatalf("want %s, got %+v", want, y)
		}
	}
	drain := func(y Yield) Yield {
		t.Helper()
		for i := 0; i < 60 && (y.RuntimeEvent.Type == "line" || y.RuntimeEvent.Type == "command"); i++ {
			y = advance(y, scriptruntime.Continue())
		}
		return y
	}
	assertSaved := func(want bool) {
		t.Helper()
		state, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil {
			t.Fatal(e)
		}
		if state.Character.StoryFlags["story.s1.gao-rescue.completed"] != want || state.Character.StoryFlags["notebook.s1.gao-wen"] != want || state.Character.Yen != character.Yen || state.Character.CurrentHP != character.CurrentHP {
			t.Fatal("partial rescue settlement")
		}
		if len(state.Inventory) != 1 || state.Inventory[0].Key != "chinese_letter" || state.Inventory[0].Quantity != 1 {
			t.Fatal("rescue changed letter possession", state.Inventory)
		}
	}
	kind(start("gao-rescue"), "declined")
	kind(start("gao-translator"), "declined")
	// Supply only the previous earned gate in this focused boundary test; the
	// browser continuation starts from the genuinely earned save.
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.fuku-letter-gate.completed',true)", character.ID); err != nil {
		t.Fatal(err)
	}
	kind(start("gao-rescue"), "declined") // A flag alone is not letter possession.
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_inventory(character_id,item_key,quantity) VALUES($1,'chinese_letter',1)", character.ID); err != nil {
		t.Fatal(err)
	}
	hour = 23.5
	kind(start("gao-rescue"), "declined")
	hour = 10
	y := start("gao-rescue")
	kind(y, "command")
	advance(y, scriptruntime.Cancel())
	assertSaved(false)
	y = drain(start("gao-rescue"))
	kind(y, "combat")
	y = advance(y, scriptruntime.Continue())
	if y.Combat == nil || y.Combat.Ready {
		t.Fatal("movie acknowledgement started combat")
	}
	y = advance(y, scriptruntime.Input{Type: "combatReady", CombatToken: y.Combat.Token})
	now = now.Add(4 * time.Second)
	y = advance(y, scriptruntime.Input{Type: "combatInput", CombatToken: y.Combat.Token, Combat: &scriptruntime.CombatIntent{Sequence: 1}})
	kind(y, "options")
	y = advance(y, scriptruntime.Select(y.Options[1].ID))
	kind(y, "complete")
	assertSaved(false)
	winFight := func(y Yield) Yield {
		t.Helper()
		kind(y, "combat")
		y = advance(y, scriptruntime.Input{Type: "combatReady", CombatToken: y.Combat.Token})
		for seq := int64(1); seq < 1700 && y.Combat != nil; seq++ {
			view := y.Combat
			p := view.Actors[0]
			intent := &scriptruntime.CombatIntent{Sequence: seq, Guard: true, Action: "leg"}
			closest := math.Inf(1)
			var target CombatActorView
			for _, enemy := range view.Actors[1:] {
				d := math.Hypot(p.X-enemy.X, p.Z-enemy.Z)
				if enemy.Health > 0 && d < closest {
					closest = d
					target = enemy
				}
			}
			if closest < .9 {
				intent.MoveX = (p.X - target.X) / math.Max(.01, closest)
				intent.MoveZ = (p.Z - target.Z) / math.Max(.01, closest)
			}
			now = now.Add(100 * time.Millisecond)
			y = advance(y, scriptruntime.Input{Type: "combatInput", CombatToken: view.Token, Combat: intent})
		}
		y = drain(y)
		kind(y, "challenge")
		assertSaved(false)
		return y
	}
	for _, finish := range []bool{false, true} {
		y = winFight(drain(start("gao-rescue")))
		y = advance(y, scriptruntime.Continue())
		if y.Challenge == nil || y.Challenge.Ready {
			t.Fatal("movie acknowledgement won the QTE")
		}
		y = advance(y, scriptruntime.Input{Type: "challengeReady", ChallengeToken: y.Challenge.Token})
		oldToken := y.Challenge.Token
		y = advance(y, scriptruntime.Input{Type: "challengeInput", ChallengeToken: oldToken, Button: "B"})
		y = drain(y)
		kind(y, "options")
		assertSaved(false)
		y = advance(y, scriptruntime.Select(y.Options[0].ID))
		y = drain(y)
		kind(y, "challenge")
		if y.Challenge.Token == oldToken {
			t.Fatal("retry reused challenge token")
		}
		// Stale input while a newer prompt is open is deliberately ignored,
		// not a fatal transport error. It must preserve that exact prompt.
		currentToken := y.Challenge.Token
		y = advance(y, scriptruntime.Input{Type: "challengeInput", ChallengeToken: oldToken, Button: "A"})
		if y.Challenge == nil || y.Challenge.Token != currentToken || y.Challenge.Ready || y.Challenge.Index != 0 {
			t.Fatal("stale QTE input advanced the retry")
		}
		y = advance(y, scriptruntime.Input{Type: "challengeReady", ChallengeToken: y.Challenge.Token})
		y = advance(y, scriptruntime.Input{Type: "challengeInput", ChallengeToken: y.Challenge.Token, Button: "A"})
		kind(y, "command")
		assertSaved(false)
		if finish {
			y = drain(y)
			kind(y, "complete")
		} else {
			advance(y, scriptruntime.Cancel())
		}
		assertSaved(finish)
	}
	kind(start("gao-rescue"), "declined")
	facts.ActorPresence["KKBN"] = false
	kind(start("gao-translator"), "declined")
	facts.ActorPresence["KKBN"] = true
	y = start("gao-translator")
	kind(y, "command")
	advance(y, scriptruntime.Cancel())
	y = drain(start("gao-translator"))
	kind(y, "complete")
	kind(start("gao-translator"), "declined")
	saved, e := db.CharacterForAccount(ctx, account.ID, character.ID)
	if e != nil || !saved.StoryFlags["notebook.s1.russiya-translator"] {
		t.Fatal("translator lead missing", e)
	}
	untouched, e := db.CharacterForAccount(ctx, account.ID, other.ID)
	if e != nil || untouched.StoryFlags["notebook.s1.gao-wen"] || untouched.StoryFlags["notebook.s1.russiya-translator"] {
		t.Fatal("cross-character rescue state leak", e)
	}
}
