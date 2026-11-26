package scriptevent

import (
	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
	"testing"
)

func TestEnokiStreetStory(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "enoki-street")
	bridge, err := scriptruntime.NewBridge(compiler)
	if err != nil {
		t.Fatal(err)
	}
	const id = "s1.d000.enoki-street"
	for _, c := range []struct {
		name   string
		bit    int
		hour   float64
		inside bool
		ending string
	}{
		{"Liu's hint enables the win", 65, 11, true, "win"}, {"last eligible STEP retries", 90, 14.9, true, "retry"},
		{"leave after miss", 65, 12, true, "leave"}, {"cancel the winning ending", 65, 12, true, "cancel"},
		{"before first prerequisite", 30, 12, true, "gated"}, {"past the street phase", 100, 12, true, "gated"},
		{"before opening time", 65, 10.99, true, "gated"}, {"after closing", 65, 15.01, true, "gated"},
		{"another street in Dobuita", 65, 12, false, "gated"}, {"already completed original encounter", 852, 12, true, "gated"},
	} {
		t.Run(c.name, func(t *testing.T) {
			native := dialoguestate.NewStory()
			native.State.Banks.Bank2[c.bit/8] |= 1 << uint(c.bit%8)
			if c.bit == 852 {
				native.State.Banks.Bank2[65/8] |= 1 << uint(65%8)
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "street", VersionID: 10, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, NativeDialogue: &native}}}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "D000"}, WorldFacts{GameHour: &c.hour, ActorBounds: map[string]map[string]bool{"AKIR": {id: c.inside}}})
			if err != nil {
				t.Fatal(err)
			}
			if c.ending == "gated" {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
					t.Fatalf("admission: %+v", y.RuntimeEvent)
				}
				return
			}
			attempts := 0
			lines := 0
			for n := 0; y.RuntimeEvent.Type != "complete"; n++ {
				if n > 80 || len(repo.completed) > 0 {
					t.Fatalf("stalled or prematurely rewarded: %#v", y.RuntimeEvent)
				}
				in := scriptruntime.Continue()
				switch {
				case y.Challenge != nil:
					if !y.Challenge.Ready {
						in = scriptruntime.Input{Type: "challengeReady", ChallengeToken: y.Challenge.Token}
						break
					}
					attempts++
					outcome := "success"
					if c.ending == "leave" || (c.ending == "retry" && attempts == 1) {
						outcome = "failure"
					}
					in = scriptruntime.Input{Type: "challengeResult", ChallengeToken: y.Challenge.Token, ChallengeOutcome: outcome}
				case y.RuntimeEvent.Type == "options":
					if len(y.Options) != 2 {
						t.Fatal(y.Options)
					}
					index := 0
					if c.ending == "leave" {
						index = 1
					}
					in = scriptruntime.Select(y.Options[index].ID)
				case y.RuntimeEvent.Type == "line":
					lines++
				case c.ending == "cancel" && y.RuntimeEvent.Name == "play_sequence" && *y.RuntimeEvent.Arguments[0].Value == id+"-win.start":
					y, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Cancel())
					if err != nil || y.RuntimeEvent.Type != "cancelled" || len(repo.completed) > 0 {
						t.Fatal(y, err)
					}
					return
				}
				y, err = engine.Advance(ctx, 1, 2, 91, in)
				if err != nil {
					t.Fatal(err)
				}
			}
			if c.ending == "win" || c.ending == "retry" {
				if len(repo.completed) != 2 || repo.completed[0].Name != "set_native_value" || *repo.completed[0].Arguments[0].Value != "2:852" || *repo.completed[1].Arguments[0].Value != "story.s1.enoki-street.completed" {
					t.Fatalf("unexpected earned effects %#v", repo.completed)
				}
				if c.ending == "retry" && attempts != 2 {
					t.Fatalf("attempts: %d", attempts)
				}
			} else if len(repo.completed) != 0 || (c.ending == "gated" && (attempts != 0 || lines != 0)) {
				t.Fatalf("unexpected gated/abandoned outcome %d %d %#v", attempts, lines, repo.completed)
			}
		})
	}
}

func TestEnokiStreetOriginalStrip(t *testing.T) {
	const id = "s1.d000.enoki-street"
	for _, c := range []struct {
		x, z float64
		want bool
	}{{65, 47, true}, {65, 40.8, false}, {65, 53, false}, {-65, 47, false}, {40, 59, false}, {90, 60, false}} {
		bounds := map[string]map[string]bool{}
		addStoryActorBounds(bounds, "dobuita", "D000", "AKIR", c.x, 0, c.z, 0)
		if bounds["AKIR"][id] != c.want {
			t.Fatalf("at (%v,%v) expected %v", c.x, c.z, c.want)
		}
	}
}
