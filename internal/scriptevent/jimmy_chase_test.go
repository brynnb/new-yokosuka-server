package scriptevent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

// Exercise the generated official chapter through the real Yarn bridge and
// server challenge clock; this is not a second handwritten test story.
func TestJimmyChaseRequiresAllInputsAndCaptureAcknowledgement(t *testing.T) {
	compilerPath := os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if compilerPath == "" {
		t.Skip("Yarn compiler required")
	}
	data, err := os.ReadFile("../officialscript/early_investigation.generated.json")
	if err != nil {
		t.Fatal(err)
	}
	var definitions []store.OfficialYarnImport
	if err = json.Unmarshal(data, &definitions); err != nil {
		t.Fatal(err)
	}
	var source string
	for _, d := range definitions {
		if d.Slug == "story-s1-jimmy-chase" {
			source = d.SourceText
		}
	}
	if source == "" {
		t.Fatal("missing generated Jimmy chapter")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(ctx, "jimmy-chase.yarn", source)
	if err != nil || !compiled.Valid {
		t.Fatal(err, compiled.Diagnostics)
	}
	buttons := []string{"Left", "Right", "Left", "Right", "Left", "Right", "A", "Left", "Left", "Right", "Left", "Right", "A"}
	for _, ending := range []string{"win", "leave", "wrong", "timeout-retry", "cancel-running", "cancel-capture", "missing-chai", "wrong-bounds"} {
		t.Run(ending, func(t *testing.T) {
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
				State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 9636, Flags: map[string]bool{"story.s1.chai-arcade.completed": ending != "missing-chai"}, Inventory: map[string]int{"phoenix_mirror": 1}}}}
			bridge, e := scriptruntime.NewBridge(compilerPath)
			if e != nil {
				t.Fatal(e)
			}
			engine, e := New(repo, bridge)
			if e != nil {
				t.Fatal(e)
			}
			now := time.Unix(1000, 0)
			engine.now = func() time.Time { return now }
			y, e := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "D000"}, WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.d000.jimmy-chase": ending != "wrong-bounds"}}})
			if e != nil {
				t.Fatal(e)
			}
			advance := func(input scriptruntime.Input) Yield {
				t.Helper()
				next, e := engine.Advance(ctx, 1, 2, 91, input)
				if e != nil {
					t.Fatal(e)
				}
				if len(repo.completed) > 0 && next.RuntimeEvent.Type != "complete" {
					t.Fatal("early durable settlement")
				}
				return next
			}
			command := func(name, id string) {
				t.Helper()
				if y.RuntimeEvent.Name != name || len(y.RuntimeEvent.Arguments) == 0 || *y.RuntimeEvent.Arguments[0].Value != id {
					t.Fatal("wrong presentation command", name, id, y)
				}
				if len(repo.completed) > 0 {
					t.Fatal("presentation implicitly settled")
				}
			}
			if ending == "missing-chai" || ending == "wrong-bounds" {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) > 0 {
					t.Fatal("ineligible chase started", y)
				}
				return
			}
			if y.RuntimeEvent.Type != "options" {
				t.Fatal("missing explicit knock choice", y)
			}
			if ending == "leave" {
				y = advance(scriptruntime.Select(y.Options[1].ID))
				if y.RuntimeEvent.Type != "complete" || len(repo.completed) > 0 {
					t.Fatal("leaving advanced story", y)
				}
				return
			}
			y = advance(scriptruntime.Select(y.Options[0].ID))
			command("start_activity", "s1.d000.jimmy-knock.scene")
			y = advance(scriptruntime.Continue())
			var oldToken string
			for i := range buttons {
				command("play_sequence", fmtBeat(i+1, "start"))
				if ending == "cancel-running" {
					advance(scriptruntime.Cancel())
					if !repo.cancelled || len(repo.completed) > 0 {
						t.Fatal("running cancellation settled")
					}
					return
				}
				y = advance(scriptruntime.Continue())
				if y.Challenge == nil || y.Challenge.Ready {
					t.Fatal("movement bypassed challenge", y)
				}
				token := y.Challenge.Token
				// Download time and generic continue never consume an input.
				now = now.Add(time.Minute)
				y = advance(scriptruntime.Continue())
				if y.Challenge == nil || y.Challenge.Ready {
					t.Fatal("continue bypassed challenge")
				}
				if oldToken != "" {
					y = advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: oldToken})
					if y.Challenge.Ready || y.Challenge.Token != token {
						t.Fatal("old token acquired new beat")
					}
				}
				y = advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
				if !y.Challenge.Ready {
					t.Fatal("client attempt not ready", y.Challenge)
				}
				if ending == "wrong" || ending == "timeout-retry" {
					if ending == "wrong" {
						y = advance(scriptruntime.Input{Type: "challengeResult", ChallengeToken: token, ChallengeOutcome: "failure"})
					} else {
						now = now.Add(3 * time.Second)
						y = advance(scriptruntime.Input{Type: "challengeResult", ChallengeToken: token, ChallengeOutcome: "failure"})
					}
					command("play_sequence", fmtBeat(i+1, "finish"))
					y = advance(scriptruntime.Continue())
					command("start_activity", "s1.d000.jimmy-escaped.scene")
					y = advance(scriptruntime.Continue())
					if y.RuntimeEvent.Type != "options" {
						t.Fatal("failure missing retry choice", y)
					}
					if ending == "wrong" {
						y = advance(scriptruntime.Select(y.Options[1].ID))
						if len(repo.completed) > 0 {
							t.Fatal("failed chase settled")
						}
						return
					}
					y = advance(scriptruntime.Select(y.Options[0].ID))
					command("start_activity", "s1.d000.jimmy-knock.scene")
					y = advance(scriptruntime.Continue())
					y = advance(scriptruntime.Continue())
					if y.Challenge == nil || y.Challenge.Token == token {
						t.Fatal("retry reused failed challenge")
					}
					y = advance(scriptruntime.Input{Type: "challengeResult", ChallengeToken: token, ChallengeOutcome: "failure"})
					if y.Challenge == nil || y.Challenge.Ready {
						t.Fatal("failed token answered retry")
					}
					advance(scriptruntime.Cancel())
					if len(repo.completed) > 0 {
						t.Fatal("cancelled retry settled")
					}
					return
				}
				y = advance(scriptruntime.Input{Type: "challengeResult", ChallengeToken: token, ChallengeOutcome: "success"})
				oldToken = token
			}
			command("play_sequence", fmtBeat(13, "finish"))
			y = advance(scriptruntime.Continue())
			command("start_activity", "s1.d000.jimmy-caught.scene")
			if ending == "cancel-capture" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) > 0 {
					t.Fatal("cancelled capture settled")
				}
				return
			}
			y = advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 2 {
				t.Fatal("capture did not settle flag and destination together", y, repo.completed)
			}
			flags, travel := false, false
			for _, effect := range repo.completed {
				id := *effect.Arguments[0].Value
				switch effect.Name {
				case "set_flag":
					flags = id == "story.s1.jimmy-chase.completed"
				case "travel_story":
					travel = id == "s1.dobuita.asia-interrogation"
				default:
					t.Fatal("unexpected chase reward", effect)
				}
			}
			if !flags || !travel {
				t.Fatal("wrong capture settlement", repo.completed)
			}
			if _, e = engine.Advance(ctx, 1, 2, 91, scriptruntime.Input{Type: "challengeResult", ChallengeToken: oldToken, ChallengeOutcome: "failure"}); e == nil {
				t.Fatal("late input reentered completed chase")
			}
		})
	}
}

func fmtBeat(number int, part string) string {
	return fmt.Sprintf("s1.d000.jimmy-chase.beat-%02d.%s", number, part)
}
