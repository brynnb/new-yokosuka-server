package scriptevent

import (
	"context"
	"encoding/json"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
	"os"
	"strings"
	"testing"
	"time"
)

func TestClientChallengeOwnsTimingAndResult(t *testing.T) {
	for _, id := range []string{"s1.heartbeats.alley.defend", "s1.mend.swallow-flip", "s1.mfsy.tornado-kick"} {
		a, err := newChallenge(id)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Unix(1000, 0)
		if result, _ := a.respond("challengeResult", a.token, "success", now); result != "" {
			t.Fatal("unready result accepted")
		}
		a.respond("challengeReady", strings.Repeat("0", 32), "", now)
		if a.ready {
			t.Fatal("wrong token acquired attempt")
		}
		a.respond("challengeReady", a.token, "", now)
		for _, elapsed := range []time.Duration{3 * time.Second, 5 * time.Minute} {
			if result, err := a.respond("challengePoll", a.token, "", now.Add(elapsed)); err != nil || result != "" {
				t.Fatal("server judged client timer", result, err)
			}
		}
		for _, result := range []string{"success", "failure"} {
			got, err := a.respond("challengeResult", a.token, result, now.Add(10*time.Minute))
			if err != nil || got != result {
				t.Fatal(got, err)
			}
		}
		if _, err := a.respond("challengeResult", a.token, "grant-anything", now); err == nil {
			t.Fatal("invalid result accepted")
		}
		if _, err := a.respond("challengeInput", a.token, "A", now); err == nil {
			t.Fatal("obsolete per-button protocol still active")
		}
		b, _ := json.Marshal(a.prompt(now))
		for _, field := range []string{"button", "index", "count", "deadlineMs", "serverTimeMs"} {
			if strings.Contains(string(b), `"`+field+`"`) {
				t.Fatal("QTE simulation leaked to protocol", string(b))
			}
		}
	}
}

func TestPartialChallengeOutcomeRequiresScoredDefinition(t *testing.T) {
	for _, test := range []struct {
		id      string
		partial bool
	}{{"s1.mfsy.chicken-race", true}, {"s1.heartbeats.alley.defend", false}} {
		a, err := newChallenge(test.id)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Unix(1000, 0)
		if _, err := a.respond("challengeReady", a.token, "", now); err != nil {
			t.Fatal(err)
		}
		result, err := a.respond("challengeResult", a.token, "partial", now)
		if test.partial && (err != nil || result != "partial") {
			t.Fatal(test.id, result, err)
		}
		if !test.partial && err == nil {
			t.Fatal("unscored challenge accepted a partial result", test.id)
		}
	}
}

func TestChallengeEngineSettlesClientResultOnceAfterReadiness(t *testing.T) {
	path := os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if path == "" {
		t.Skip("Yarn compiler required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	compiler, err := scriptcontent.NewProcessCompiler(path)
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(ctx, "challenge-test.yarn", `title: Start
---
<<start_challenge "s1.heartbeats.alley.defend">>
<<if challenge_result("s1.heartbeats.alley.defend") == "success">>
<<set_flag "story.challenge-won">>
<<endif>>
<<complete>>
===
`)
	if err != nil || !compiled.Valid {
		t.Fatal(err, compiled.Diagnostics)
	}
	for _, ending := range []string{"success", "failure", "cancel"} {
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
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "activity", Activity: "challenge-test"}, WorldFacts{})
			if err != nil {
				t.Fatal(err)
			}
			advance := func(input scriptruntime.Input) {
				t.Helper()
				var err error
				y, err = engine.Advance(ctx, 1, 2, 91, input)
				if err != nil {
					t.Fatal(err)
				}
			}
			advance(scriptruntime.Continue())
			if y.Challenge == nil || y.Challenge.Ready {
				t.Fatal("continue bypassed preparation")
			}
			if ending == "cancel" {
				advance(scriptruntime.Cancel())
				if !repo.cancelled || len(repo.completed) > 0 {
					t.Fatal("cancel settled")
				}
				return
			}
			token := y.Challenge.Token
			advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
			now = now.Add(10 * time.Second)
			advance(scriptruntime.Input{Type: "challengePoll", ChallengeToken: token})
			if y.Challenge == nil || y.Challenge.Token != token {
				t.Fatal("latency changed attempt")
			}
			advance(scriptruntime.Input{Type: "challengeResult", ChallengeToken: strings.Repeat("0", 32), ChallengeOutcome: ending})
			if y.Challenge == nil || len(repo.completed) > 0 {
				t.Fatal("old result settled attempt")
			}
			advance(scriptruntime.Input{Type: "challengeResult", ChallengeToken: token, ChallengeOutcome: ending})
			if y.RuntimeEvent.Type != "complete" || y.State.Flags["story.challenge-won"] != (ending == "success") {
				t.Fatal("wrong settlement", y)
			}
			count := len(repo.completed)
			if _, err := engine.Advance(ctx, 1, 2, 91, scriptruntime.Input{Type: "challengeResult", ChallengeToken: token, ChallengeOutcome: ending}); err == nil {
				t.Fatal("duplicate final response accepted")
			}
			if len(repo.completed) != count {
				t.Fatal("settled twice")
			}
		})
	}
}
