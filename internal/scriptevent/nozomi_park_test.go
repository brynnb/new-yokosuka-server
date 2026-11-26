package scriptevent

import (
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

const parkFight = "s1.jd00.nozomi-park-rescue"

func TestNozomiParkApproaches(t *testing.T) {
	// Fractional raw turns are safely inside each rounding bin, including wraparound.
	for _, c := range []struct {
		route      string
		x, z       float64
		start, end int
	}{
		{"main", -18, 4, 0x0e38, 0x71c7}, {"alternate", -11, 11, 0xc71c, 0x2aaa},
	} {
		for _, turn := range []int{c.start - 1, c.start, c.end, c.end + 1, 0, 65535} {
			bounds := map[string]map[string]bool{}
			yaw := -(float64(turn) + 0.25) * 2 * math.Pi / 65536
			addStoryActorBounds(bounds, "sakuragaoka", "JD00", "AKIR", c.x, 90, c.z, yaw)
			want := turn >= c.start && turn <= c.end
			if c.start > c.end {
				want = turn >= c.start || turn <= c.end
			}
			if got := bounds["AKIR"][parkFight+"-"+c.route]; got != want {
				t.Errorf("%s turn %d = %v, want %v", c.route, turn, got, want)
			}
			addStoryActorBounds(bounds, "sibling", "JD00", "AKIR", c.x, 0, c.z, yaw)
			if bounds["AKIR"][parkFight+"-"+c.route] {
				t.Fatal("admitted a sibling world")
			}
		}
	}
}

func TestNozomiParkStory(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "nozomi-park-rescue")
	bridge, err := scriptruntime.NewBridge(compiler)
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"main", "alternate", "retry", "combat failure", "cancel opening", "cancel fight", "cancel aftermath", "without street", "past window", "early step", "already earned", "no box", "rain", "snow", "before open", "at open", "last minute", "closed"} {
		t.Run(scenario, func(t *testing.T) {
			native := dialoguestate.NewStory()
			mark := func(bit int) {
				addr, err := dialoguestate.ParseValueAddress("2:" + strconv.Itoa(bit))
				if err != nil {
					t.Fatal(err)
				}
				if err := addr.Write(&native, 1); err != nil {
					t.Fatal(err)
				}
			}
			if scenario != "without street" {
				mark(852)
			}
			if scenario == "past window" {
				mark(140)
			} else if scenario == "early step" {
				mark(90)
			}
			if scenario != "early step" {
				mark(100)
			}
			if scenario == "already earned" {
				mark(801)
			}
			state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Flags: map[string]bool{}, NativeDialogue: &native}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "park", VersionID: 42, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: state}}
			eng, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Unix(1000, 0)
			eng.now = func() time.Time { return now }
			date := CalendarDate{Year: 1986, Month: 12, Day: 4}
			hour := 12.0
			switch scenario {
			case "rain":
				date.Day = 8
			case "snow":
				date.Day = 11
			case "before open":
				hour = 8.49
			case "at open":
				hour = 8.5
			case "last minute":
				hour = 18 + 59.0/60
			case "closed":
				hour = 19
			}
			alternate := scenario == "alternate"
			bounds := map[string]map[string]bool{"AKIR": {parkFight + "-main": !alternate && scenario != "no box", parkFight + "-alternate": alternate}}
			y, err := eng.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "JD00"}, WorldFacts{GameHour: &hour, GameDate: &date, ActorBounds: bounds})
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "without street", "past window", "early step", "already earned", "no box", "rain", "before open", "closed":
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
					t.Fatalf("ineligible scene: %s", y.RuntimeEvent.Type)
				}
				return
			}
			advance := func(input scriptruntime.Input) {
				t.Helper()
				y, err = eng.Advance(ctx, 1, 2, 91, input)
				if err != nil {
					t.Fatal(err)
				}
			}
			film := func(id string) {
				t.Helper()
				if y.RuntimeEvent.Name != "start_activity" || len(y.RuntimeEvent.Arguments) == 0 || *y.RuntimeEvent.Arguments[0].Value != parkFight+"-"+id+".scene" || len(repo.completed) != 0 {
					t.Fatalf("expected %s film before settlement, got %v", id, y.RuntimeEvent)
				}
			}
			cancel := func() {
				t.Helper()
				advance(scriptruntime.Cancel())
				if y.RuntimeEvent.Type != "cancelled" || len(repo.completed) != 0 {
					t.Fatalf("cancel settled: %v", repo.completed)
				}
			}
			if alternate {
				film("alternate")
			} else {
				film("main")
			}
			if scenario == "cancel opening" {
				cancel()
				return
			}
			advance(scriptruntime.Continue())
			film("confrontation")
			advance(scriptruntime.Continue())
			fight := func(outcome string) string {
				t.Helper()
				if y.Combat == nil || y.Combat.ID != parkFight || y.Combat.Ready || len(repo.completed) != 0 {
					t.Fatal("missing fresh fight", y.RuntimeEvent)
				}
				token := y.Combat.Token
				advance(scriptruntime.Input{Type: "combatReady", CombatToken: token})
				if outcome == "failure" {
					now = now.Add(5 * time.Minute)
				}
				advance(scriptruntime.Input{Type: "combatResult", CombatToken: token, Combat: &scriptruntime.CombatResult{Outcome: outcome}})
				return token
			}
			if scenario == "cancel fight" {
				cancel()
				return
			}
			if scenario == "combat failure" {
				fight("failure")
				if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 0 {
					t.Fatal("interruption granted rescue")
				}
				return
			}
			if scenario == "retry" {
				previous := fight("defeated")
				film("confrontation")
				advance(scriptruntime.Continue())
				if y.Combat == nil || previous == y.Combat.Token {
					t.Fatal("missing fresh retry")
				}
			}
			fight("success")
			film("aftermath")
			if scenario == "cancel aftermath" {
				cancel()
				return
			}
			advance(scriptruntime.Continue())
			seen := map[string]bool{}
			for _, effect := range repo.completed {
				seen[effect.Name+" "+*effect.Arguments[0].Value] = true
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 2 || !seen["set_flag story.s1.nozomi-park-rescue.completed"] || !seen["set_native_value 2:801"] {
				t.Fatalf("unexpected terminal save: %v", repo.completed)
			}
		})
	}
}
