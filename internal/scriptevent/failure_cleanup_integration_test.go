package scriptevent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestPostgresFailedRequestReleasesItsRunForRetry(t *testing.T) {
	url, compilerPath := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL"), os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if url == "" || compilerPath == "" {
		t.Skip("isolated PostgreSQL and Yarn compiler required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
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
	data, err := os.ReadFile("../officialscript/early_investigation.generated.json")
	if err != nil {
		t.Fatal(err)
	}
	var catalog []store.OfficialYarnImport
	if err := json.Unmarshal(data, &catalog); err != nil {
		t.Fatal(err)
	}
	var definition store.OfficialYarnImport
	for _, entry := range catalog {
		if entry.Slug == "story-s1-chai-home-recovery" {
			definition = entry
			break
		}
	}
	if definition.Slug == "" {
		t.Fatal("missing recovery fixture")
	}
	suffix := fmt.Sprint(time.Now().UnixNano())
	definition.Slug += "-cleanup-" + suffix
	definition.Triggers[0].Area += "_TEST_" + suffix
	definition.NativeSources[0].Locator += "?cleanup-test=" + suffix
	detail, err := db.ImportOfficialYarnScript(ctx, definition)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = db.DB().Exec("UPDATE scripts SET current_published_version_id=NULL WHERE id=$1", detail.ID)
		_, _ = db.DB().Exec("DELETE FROM scripts WHERE id=$1", detail.ID)
	}()
	account, err := db.GetOrCreateGuest(ctx, store.HashToken("cleanup-"+suffix))
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB().Exec("DELETE FROM accounts WHERE id=$1", account.ID)
	character, err := db.CreateCharacter(ctx, account.ID, "Cleanup"+suffix, "ryo", "interior", -17.6, 0, 4.1, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	trigger := definition.Triggers[0]
	selector := scriptcontent.TriggerSelector{Kind: trigger.Kind, Area: trigger.Area, Actor: trigger.Actor}
	record, err := db.StartPublishedScriptEvent(ctx, account.ID, character.ID, selector)
	if err != nil {
		t.Fatal(err)
	}
	active := &activeEvent{record: record, session: &previewSession{}}
	engine := &Engine{repository: db, active: map[int64]*activeEvent{record.RunID: active}}
	expired, expire := context.WithCancel(ctx)
	expire()
	if err := engine.fail(expired, active, "trace", context.DeadlineExceeded); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	var status string
	if err := db.DB().QueryRowContext(ctx, "SELECT status FROM script_event_runs WHERE id=$1", record.RunID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "failed" {
		t.Fatalf("expired request left durable status %q", status)
	}
	retry, err := db.StartPublishedScriptEvent(ctx, account.ID, character.ID, selector)
	if err != nil {
		t.Fatalf("failed run prevented retry: %v", err)
	}
	if err := db.CancelScriptEvent(ctx, retry.RunID, retry.LeaseToken); err != nil {
		t.Fatal(err)
	}
}
