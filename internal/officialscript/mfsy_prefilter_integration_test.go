package officialscript

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestMFSYEnterPrefilterDeclinesAllCandidatesQuickly(t *testing.T) {
	url, path := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL"), os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if url == "" || path == "" {
		t.Skip("isolated PostgreSQL and Yarn compiler required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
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
	testArea := "MFSY_PF_" + suffix
	var importedIDs []int64
	defer func() {
		for _, id := range importedIDs {
			db.DB().Exec("UPDATE scripts SET current_published_version_id=NULL WHERE id=$1", id)
			db.DB().Exec("DELETE FROM scripts WHERE id=$1", id)
		}
	}()

	for _, name := range Names() {
		raw, ok := Lookup(name)
		if !ok {
			continue
		}
		hasMFSYEnter := false
		for _, trigger := range raw.Triggers {
			if trigger.Area == "MFSY" && trigger.Kind == "enter" {
				hasMFSYEnter = true
				break
			}
		}
		if !hasMFSYEnter {
			continue
		}
		def := raw
		def.Slug = fmt.Sprintf("%s-pf-%s", raw.Slug, suffix)
		def.Triggers = append([]scriptcontent.Trigger(nil), raw.Triggers...)
		for i := range def.Triggers {
			if def.Triggers[i].Area == "MFSY" && def.Triggers[i].Kind == "enter" {
				def.Triggers[i].Area = testArea
			}
		}
		def.NativeSources = append([]store.NativeSourceReference(nil), raw.NativeSources...)
		for i := range def.NativeSources {
			def.NativeSources[i].Locator += "?pf=" + suffix
		}
		detail, err := db.ImportOfficialYarnScript(ctx, def)
		if err != nil {
			t.Fatalf("import %s: %v", raw.Slug, err)
		}
		importedIDs = append(importedIDs, detail.ID)
	}
	if len(importedIDs) < 50 {
		t.Fatalf("expected >= 50 MFSY enter scripts, imported %d", len(importedIDs))
	}

	account, err := db.GetOrCreateGuest(ctx, store.HashToken("mfsy-pf-"+suffix))
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB().Exec("DELETE FROM accounts WHERE id=$1", account.ID)
	character, err := db.CreateCharacter(ctx, account.ID, "MfsyPf"+suffix[len(suffix)-5:], "ryo", "mfsy", 0, 0, 0, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CompleteOpening(ctx, account.ID, character.ID, 0); err != nil {
		t.Fatal(err)
	}

	hour := 14.0
	date := scriptevent.CalendarDate{Year: 1986, Month: 12, Day: 10}
	facts := scriptevent.WorldFacts{
		GameHour:    &hour,
		GameDate:    &date,
		ActorBounds: scriptevent.AuthoritativeActorBounds("mfsy", "MFSY", "AKIR", 0, 0, 0, 0),
	}
	selector := scriptcontent.TriggerSelector{Kind: "enter", Area: testArea}

	// Cold pass (populates guard AST cache) + warm pass.
	startCold := time.Now()
	yieldCold, err := engine.Start(ctx, account.ID, character.ID, selector, facts)
	coldElapsed := time.Since(startCold)
	if err != nil {
		t.Fatalf("cold Start failed: %v", err)
	}
	if yieldCold.RuntimeEvent.Type != "declined" || yieldCold.RuntimeEvent.Name != "pass_trigger" {
		t.Fatalf("cold yield=%+v, want declined/pass_trigger", yieldCold.RuntimeEvent)
	}

	startWarm := time.Now()
	yieldWarm, err := engine.Start(ctx, account.ID, character.ID, selector, facts)
	warmElapsed := time.Since(startWarm)
	if err != nil {
		t.Fatalf("warm Start failed: %v", err)
	}
	if yieldWarm.RuntimeEvent.Type != "declined" || yieldWarm.RuntimeEvent.Name != "pass_trigger" {
		t.Fatalf("warm yield=%+v, want declined/pass_trigger", yieldWarm.RuntimeEvent)
	}

	var runCount int
	if err := db.DB().QueryRowContext(ctx, `SELECT count(*) FROM script_event_runs WHERE character_id=$1`, character.ID).Scan(&runCount); err != nil {
		t.Fatal(err)
	}
	if runCount != 0 {
		t.Fatalf("expected 0 script_event_runs rows for pre-filtered decline across %d candidates, got %d", len(importedIDs), runCount)
	}
	if warmElapsed > 500*time.Millisecond {
		t.Fatalf("warm MFSY %d-candidate prefilter took %v (want < 500ms)", len(importedIDs), warmElapsed)
	}
	t.Logf("MFSY %d-candidate enter prefilter: cold=%v warm=%v (0 script_event_runs rows, 0 .NET spawns)", len(importedIDs), coldElapsed, warmElapsed)
}
