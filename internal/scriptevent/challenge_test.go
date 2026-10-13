package scriptevent

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestDirectionalChallengeVocabularyAndOrdering(t *testing.T) {
	for _, code := range []string{"A", "B", "Left", "Right", "Up", "Down"} {
		if !ValidChallengeButton(code) {
			t.Fatalf("missing button %s", code)
		}
	}
	for _, code := range []string{"left", "KeyA", "win", "", "Left;DROP TABLE characters"} {
		if ValidChallengeButton(code) {
			t.Fatalf("accepted invalid button %q", code)
		}
	}
	a, err := newChallenge("s1.tatq.charlie")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1000, 0)
	a.respond("challengeReady", a.token, "", now)
	old := a.token
	result, err := a.respond("challengeInput", old, "Left", now)
	if result != "" || err != nil || a.index != 1 || a.token == old {
		t.Fatal("Left did not advance to A")
	}
	a.respond("challengeInput", old, "A", now)
	if a.index != 1 {
		t.Fatal("old direction prompt answered A")
	}
	result, err = a.respond("challengeInput", a.token, "A", now)
	if result != "success" || err != nil {
		t.Fatal("valid directional QTE did not win")
	}
}

func TestChallengeEngineRequiresTimedInputsBeforeSettlement(t *testing.T) {
	path := os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if path == "" {
		t.Skip("Yarn compiler required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	compiler, err := scriptcontent.NewProcessCompiler(path)
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(ctx, "challenge-test.yarn", `title: Start
---
<<start_challenge "s1.heartbeats.alley">>
<<if challenge_result("s1.heartbeats.alley") == "success">>
<<set_flag "story.challenge-won">>
<<endif>>
<<complete>>
===
`)
	if err != nil || !compiled.Valid {
		t.Fatalf("challenge compile: %+v %v", compiled.Diagnostics, err)
	}
	for _, ending := range []string{"success", "wrong", "timeout", "cancel"} {
		t.Run(ending, func(t *testing.T) {
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines}}
			bridge, err := scriptruntime.NewBridge(path)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Unix(1000, 0)
			engine.now = func() time.Time { return now }
			yield, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "activity", Activity: "challenge-test"}, WorldFacts{})
			if err != nil {
				t.Fatal(err)
			}
			if yield.Challenge == nil || yield.Challenge.Ready {
				t.Fatal("missing readiness boundary")
			}
			advance := func(input scriptruntime.Input) Yield {
				t.Helper()
				v, e := engine.Advance(ctx, 1, 2, 91, input)
				if e != nil {
					t.Fatal(e)
				}
				return v
			}
			// Neither ordinary continue nor time spent downloading assets can win.
			now = now.Add(time.Minute)
			yield = advance(scriptruntime.Continue())
			if yield.Challenge == nil || yield.Challenge.Ready || len(repo.completed) != 0 {
				t.Fatal("continue bypassed challenge")
			}
			if ending == "cancel" {
				advance(scriptruntime.Cancel())
				if !repo.cancelled || len(repo.completed) != 0 {
					t.Fatal("cancelled challenge settled")
				}
				return
			}
			yield = advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: yield.Challenge.Token})
			firstToken := yield.Challenge.Token
			if ending == "wrong" {
				yield = advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: firstToken, Button: "A"})
			} else if ending == "timeout" {
				now = now.Add(3 * time.Second)
				yield = advance(scriptruntime.Input{Type: "challengePoll", ChallengeToken: firstToken})
			} else {
				yield = advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: firstToken, Button: "B"})
				if yield.Challenge == nil || yield.Challenge.Button != "A" || yield.Challenge.Token == firstToken {
					t.Fatal("first correct response did not issue a fresh prompt")
				}
				nextToken := yield.Challenge.Token
				yield = advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: firstToken, Button: "B"})
				if yield.Challenge.Token != nextToken || yield.Challenge.Index != 1 {
					t.Fatal("stale input advanced the next prompt")
				}
				yield = advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: nextToken, Button: "A"})
			}
			if yield.RuntimeEvent.Type != "complete" {
				t.Fatalf("challenge did not settle: %+v", yield)
			}
			if (ending == "success") != yield.State.Flags["story.challenge-won"] {
				t.Fatal("challenge outcome granted the wrong milestone")
			}
			if ending != "success" && len(repo.completed) != 0 {
				t.Fatal("failed challenge granted durable effects")
			}
		})
	}
}
