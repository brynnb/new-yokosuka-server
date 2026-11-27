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

func TestMirrorSearchSettlesOnlyAfterCompletedEvents(t *testing.T) {
	url, compilerPath := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL"), os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if url == "" || compilerPath == "" {
		t.Skip("isolated PostgreSQL and Yarn compiler required")
	}
	// One character follows the full route from the first Chen meeting through boat
	// ticket collection, including Yarn imports and cancellation/retry at each stage.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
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
	engine, err := scriptevent.New(db, bridge)
	if err != nil {
		t.Fatal(err)
	}
	suffix := fmt.Sprint(time.Now().UnixNano())
	def, ok := Lookup("master-chen-first-meeting")
	if !ok {
		t.Fatal("missing Chen import")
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
	character, err := db.CreateCharacter(ctx, account.ID, "Chen"+suffix, "ryo", "ms08", 19, 0, -11, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	character, err = db.CompleteOpening(ctx, account.ID, character.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(1986, 12, 4, 19, 0, 0, 0, time.UTC).UnixMilli()
	_, err = db.DB().ExecContext(ctx, "UPDATE characters SET world_id='ms08',x=19,y=0,z=-11,story_time_ms=$2 WHERE id=$1", character.ID, stamp)
	if err != nil {
		t.Fatal(err)
	}
	bounds := map[string]map[string]bool{"AKIR": {"s1.ms08.master-chen-plate": true}}
	selector := scriptcontent.TriggerSelector{Kind: "enter", Area: def.Triggers[0].Area}
	hour := 19.0
	date := scriptevent.CalendarDate{Year: 1986, Month: 12, Day: 4}
	facts := scriptevent.WorldFacts{ActorBounds: bounds, GameHour: &hour, GameDate: &date}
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
		n, e := engine.Advance(ctx, account.ID, character.ID, y.RunID, input)
		if e != nil {
			t.Fatal(e)
		}
		return n
	}
	unchanged := func() {
		t.Helper()
		s, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || s.Character.WorldID != "ms08" || s.Character.StoryTimeMs != stamp || s.Character.StoryFlags["story.s1.master-chen.completed"] || s.Character.StoryFlags["notebook.s1.master-chen"] {
			t.Fatal("unfinished scene changed durable outcome", e, s)
		}
	}
	assertYield(t, start(), "declined", "pass_trigger")
	_, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.old-district-stealth.completed',true)", character.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, start(), "declined", "pass_trigger")
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_inventory(character_id,item_key,quantity) VALUES($1,'chinese_letter',1)", character.ID); err != nil {
		t.Fatal(err)
	}
	bounds["AKIR"]["s1.ms08.master-chen-plate"] = false
	assertYield(t, start(), "declined", "pass_trigger")
	bounds["AKIR"]["s1.ms08.master-chen-plate"] = true
	choices := start()
	if choices.RuntimeEvent.Type != "options" || len(choices.Options) != 2 {
		t.Fatal("missing plate confirmation", choices)
	}
	declined := advance(choices, scriptruntime.Select(choices.Options[1].ID))
	assertYield(t, declined, "complete", "")
	unchanged()
	segments := []string{"s1.ms08.master-chen.plate", "s1.ms08.master-chen.arrival", "s1.ms08.master-chen.lan-di", "s1.ms08.master-chen.phoenix"}
	// Every acknowledged early segment remains presentation, never an earned
	// clue or overnight teleport. Cancellation stays retryable at each boundary.
	for stop := 0; stop < len(segments); stop++ {
		y := start()
		y = advance(y, scriptruntime.Select(y.Options[0].ID))
		for i := 0; i < stop; i++ {
			y = advance(y, scriptruntime.Continue())
		}
		assertYield(t, y, "command", "start_activity")
		unchanged()
		advance(y, scriptruntime.Cancel())
		unchanged()
		if _, e := engine.Advance(ctx, account.ID, character.ID, y.RunID, scriptruntime.Continue()); e == nil {
			t.Fatal("late cancelled acknowledgement accepted")
		}
	}
	y := start()
	y = advance(y, scriptruntime.Select(y.Options[0].ID))
	for _, segment := range segments {
		assertYield(t, y, "command", "start_activity")
		if len(y.RuntimeEvent.Arguments) != 1 || y.RuntimeEvent.Arguments[0].Value == nil || *y.RuntimeEvent.Arguments[0].Value != segment {
			t.Fatal("wrong scene order", y.RuntimeEvent)
		}
		unchanged()
		y = advance(y, scriptruntime.Continue())
	}
	for i := 0; i < 15 && y.RuntimeEvent.Type != "complete"; i++ {
		unchanged()
		assertYield(t, y, "command", "")
		y = advance(y, scriptruntime.Continue())
	}
	assertYield(t, y, "complete", "")
	s, err := db.CharacterState(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	destination := store.InitialLocation(store.StoryMode)
	if s.Character.WorldID != destination.WorldID || s.Character.X != destination.X || s.Character.Z != destination.Z || s.Character.StoryTimeMs != time.Date(1986, 12, 5, 8, 30, 0, 0, time.UTC).UnixMilli() || !s.Character.StoryFlags["story.s1.master-chen.completed"] || !s.Character.StoryFlags["notebook.s1.phoenix-mirror-search"] {
		t.Fatal("meeting/calendar/home did not settle together", s)
	}
	if s.Character.Yen != character.Yen || s.Character.CurrentHP != character.CurrentHP || s.Character.StoryFlags["story.s1.phoenix-mirror.completed"] {
		t.Fatal("meeting granted unrelated gameplay result", s)
	}
	if _, e := engine.Advance(ctx, account.ID, character.ID, y.RunID, scriptruntime.Continue()); e == nil {
		t.Fatal("completed scene accepted another settlement")
	}
	assertYield(t, start(), "declined", "pass_trigger")
	// Continue through the next authored event using the same earned character,
	// compiler, engine and transaction boundary instead of a parallel harness.
	family, ok := Lookup("family-mirror-lead")
	if !ok {
		t.Fatal("missing family import")
	}
	family.Slug += "-" + suffix
	family.Triggers[0].Area += "_TEST_" + suffix
	family.NativeSources[0].Locator += "?test=" + suffix
	familyDetail, err := db.ImportOfficialYarnScript(ctx, family)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		db.DB().Exec("UPDATE scripts SET current_published_version_id=NULL WHERE id=$1", familyDetail.ID)
		db.DB().Exec("DELETE FROM scripts WHERE id=$1", familyDetail.ID)
	}()
	familySelector := scriptcontent.TriggerSelector{Kind: "enter", Area: family.Triggers[0].Area}
	familyBounds := map[string]map[string]bool{"AKIR": {"s1.jhd0.family-mirror-lead": false}}
	familyStart := func() scriptevent.Yield {
		t.Helper()
		y, e := engine.Start(ctx, account.ID, character.ID, familySelector, scriptevent.WorldFacts{ActorBounds: familyBounds})
		if e != nil {
			t.Fatal(e)
		}
		return y
	}
	assertYield(t, familyStart(), "declined", "pass_trigger")
	familyBounds["AKIR"]["s1.jhd0.family-mirror-lead"] = true
	unearned, err := db.CreateCharacter(ctx, account.ID, "Family"+suffix, "ryo", "exterior", -3, 0, -23, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CompleteOpening(ctx, account.ID, unearned.ID, 0); err != nil {
		t.Fatal(err)
	}
	unearnedYield, err := engine.Start(ctx, account.ID, unearned.ID, familySelector, scriptevent.WorldFacts{ActorBounds: familyBounds})
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, unearnedYield, "declined", "pass_trigger")
	// No optional Ine-san hint flag is required.
	beforeFamily, err := db.CharacterState(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	familyUnchanged := func() {
		t.Helper()
		n, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || n.Character.StoryFlags["story.s1.family-mirror-lead.completed"] || n.Character.StoryFlags["notebook.s1.antique-shop-lead"] || n.Character.StoryTimeMs != beforeFamily.Character.StoryTimeMs || n.Character.WorldID != beforeFamily.Character.WorldID || n.Character.Yen != beforeFamily.Character.Yen {
			t.Fatal("partial family presentation settled an outcome", e, n)
		}
	}
	familySegments := []string{"s1.jhd0.family-fuku.approach", "s1.jhd0.family-fuku.conversation", "s1.jhd0.family-ine.conversation"}
	for stop := range familySegments {
		fy := familyStart()
		for i := 0; i < stop; i++ {
			fy = advance(fy, scriptruntime.Continue())
		}
		assertYield(t, fy, "command", "start_activity")
		familyUnchanged()
		advance(fy, scriptruntime.Cancel())
		familyUnchanged()
		if _, e := engine.Advance(ctx, account.ID, character.ID, fy.RunID, scriptruntime.Continue()); e == nil {
			t.Fatal("cancelled family acknowledgement accepted")
		}
	}
	fy := familyStart()
	for _, segment := range familySegments {
		assertYield(t, fy, "command", "start_activity")
		if len(fy.RuntimeEvent.Arguments) != 1 || fy.RuntimeEvent.Arguments[0].Value == nil || *fy.RuntimeEvent.Arguments[0].Value != segment {
			t.Fatal("wrong family scene order", fy.RuntimeEvent)
		}
		familyUnchanged()
		fy = advance(fy, scriptruntime.Continue())
	}
	for i := 0; i < 6 && fy.RuntimeEvent.Type != "complete"; i++ {
		familyUnchanged()
		fy = advance(fy, scriptruntime.Continue())
	}
	assertYield(t, fy, "complete", "")
	afterFamily, err := db.CharacterState(ctx, account.ID, character.ID)
	if err != nil || !afterFamily.Character.StoryFlags["story.s1.family-mirror-lead.completed"] || !afterFamily.Character.StoryFlags["notebook.s1.antique-shop-lead"] || afterFamily.Character.StoryFlags["story.s1.phoenix-mirror.completed"] || afterFamily.Character.StoryTimeMs != beforeFamily.Character.StoryTimeMs || afterFamily.Character.WorldID != beforeFamily.Character.WorldID || afterFamily.Character.X != beforeFamily.Character.X || afterFamily.Character.Z != beforeFamily.Character.Z || afterFamily.Character.Yen != beforeFamily.Character.Yen || afterFamily.Character.CurrentHP != beforeFamily.Character.CurrentHP || len(afterFamily.Inventory) != len(beforeFamily.Inventory) {
		t.Fatal("family clue was not atomic or granted unrelated gameplay", err, afterFamily)
	}
	assertYield(t, familyStart(), "declined", "pass_trigger")
	otherState, err := db.CharacterState(ctx, account.ID, unearned.ID)
	if err != nil || otherState.Character.StoryFlags["story.s1.family-mirror-lead.completed"] || otherState.Character.StoryFlags["notebook.s1.antique-shop-lead"] {
		t.Fatal("family outcome leaked to another character", err, otherState)
	}
	handguard, ok := Lookup("bunkado-handguard")
	if !ok {
		t.Fatal("missing handguard import")
	}
	handguard.Slug += "-" + suffix
	handguard.Triggers[0].Area += "_TEST_" + suffix
	handguard.NativeSources[0].Locator += "?test=" + suffix
	handguardDetail, err := db.ImportOfficialYarnScript(ctx, handguard)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		db.DB().Exec("UPDATE scripts SET current_published_version_id=NULL WHERE id=$1", handguardDetail.ID)
		db.DB().Exec("DELETE FROM scripts WHERE id=$1", handguardDetail.ID)
	}()
	handguardSelector := scriptcontent.TriggerSelector{Kind: "automatic", Area: handguard.Triggers[0].Area}
	unearnedYield, err = engine.Start(ctx, account.ID, unearned.ID, handguardSelector, scriptevent.WorldFacts{})
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, unearnedYield, "declined", "pass_trigger")
	handguardStart := func() scriptevent.Yield {
		t.Helper()
		y, e := engine.Start(ctx, account.ID, character.ID, handguardSelector, scriptevent.WorldFacts{})
		if e != nil {
			t.Fatal(e)
		}
		return y
	}
	noHandguard := func() {
		t.Helper()
		n, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || n.Character.StoryFlags["story.s1.bunkado-handguard.completed"] || n.Character.StoryFlags["notebook.s1.sword-handguard"] {
			t.Fatal("partial handover settled a clue", e, n)
		}
		for _, item := range n.Inventory {
			if item.Key == "sword_handguard" {
				t.Fatal("partial handover granted the item")
			}
		}
	}
	handguardSegments := []string{"s1.dkty.handguard.arrival", "s1.dkty.handguard.remembrance", "s1.dkty.handguard.phoenix-question"}
	// The last presentation acknowledgement immediately commits the queued
	// item and flags. There is no cancellable post-completion grant stage.
	for stop := 0; stop < len(handguardSegments); stop++ {
		y := handguardStart()
		for i := 0; i < stop; i++ {
			y = advance(y, scriptruntime.Continue())
		}
		noHandguard()
		advance(y, scriptruntime.Cancel())
		noHandguard()
		if _, e := engine.Advance(ctx, account.ID, character.ID, y.RunID, scriptruntime.Continue()); e == nil {
			t.Fatal("cancelled handover acknowledgement accepted")
		}
	}
	hy := handguardStart()
	for _, segment := range handguardSegments {
		assertYield(t, hy, "command", "start_activity")
		if len(hy.RuntimeEvent.Arguments) != 1 || hy.RuntimeEvent.Arguments[0].Value == nil || *hy.RuntimeEvent.Arguments[0].Value != segment {
			t.Fatal("wrong handguard scene order", hy.RuntimeEvent)
		}
		noHandguard()
		hy = advance(hy, scriptruntime.Continue())
	}
	for i := 0; i < 8 && hy.RuntimeEvent.Type != "complete"; i++ {
		noHandguard()
		hy = advance(hy, scriptruntime.Continue())
	}
	assertYield(t, hy, "complete", "")
	finalState, err := db.CharacterState(ctx, account.ID, character.ID)
	if err != nil || !finalState.Character.StoryFlags["story.s1.bunkado-handguard.completed"] || !finalState.Character.StoryFlags["notebook.s1.sword-handguard"] || finalState.Character.Yen != afterFamily.Character.Yen || finalState.Character.StoryTimeMs != afterFamily.Character.StoryTimeMs || finalState.Character.WorldID != afterFamily.Character.WorldID || finalState.Character.StoryFlags["story.s1.phoenix-mirror.completed"] {
		t.Fatal("handguard outcome was not atomic or changed unrelated state", err, finalState)
	}
	count := 0
	for _, item := range finalState.Inventory {
		if item.Key == "sword_handguard" {
			count++
			if item.Quantity != 1 || item.Category != "key_item" || item.Usable {
				t.Fatal("wrong handguard definition or quantity", item)
			}
		}
	}
	if count != 1 {
		t.Fatal("missing handguard", finalState.Inventory)
	}
	assertYield(t, handguardStart(), "declined", "pass_trigger")
	if _, e := engine.Advance(ctx, account.ID, character.ID, hy.RunID, scriptruntime.Continue()); e == nil {
		t.Fatal("completed handover accepted another acknowledgement")
	}
	// The separately rendered street encounter is supplied in this focused
	// fixture; continue with real imports and the handguard just earned above.
	var familyIDs []int64
	defer func() {
		for _, id := range familyIDs {
			db.DB().Exec("UPDATE scripts SET current_published_version_id=NULL WHERE id=$1", id)
			db.DB().Exec("DELETE FROM scripts WHERE id=$1", id)
		}
	}()
	importFamily := func(name string) scriptcontent.TriggerSelector {
		t.Helper()
		def, found := Lookup(name)
		if !found {
			t.Fatal("missing family event", name)
		}
		def.Slug += "-" + suffix
		def.Triggers[0].Area += "_TEST_" + suffix
		def.NativeSources[0].Locator += "?test=" + suffix
		detail, e := db.ImportOfficialYarnScript(ctx, def)
		if e != nil {
			t.Fatal(e)
		}
		familyIDs = append(familyIDs, detail.ID)
		return scriptcontent.TriggerSelector{Kind: def.Triggers[0].Kind, Area: def.Triggers[0].Area, Object: def.Triggers[0].Object, Actor: def.Triggers[0].Actor}
	}
	fukuSelector, crestSelector := importFamily("fuku-handguard-home"), importFamily("ine-family-crest")
	familyFacts := scriptevent.WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jomo.ine-family-crest": true}}}
	startFamily := func(selector scriptcontent.TriggerSelector) scriptevent.Yield {
		t.Helper()
		y, e := engine.Start(ctx, account.ID, character.ID, selector, familyFacts)
		if e != nil {
			t.Fatal(e)
		}
		return y
	}
	assertYield(t, startFamily(fukuSelector), "declined", "pass_trigger")
	assertYield(t, startFamily(crestSelector), "declined", "pass_trigger")
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'story.s1.gui-zhang-street.completed',true)", character.ID); err != nil {
		t.Fatal(err)
	}
	assertUnchanged := func(flag string) {
		t.Helper()
		n, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || n.Character.StoryFlags[flag] || n.Character.Yen != finalState.Character.Yen || n.Character.CurrentHP != finalState.Character.CurrentHP || n.Character.StoryTimeMs != finalState.Character.StoryTimeMs || n.Character.WorldID != finalState.Character.WorldID || len(n.Inventory) != len(finalState.Inventory) {
			t.Fatal("partial family event changed saved state", e, n)
		}
	}
	for _, stop := range []int{0, 2} {
		y := startFamily(fukuSelector)
		assertYield(t, y, "command", "play_sequence")
		for i := 0; i < stop; i++ {
			y = advance(y, scriptruntime.Continue())
		}
		advance(y, scriptruntime.Cancel())
		assertUnchanged("notebook.s1.ine-handguard")
		if _, e := engine.Advance(ctx, account.ID, character.ID, y.RunID, scriptruntime.Continue()); e == nil {
			t.Fatal("stale referral acknowledged")
		}
	}
	fy = startFamily(fukuSelector)
	for i := 0; i < 12 && fy.RuntimeEvent.Type != "complete"; i++ {
		fy = advance(fy, scriptruntime.Continue())
	}
	assertYield(t, fy, "complete", "")
	assertYield(t, startFamily(fukuSelector), "declined", "pass_trigger")
	familyFacts.ActorBounds["AKIR"]["s1.jomo.ine-family-crest"] = false
	assertYield(t, startFamily(crestSelector), "declined", "pass_trigger")
	familyFacts.ActorBounds["AKIR"]["s1.jomo.ine-family-crest"] = true
	cy := startFamily(crestSelector)
	assertYield(t, cy, "command", "start_activity")
	advance(cy, scriptruntime.Cancel())
	assertUnchanged("notebook.s1.hazuki-family-crest")
	if _, e := engine.Advance(ctx, account.ID, character.ID, cy.RunID, scriptruntime.Continue()); e == nil {
		t.Fatal("stale crest scene acknowledged")
	}
	cy = startFamily(crestSelector)
	if *cy.RuntimeEvent.Arguments[0].Value != "s1.jomo.ine-family-crest.scene" {
		t.Fatal("wrong crest activity", cy)
	}
	assertYield(t, advance(cy, scriptruntime.Continue()), "complete", "")
	assertYield(t, startFamily(crestSelector), "declined", "pass_trigger")
	n, err := db.CharacterState(ctx, account.ID, character.ID)
	if err != nil || !n.Character.StoryFlags["notebook.s1.ine-handguard"] || !n.Character.StoryFlags["notebook.s1.hazuki-family-crest"] || n.Character.StoryFlags["story.s1.phoenix-mirror.completed"] || n.Character.Yen != finalState.Character.Yen || n.Character.StoryTimeMs != finalState.Character.StoryTimeMs || len(n.Inventory) != len(finalState.Inventory) {
		t.Fatal("family clues did not settle independently", err, n)
	}
	uy, err := engine.Start(ctx, account.ID, unearned.ID, crestSelector, familyFacts)
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, uy, "declined", "pass_trigger")
	keySelector, swordSelector := importFamily("iwao-mysterious-key"), importFamily("dojo-sword-case")
	familyFacts.ActorBounds["AKIR"]["s1.jomo.iwao-key"] = false
	familyFacts.ActorBounds["AKIR"]["s1.jhd0.sword-case"] = true
	assertYield(t, startFamily(keySelector), "declined", "pass_trigger")
	assertYield(t, startFamily(swordSelector), "declined", "pass_trigger")
	for _, pickup := range []struct {
		selector           scriptcontent.TriggerSelector
		bounds, item, flag string
	}{
		{keySelector, "s1.jomo.iwao-key", "mysterious_key", "notebook.s1.mysterious-key"},
		{swordSelector, "s1.jhd0.sword-case", "dojo_sword", "notebook.s1.dojo-sword"},
	} {
		familyFacts.ActorBounds["AKIR"][pickup.bounds] = true
		noPickup := func() {
			t.Helper()
			state, e := db.CharacterState(ctx, account.ID, character.ID)
			if e != nil || state.Character.StoryFlags[pickup.flag] || state.Character.Yen != n.Character.Yen || state.Character.StoryTimeMs != n.Character.StoryTimeMs || state.Character.CurrentHP != n.Character.CurrentHP {
				t.Fatal("unfinished pickup changed saved state", e, state)
			}
			for _, item := range state.Inventory {
				if item.Key == pickup.item {
					t.Fatal("unfinished pickup granted item", item)
				}
			}
		}
		// A normal line acknowledgement cannot answer the explicit choice.
		choose := func() scriptevent.Yield {
			t.Helper()
			y := startFamily(pickup.selector)
			assertYield(t, y, "line", "")
			y = advance(y, scriptruntime.Continue())
			assertYield(t, y, "options", "")
			return y
		}
		leave := choose()
		assertYield(t, advance(leave, scriptruntime.Select(leave.Options[1].ID)), "complete", "")
		noPickup()
		cancelled := choose()
		cancelled = advance(cancelled, scriptruntime.Select(cancelled.Options[0].ID))
		assertYield(t, cancelled, "command", "play_sequence")
		cancelled = advance(cancelled, scriptruntime.Continue())
		assertYield(t, cancelled, "line", "")
		advance(cancelled, scriptruntime.Cancel())
		noPickup()
		if _, e := engine.Advance(ctx, account.ID, character.ID, cancelled.RunID, scriptruntime.Continue()); e == nil {
			t.Fatal("stale pickup acknowledged")
		}
		y := choose()
		y = advance(y, scriptruntime.Select(y.Options[0].ID))
		for i := 0; i < 8 && y.RuntimeEvent.Type != "complete"; i++ {
			noPickup()
			y = advance(y, scriptruntime.Continue())
		}
		assertYield(t, y, "complete", "")
		assertYield(t, startFamily(pickup.selector), "declined", "pass_trigger")
		state, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || !state.Character.StoryFlags[pickup.flag] {
			t.Fatal("missing saved pickup clue", e, state)
		}
		found := false
		for _, item := range state.Inventory {
			if item.Key == pickup.item {
				found = true
				if item.Quantity != 1 || item.Usable || item.Category != "key_item" {
					t.Fatal("wrong quest item", item)
				}
			}
		}
		if !found || state.Character.Yen != n.Character.Yen || state.Character.CurrentHP != n.Character.CurrentHP || state.Character.StoryTimeMs != n.Character.StoryTimeMs || state.Character.StoryFlags["story.s1.phoenix-mirror.completed"] {
			t.Fatal("pickup settled unrelated gameplay", state)
		}
	}
	leftSelector, rightSelector := importFamily("dojo-handguard-switch"), importFamily("dojo-sword-switch")
	familyFacts.ActorBounds["AKIR"]["s1.jhd0.handguard-switch"] = false
	familyFacts.ActorBounds["AKIR"]["s1.jhd0.sword-switch"] = true
	assertYield(t, startFamily(rightSelector), "declined", "pass_trigger")
	assertYield(t, startFamily(leftSelector), "declined", "pass_trigger")
	for _, sw := range []struct {
		selector          scriptcontent.TriggerSelector
		bounds, milestone string
	}{
		{leftSelector, "s1.jhd0.handguard-switch", "story.s1.dojo-handguard-switch.completed"},
		{rightSelector, "s1.jhd0.sword-switch", "story.s1.dojo-sword-switch.completed"},
	} {
		familyFacts.ActorBounds["AKIR"][sw.bounds] = true
		before, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil {
			t.Fatal(e)
		}
		choose := func() scriptevent.Yield {
			t.Helper()
			y := startFamily(sw.selector)
			assertYield(t, y, "line", "")
			y = advance(y, scriptruntime.Continue())
			assertYield(t, y, "options", "")
			return y
		}
		assertUnchanged := func() {
			t.Helper()
			after, e := db.CharacterState(ctx, account.ID, character.ID)
			if e != nil || after.Character.StoryFlags[sw.milestone] || fmt.Sprint(after.Inventory) != fmt.Sprint(before.Inventory) || after.Character.Yen != before.Character.Yen || after.Character.StoryTimeMs != before.Character.StoryTimeMs {
				t.Fatal("unfinished switch changed personal state", e, after)
			}
		}
		leave := choose()
		assertYield(t, advance(leave, scriptruntime.Select(leave.Options[1].ID)), "complete", "")
		assertUnchanged()
		cancelled := choose()
		cancelled = advance(cancelled, scriptruntime.Select(cancelled.Options[0].ID))
		cancelled = advance(cancelled, scriptruntime.Continue())
		assertYield(t, cancelled, "line", "")
		advance(cancelled, scriptruntime.Cancel())
		assertUnchanged()
		if _, e := engine.Advance(ctx, account.ID, character.ID, cancelled.RunID, scriptruntime.Continue()); e == nil {
			t.Fatal("stale switch acknowledgement accepted")
		}
		y := choose()
		y = advance(y, scriptruntime.Select(y.Options[0].ID))
		for i := 0; i < 8 && y.RuntimeEvent.Type != "complete"; i++ {
			assertUnchanged()
			y = advance(y, scriptruntime.Continue())
		}
		assertYield(t, y, "complete", "")
		after, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || !after.Character.StoryFlags[sw.milestone] || fmt.Sprint(after.Inventory) != fmt.Sprint(before.Inventory) || after.Character.Yen != before.Character.Yen || after.Character.CurrentHP != before.Character.CurrentHP || after.Character.StoryTimeMs != before.Character.StoryTimeMs || after.Character.StoryFlags["story.s1.phoenix-mirror.completed"] {
			t.Fatal("switch did not settle independently", e, after)
		}
		assertYield(t, startFamily(sw.selector), "declined", "pass_trigger")
	}
	descentSelector, returnSelector := importFamily("basement-descent"), importFamily("basement-return")
	// A declined enter route evaluates the other imported JHD0 candidate too.
	// Real world facts supply every area bound, including completed encounters.
	familyFacts.ActorBounds["AKIR"]["s1.jhd0.family-mirror-lead"] = false
	for _, trip := range []struct {
		selector                       scriptcontent.TriggerSelector
		bounds, destination, milestone string
	}{
		{descentSelector, "s1.jhd0.basement-descent", "s1.home.basement-entry", "story.s1.basement-visited"},
		{returnSelector, "s1.ydb1.basement-return", "s1.home.dojo-from-basement", "story.s1.basement-returned"},
	} {
		familyFacts.ActorBounds["AKIR"][trip.bounds] = false
		assertYield(t, startFamily(trip.selector), "declined", "pass_trigger")
		familyFacts.ActorBounds["AKIR"][trip.bounds] = true
		before, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil {
			t.Fatal(e)
		}
		unchanged := func() {
			t.Helper()
			after, e := db.CharacterState(ctx, account.ID, character.ID)
			if e != nil || after.Character.StoryFlags[trip.milestone] || after.Character.WorldID != before.Character.WorldID || after.Character.X != before.Character.X || after.Character.Z != before.Character.Z {
				t.Fatal("unfinished basement travel changed save", e, after)
			}
		}
		cancelled := startFamily(trip.selector)
		assertYield(t, cancelled, "command", "play_sequence")
		cancelled = advance(cancelled, scriptruntime.Continue())
		assertYield(t, cancelled, "line", "")
		advance(cancelled, scriptruntime.Cancel())
		unchanged()
		if _, e := engine.Advance(ctx, account.ID, character.ID, cancelled.RunID, scriptruntime.Continue()); e == nil {
			t.Fatal("stale basement travel acknowledged")
		}
		options := func() scriptevent.Yield {
			t.Helper()
			y := startFamily(trip.selector)
			for i := 0; i < 5 && y.RuntimeEvent.Type != "options"; i++ {
				y = advance(y, scriptruntime.Continue())
			}
			assertYield(t, y, "options", "")
			return y
		}
		leave := options()
		assertYield(t, advance(leave, scriptruntime.Select(leave.Options[1].ID)), "complete", "")
		unchanged()
		y := options()
		y = advance(y, scriptruntime.Select(y.Options[0].ID))
		for i := 0; i < 8 && y.RuntimeEvent.Type != "complete"; i++ {
			y = advance(y, scriptruntime.Continue())
		}
		assertYield(t, y, "complete", "")
		destination, e := scriptcontent.ResolveStoryDestination(trip.destination)
		if e != nil {
			t.Fatal(e)
		}
		after, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || !after.Character.StoryFlags[trip.milestone] || after.Character.WorldID != destination.WorldID || after.Character.X != destination.Position[0] || after.Character.Y != destination.Position[1] || after.Character.Z != destination.Position[2] || after.Character.Yaw != destination.Yaw || fmt.Sprint(after.Inventory) != fmt.Sprint(before.Inventory) || after.Character.Yen != before.Character.Yen || after.Character.StoryTimeMs != before.Character.StoryTimeMs || after.Character.StoryFlags["story.s1.phoenix-mirror.completed"] {
			t.Fatal("basement arrival was not atomic and independent", e, after)
		}
		// Its milestone is already saved, but a future visit must still work.
		repeat := options()
		assertYield(t, advance(repeat, scriptruntime.Select(repeat.Options[1].ID)), "complete", "")
	}
	otherSword, err := engine.Start(ctx, account.ID, unearned.ID, swordSelector, familyFacts)
	if err != nil {
		t.Fatal(err)
	}
	assertYield(t, otherSword, "declined", "pass_trigger")

	// Continue the genuinely earned mirror chain through ordinary object-use
	// routes. No client animation result is a substitute for an owned axe or
	// committed shelf/wall prerequisite.
	floor, shelf, axe := importFamily("basement-floor"), importFamily("basement-shelf"), importFamily("basement-axe")
	wall, mirror := importFamily("basement-wall"), importFamily("phoenix-mirror")
	familyFacts.ActorBounds["AKIR"]["s1.ydb1.shelf-search"] = true
	familyFacts.ActorBounds["AKIR"]["s1.ydb1.axe-search"] = true
	assertYield(t, startFamily(shelf), "declined", "pass_trigger")
	assertYield(t, startFamily(wall), "declined", "pass_trigger")
	assertYield(t, startFamily(mirror), "declined", "pass_trigger")
	for _, step := range []struct {
		selector   scriptcontent.TriggerSelector
		flag, item string
	}{
		{floor, "story.s1.basement-floor.completed", ""},
		{shelf, "story.s1.basement-shelf.completed", ""},
		{axe, "story.s1.basement-axe.completed", "basement_axe"},
		{wall, "story.s1.basement-wall.completed", ""},
		{mirror, "story.s1.phoenix-mirror.completed", "phoenix_mirror"},
	} {
		before, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil {
			t.Fatal(e)
		}
		unchanged := func() {
			t.Helper()
			after, e := db.CharacterState(ctx, account.ID, character.ID)
			if e != nil || after.Character.StoryFlags[step.flag] || fmt.Sprint(after.Inventory) != fmt.Sprint(before.Inventory) || after.Character.Yen != before.Character.Yen {
				t.Fatal("unfinished basement use settled", e, after)
			}
		}
		options := func() scriptevent.Yield {
			t.Helper()
			y := startFamily(step.selector)
			assertYield(t, y, "line", "")
			y = advance(y, scriptruntime.Continue())
			assertYield(t, y, "options", "")
			return y
		}
		leave := options()
		assertYield(t, advance(leave, scriptruntime.Select(leave.Options[1].ID)), "complete", "")
		unchanged()
		cancelled := options()
		cancelled = advance(cancelled, scriptruntime.Select(cancelled.Options[0].ID))
		assertYield(t, cancelled, "command", "play_sequence")
		cancelled = advance(cancelled, scriptruntime.Continue())
		assertYield(t, cancelled, "line", "")
		advance(cancelled, scriptruntime.Cancel())
		unchanged()
		if _, e := engine.Advance(ctx, account.ID, character.ID, cancelled.RunID, scriptruntime.Continue()); e == nil {
			t.Fatal("stale basement acknowledgement accepted")
		}
		y := options()
		y = advance(y, scriptruntime.Select(y.Options[0].ID))
		for i := 0; i < 8 && y.RuntimeEvent.Type != "complete"; i++ {
			unchanged()
			y = advance(y, scriptruntime.Continue())
		}
		assertYield(t, y, "complete", "")
		after, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || !after.Character.StoryFlags[step.flag] || after.Character.Yen != before.Character.Yen || after.Character.CurrentHP != before.Character.CurrentHP || after.Character.StoryTimeMs != before.Character.StoryTimeMs {
			t.Fatal("basement outcome not atomic", e, after)
		}
		if step.item != "" {
			found := false
			for _, item := range after.Inventory {
				if item.Key == step.item {
					found = true
					if item.Quantity != 1 || item.Usable {
						t.Fatal("wrong basement item", item)
					}
				}
			}
			if !found {
				t.Fatal("missing basement possession", step.item)
			}
		}
		assertYield(t, startFamily(step.selector), "declined", "pass_trigger")
		if step.selector.Object == "SHEF" {
			assertYield(t, startFamily(wall), "declined", "pass_trigger")
		}
		unearnedUse, e := engine.Start(ctx, account.ID, unearned.ID, step.selector, familyFacts)
		if e != nil {
			t.Fatal(e)
		}
		assertYield(t, unearnedUse, "declined", "pass_trigger")
	}
	// Continue from that earned mirror through Fuku, repeatable bus travel,
	// the same password protocol, recognized guard admission and a real QTE.
	returnFuku := importFamily("fuku-phoenix-mirror")
	returnBus := importFamily("harbor-bus-revisit")
	returnCall := importFamily("master-chen-return-call-harbor")
	homeCall, dobuitaCall := importFamily("master-chen-return-call-home"), importFamily("master-chen-return-call-dobuita")
	returnGate, mirrorMeeting := importFamily("old-district-revisit"), importFamily("master-chen-mirror")
	familyFacts.ActorBounds["AKIR"]["s1.jhd0.basement-descent"] = false
	familyFacts.ActorBounds["AKIR"]["s1.ms08.master-chen-plate"] = false
	for _, bound := range []string{"s1.jhd0.fuku-phoenix-mirror", "s1.d000.harbor-bus", "s1.mfsy.master-chen-return-phone", "s1.d000.master-chen-phone", "s1.jomo.master-chen-phone", "s1.mfsy.old-district-revisit", "s1.ms08.master-chen-mirror"} {
		familyFacts.ActorBounds["AKIR"][bound] = true
	}
	assertYield(t, startFamily(returnCall), "declined", "pass_trigger")
	assertYield(t, startFamily(returnGate), "declined", "pass_trigger")
	assertYield(t, startFamily(mirrorMeeting), "declined", "pass_trigger")
	// All these outcomes preserve the already owned mirror and shared economy.
	assertReturnUnchanged := func(flag string, beforeInventory string, beforeYen int64) {
		t.Helper()
		state, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || state.Character.StoryFlags[flag] || fmt.Sprint(state.Inventory) != beforeInventory || state.Character.Yen != beforeYen {
			t.Fatal("unfinished return event settled", e, state)
		}
	}
	drainReturn := func(y scriptevent.Yield, kind string) scriptevent.Yield {
		t.Helper()
		for i := 0; i < 80 && y.RuntimeEvent.Type != kind; i++ {
			if y.RuntimeEvent.Type != "command" && y.RuntimeEvent.Type != "line" {
				t.Fatal("unexpected return yield", y)
			}
			y = advance(y, scriptruntime.Continue())
		}
		if kind == "challenge" {
			assertYield(t, y, kind, "start_challenge")
		} else {
			assertYield(t, y, kind, "")
		}
		return y
	}
	for _, step := range []struct {
		selector scriptcontent.TriggerSelector
		flag     string
		repeat   bool
	}{
		{returnFuku, "story.s1.fuku-phoenix-mirror.completed", false},
		{returnBus, "story.s1.harbor-revisited", true},
	} {
		before, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil {
			t.Fatal(e)
		}
		opts := drainReturn(startFamily(step.selector), "options")
		assertYield(t, advance(opts, scriptruntime.Select(opts.Options[1].ID)), "complete", "")
		assertReturnUnchanged(step.flag, fmt.Sprint(before.Inventory), before.Character.Yen)
		opts = drainReturn(startFamily(step.selector), "options")
		cancelled := advance(opts, scriptruntime.Select(opts.Options[0].ID))
		assertYield(t, cancelled, "command", "start_activity")
		advance(cancelled, scriptruntime.Cancel())
		assertReturnUnchanged(step.flag, fmt.Sprint(before.Inventory), before.Character.Yen)
		if _, e := engine.Advance(ctx, account.ID, character.ID, cancelled.RunID, scriptruntime.Continue()); e == nil {
			t.Fatal("stale return movie acknowledgement accepted")
		}
		opts = drainReturn(startFamily(step.selector), "options")
		y := advance(opts, scriptruntime.Select(opts.Options[0].ID))
		y = drainReturn(y, "complete")
		state, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || !state.Character.StoryFlags[step.flag] || fmt.Sprint(state.Inventory) != fmt.Sprint(before.Inventory) || state.Character.Yen != before.Character.Yen || state.Character.StoryTimeMs != before.Character.StoryTimeMs {
			t.Fatal("return event changed possessions/calendar", e, state)
		}
		if step.repeat {
			again := drainReturn(startFamily(step.selector), "options")
			advance(again, scriptruntime.Select(again.Options[1].ID))
		} else {
			assertYield(t, startFamily(step.selector), "declined", "pass_trigger")
		}
	}
	callBefore, e := db.CharacterState(ctx, account.ID, character.ID)
	if e != nil {
		t.Fatal(e)
	}
	callOpts := drainReturn(startFamily(returnCall), "options")
	call := advance(callOpts, scriptruntime.Select(callOpts.Options[0].ID))
	call = drainReturn(call, "options")
	call = advance(call, scriptruntime.Select(call.Options[1].ID))
	call = drainReturn(call, "options")
	advance(call, scriptruntime.Select(call.Options[1].ID))
	assertReturnUnchanged("story.s1.master-chen-return-call.completed", fmt.Sprint(callBefore.Inventory), callBefore.Character.Yen)
	callOpts = drainReturn(startFamily(returnCall), "options")
	call = advance(callOpts, scriptruntime.Select(callOpts.Options[0].ID))
	for i := 0; i < 2; i++ {
		call = drainReturn(call, "options")
		call = advance(call, scriptruntime.Select(call.Options[0].ID))
	}
	call = drainReturn(call, "complete")
	assertYield(t, startFamily(homeCall), "declined", "pass_trigger")
	assertYield(t, startFamily(dobuitaCall), "declined", "pass_trigger")
	gateOpts := drainReturn(startFamily(returnGate), "options")
	gate := advance(gateOpts, scriptruntime.Select(gateOpts.Options[0].ID))
	drainReturn(gate, "complete")
	gateAgain := drainReturn(startFamily(returnGate), "options")
	advance(gateAgain, scriptruntime.Select(gateAgain.Options[1].ID))
	meetingBefore, e := db.CharacterState(ctx, account.ID, character.ID)
	if e != nil {
		t.Fatal(e)
	}
	meetingUnchanged := func() {
		assertReturnUnchanged("story.s1.master-chen-mirror.completed", fmt.Sprint(meetingBefore.Inventory), meetingBefore.Character.Yen)
	}
	meetingChoices := drainReturn(startFamily(mirrorMeeting), "options")
	advance(meetingChoices, scriptruntime.Select(meetingChoices.Options[1].ID))
	meetingUnchanged()
	beginMeeting := func() scriptevent.Yield {
		opts := drainReturn(startFamily(mirrorMeeting), "options")
		return advance(opts, scriptruntime.Select(opts.Options[0].ID))
	}
	for stop := 0; stop < 5; stop++ {
		y := beginMeeting()
		for i := 0; i < stop; i++ {
			y = advance(y, scriptruntime.Continue())
		}
		advance(y, scriptruntime.Cancel())
		meetingUnchanged()
	}
	wrong := drainReturn(beginMeeting(), "challenge")
	wrong = advance(wrong, scriptruntime.Input{Type: "challengeReady", ChallengeToken: wrong.Challenge.Token})
	wrong = advance(wrong, scriptruntime.Input{Type: "challengeResult", ChallengeToken: wrong.Challenge.Token, ChallengeOutcome: "failure"})
	wrong = drainReturn(wrong, "options")
	advance(wrong, scriptruntime.Select(wrong.Options[1].ID))
	meetingUnchanged()
	win := drainReturn(beginMeeting(), "challenge")
	win = advance(win, scriptruntime.Input{Type: "challengeReady", ChallengeToken: win.Challenge.Token})
	win = advance(win, scriptruntime.Input{Type: "challengeResult", ChallengeToken: win.Challenge.Token, ChallengeOutcome: "success"})
	meetingUnchanged()
	win = drainReturn(win, "complete")
	meetingAfter, e := db.CharacterState(ctx, account.ID, character.ID)
	if e != nil || !meetingAfter.Character.StoryFlags["notebook.s1.hong-kong"] || !meetingAfter.Character.StoryFlags["notebook.s1.mirrors-legend"] || fmt.Sprint(meetingAfter.Inventory) != fmt.Sprint(meetingBefore.Inventory) || meetingAfter.Character.Yen != meetingBefore.Character.Yen || meetingAfter.Character.StoryTimeMs != meetingBefore.Character.StoryTimeMs {
		t.Fatal("mirror meeting outcome not atomic", e, meetingAfter)
	}
	assertYield(t, startFamily(mirrorMeeting), "declined", "pass_trigger")
	otherMeeting, e := engine.Start(ctx, account.ID, unearned.ID, mirrorMeeting, familyFacts)
	if e != nil {
		t.Fatal(e)
	}
	assertYield(t, otherMeeting, "declined", "pass_trigger")
	// Home continuation starts from the genuinely earned second meeting. The
	// dream and bank presentation share one currency/calendar/location receipt.
	homeUpdate := importFamily("post-chen-home")
	savings := importFamily("hong-kong-savings")
	advice := importFamily("fuku-travel-advice")
	familyFacts.ActorBounds["AKIR"]["s1.jomo.ine-family-crest"] = false
	for _, key := range []string{"s1.jomo.post-chen-home", "s1.jomo.hong-kong-savings", "s1.jomo.fuku-travel-advice"} {
		familyFacts.ActorBounds["AKIR"][key] = false
	}
	assertYield(t, startFamily(homeUpdate), "declined", "pass_trigger")
	assertYield(t, startFamily(savings), "declined", "pass_trigger")
	familyFacts.ActorBounds["AKIR"]["s1.jomo.post-chen-home"] = true
	homeOptions := drainReturn(startFamily(homeUpdate), "options")
	advance(homeOptions, scriptruntime.Select(homeOptions.Options[1].ID))
	assertReturnUnchanged("story.s1.post-chen-home.completed", fmt.Sprint(meetingAfter.Inventory), meetingAfter.Character.Yen)
	homeOptions = drainReturn(startFamily(homeUpdate), "options")
	homeLive := advance(homeOptions, scriptruntime.Select(homeOptions.Options[0].ID))
	advance(homeLive, scriptruntime.Cancel())
	assertReturnUnchanged("story.s1.post-chen-home.completed", fmt.Sprint(meetingAfter.Inventory), meetingAfter.Character.Yen)
	homeOptions = drainReturn(startFamily(homeUpdate), "options")
	drainReturn(advance(homeOptions, scriptruntime.Select(homeOptions.Options[0].ID)), "complete")
	familyFacts.ActorBounds["AKIR"]["s1.jomo.post-chen-home"] = false
	familyFacts.ActorBounds["AKIR"]["s1.jomo.hong-kong-savings"] = true
	beforeSavings, e := db.CharacterState(ctx, account.ID, character.ID)
	if e != nil {
		t.Fatal(e)
	}
	// Real event starts receive the authoritative personal calendar. Derive
	// these facts from the earned save instead of inventing a future date.
	savingsClock := time.UnixMilli(beforeSavings.Character.StoryTimeMs).UTC()
	savingsDate := scriptevent.CalendarDate{Year: savingsClock.Year(), Month: int(savingsClock.Month()), Day: savingsClock.Day()}
	savingsHour := float64(savingsClock.Hour()) + float64(savingsClock.Minute())/60
	familyFacts.GameDate, familyFacts.GameHour = &savingsDate, &savingsHour
	bankUnchanged := func() {
		t.Helper()
		state, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || state.Character.StoryFlags["story.s1.hong-kong-savings.completed"] || state.Character.StoryFlags["story.s1.mirror-dream.completed"] || state.Character.Yen != beforeSavings.Character.Yen || state.Character.StoryTimeMs != beforeSavings.Character.StoryTimeMs || state.Character.WorldID != beforeSavings.Character.WorldID || fmt.Sprint(state.Inventory) != fmt.Sprint(beforeSavings.Inventory) {
			t.Fatal("unfinished dream/bank changed durable state", e, state)
		}
	}
	bankOptions := drainReturn(startFamily(savings), "options")
	advance(bankOptions, scriptruntime.Select(bankOptions.Options[1].ID))
	bankUnchanged()
	for stop := 0; stop < 2; stop++ {
		bankOptions = drainReturn(startFamily(savings), "options")
		live := advance(bankOptions, scriptruntime.Select(bankOptions.Options[0].ID))
		for i := 0; i < stop; i++ {
			live = advance(live, scriptruntime.Continue())
		}
		assertYield(t, live, "command", "start_activity")
		bankUnchanged()
		advance(live, scriptruntime.Cancel())
		bankUnchanged()
		if _, e := engine.Advance(ctx, account.ID, character.ID, live.RunID, scriptruntime.Continue()); e == nil {
			t.Fatal("stale bank movie acknowledgement accepted")
		}
	}
	bankOptions = drainReturn(startFamily(savings), "options")
	drainReturn(advance(bankOptions, scriptruntime.Select(bankOptions.Options[0].ID)), "complete")
	paid, e := db.CharacterState(ctx, account.ID, character.ID)
	current := time.UnixMilli(beforeSavings.Character.StoryTimeMs).UTC()
	wantMorning := time.Date(current.Year(), current.Month(), current.Day()+1, 8, 30, 0, 0, time.UTC).UnixMilli()
	if e != nil || !paid.Character.StoryFlags["story.s1.mirror-dream.completed"] || !paid.Character.StoryFlags["notebook.s1.bank-savings"] || paid.Character.Yen != beforeSavings.Character.Yen+36502 || paid.Character.StoryTimeMs != wantMorning || paid.Character.WorldID != "interior" || fmt.Sprint(paid.Inventory) != fmt.Sprint(beforeSavings.Inventory) {
		t.Fatal("bank funds/calendar/location not atomic", e, paid)
	}
	assertYield(t, startFamily(savings), "declined", "pass_trigger")
	familyFacts.ActorBounds["AKIR"]["s1.jomo.hong-kong-savings"] = false
	familyFacts.ActorBounds["AKIR"]["s1.jomo.fuku-travel-advice"] = true
	adviceOptions := drainReturn(startFamily(advice), "options")
	advance(adviceOptions, scriptruntime.Select(adviceOptions.Options[1].ID))
	assertReturnUnchanged("story.s1.fuku-travel-advice.completed", fmt.Sprint(paid.Inventory), paid.Character.Yen)
	adviceOptions = drainReturn(startFamily(advice), "options")
	adviceLive := advance(adviceOptions, scriptruntime.Select(adviceOptions.Options[0].ID))
	advance(adviceLive, scriptruntime.Cancel())
	adviceOptions = drainReturn(startFamily(advice), "options")
	drainReturn(advance(adviceOptions, scriptruntime.Select(adviceOptions.Options[0].ID)), "complete")
	afterAdvice, e := db.CharacterState(ctx, account.ID, character.ID)
	if e != nil || !afterAdvice.Character.StoryFlags["notebook.s1.travel-agencies"] || afterAdvice.Character.Yen != paid.Character.Yen || afterAdvice.Character.StoryTimeMs != paid.Character.StoryTimeMs {
		t.Fatal("advice changed funds/calendar or missed its clue", e, afterAdvice)
	}
	assertYield(t, startFamily(advice), "declined", "pass_trigger")
	unearnedBank, e := engine.Start(ctx, account.ID, unearned.ID, savings, familyFacts)
	if e != nil {
		t.Fatal(e)
	}
	assertYield(t, unearnedBank, "declined", "pass_trigger")
	// Either independent quote unlocks help; do not require both shops. All
	// three events use the same atomic settlement as earlier story rewards.
	global, asia, funds := importFamily("global-airfare"), importFamily("asia-airfare"), importFamily("fuku-travel-funds")
	familyFacts.ActorBounds["AKIR"]["s1.jomo.fuku-travel-funds"] = true
	for _, key := range []string{"s1.dski.global-airfare", "s1.daza.asia-airfare"} {
		familyFacts.ActorBounds["AKIR"][key] = false
	}
	assertYield(t, startFamily(funds), "declined", "pass_trigger")
	quote := func(selector scriptcontent.TriggerSelector, bound, flag, item string, opening float64) {
		t.Helper()
		familyFacts.ActorBounds["AKIR"]["s1.jomo.fuku-travel-advice"] = false
		familyFacts.ActorBounds["AKIR"]["s1.jomo.fuku-travel-funds"] = false
		familyFacts.ActorBounds["AKIR"][bound] = true
		familyFacts.GameHour = &opening
		before, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil {
			t.Fatal(e)
		}
		for _, closed := range []float64{opening - .01, 20} {
			familyFacts.GameHour = &closed
			assertYield(t, startFamily(selector), "declined", "pass_trigger")
		}
		familyFacts.GameHour = &opening
		choices := drainReturn(startFamily(selector), "options")
		advance(choices, scriptruntime.Select(choices.Options[1].ID))
		assertReturnUnchanged(flag, fmt.Sprint(before.Inventory), before.Character.Yen)
		choices = drainReturn(startFamily(selector), "options")
		live := advance(choices, scriptruntime.Select(choices.Options[0].ID))
		assertYield(t, live, "command", "start_activity")
		advance(live, scriptruntime.Cancel())
		assertReturnUnchanged(flag, fmt.Sprint(before.Inventory), before.Character.Yen)
		if _, e := engine.Advance(ctx, account.ID, character.ID, live.RunID, scriptruntime.Continue()); e == nil {
			t.Fatal("stale quote acknowledgement accepted")
		}
		choices = drainReturn(startFamily(selector), "options")
		drainReturn(advance(choices, scriptruntime.Select(choices.Options[0].ID)), "complete")
		after, e := db.CharacterState(ctx, account.ID, character.ID)
		if e != nil || !after.Character.StoryFlags[flag] || !after.Character.StoryFlags["story.s1.airfare-quoted"] || after.Character.Yen != before.Character.Yen || after.Character.StoryTimeMs != before.Character.StoryTimeMs {
			t.Fatal("quote did not settle independently", e, after)
		}
		count := 0
		for _, entry := range after.Inventory {
			if entry.Key == item {
				count += entry.Quantity
			}
		}
		if count != 1 {
			t.Fatal("wrong flyer ownership", item, count)
		}
		assertYield(t, startFamily(selector), "declined", "pass_trigger")
		other, e := engine.Start(ctx, account.ID, unearned.ID, selector, familyFacts)
		if e != nil {
			t.Fatal(e)
		}
		assertYield(t, other, "declined", "pass_trigger")
		familyFacts.ActorBounds["AKIR"][bound] = false
	}
	quote(global, "s1.dski.global-airfare", "story.s1.global-airfare.completed", "hong_kong_flyer", 9)
	familyFacts.ActorBounds["AKIR"]["s1.jomo.fuku-travel-advice"] = true
	familyFacts.ActorBounds["AKIR"]["s1.jomo.fuku-travel-funds"] = true
	beforeFunds, e := db.CharacterState(ctx, account.ID, character.ID)
	if e != nil {
		t.Fatal(e)
	}
	if beforeFunds.Character.StoryFlags["story.s1.asia-airfare.completed"] {
		t.Fatal("test incorrectly requires both shops")
	}
	fundOptions := drainReturn(startFamily(funds), "options")
	advance(fundOptions, scriptruntime.Select(fundOptions.Options[1].ID))
	assertReturnUnchanged("story.s1.fuku-travel-funds.completed", fmt.Sprint(beforeFunds.Inventory), beforeFunds.Character.Yen)
	fundOptions = drainReturn(startFamily(funds), "options")
	fundLive := advance(fundOptions, scriptruntime.Select(fundOptions.Options[0].ID))
	advance(fundLive, scriptruntime.Cancel())
	assertReturnUnchanged("story.s1.fuku-travel-funds.completed", fmt.Sprint(beforeFunds.Inventory), beforeFunds.Character.Yen)
	fundOptions = drainReturn(startFamily(funds), "options")
	drainReturn(advance(fundOptions, scriptruntime.Select(fundOptions.Options[0].ID)), "complete")
	afterFunds, e := db.CharacterState(ctx, account.ID, character.ID)
	if e != nil || !afterFunds.Character.StoryFlags["notebook.s1.fuku-travel-funds"] || afterFunds.Character.Yen != beforeFunds.Character.Yen+39634 || afterFunds.Character.StoryTimeMs != beforeFunds.Character.StoryTimeMs || fmt.Sprint(afterFunds.Inventory) != fmt.Sprint(beforeFunds.Inventory) {
		t.Fatal("contribution not atomic", e, afterFunds)
	}
	assertYield(t, startFamily(funds), "declined", "pass_trigger")
	quote(asia, "s1.daza.asia-airfare", "story.s1.asia-airfare.completed", "bargain_flyer", 10)
	boatLead, globalBoat := importFamily("nozomi-boat-lead"), importFamily("global-boat")
	purchase, collection := importFamily("boat-ticket-purchase"), importFamily("boat-ticket-collection")
	for _, key := range []string{"s1.dski.global-boat", "s1.daza.boat-ticket-purchase", "s1.daza.boat-ticket-collection"} {
		familyFacts.ActorBounds["AKIR"][key] = false
	}
	familyFacts.ActorPresence = map[string]bool{"HRSK": false}
	assertYield(t, startFamily(boatLead), "declined", "pass_trigger")
	familyFacts.ActorPresence["HRSK"] = true
	lead := startFamily(boatLead)
	advance(lead, scriptruntime.Cancel())
	beforeBoat, e := db.CharacterState(ctx, account.ID, character.ID)
	if e != nil {
		t.Fatal(e)
	}
	if beforeBoat.Character.StoryFlags["story.s1.nozomi-boat-lead.completed"] {
		t.Fatal("cancelled clue settled")
	}
	drainReturn(startFamily(boatLead), "complete")
	assertYield(t, startFamily(boatLead), "declined", "pass_trigger")
	familyFacts.ActorBounds["AKIR"]["s1.dski.global-boat"] = true
	opt := drainReturn(startFamily(globalBoat), "options")
	advance(opt, scriptruntime.Select(opt.Options[1].ID))
	opt = drainReturn(startFamily(globalBoat), "options")
	live := advance(opt, scriptruntime.Select(opt.Options[0].ID))
	advance(live, scriptruntime.Cancel())
	assertReturnUnchanged("story.s1.global-boat.completed", fmt.Sprint(beforeBoat.Inventory), beforeBoat.Character.Yen)
	opt = drainReturn(startFamily(globalBoat), "options")
	drainReturn(advance(opt, scriptruntime.Select(opt.Options[0].ID)), "complete")
	familyFacts.ActorBounds["AKIR"]["s1.dski.global-boat"] = false
	familyFacts.ActorBounds["AKIR"]["s1.daza.boat-ticket-purchase"] = true
	familyFacts.ActorBounds["AKIR"]["s1.daza.boat-ticket-collection"] = true
	// An eligible lower-priority purchase otherwise handles the same enter
	// selector after collection declines. Isolate the pre-purchase collection.
	familyFacts.ActorBounds["AKIR"]["s1.daza.boat-ticket-purchase"] = false
	assertYield(t, startFamily(collection), "declined", "pass_trigger")
	familyFacts.ActorBounds["AKIR"]["s1.daza.boat-ticket-purchase"] = true
	// Advance the authoritative fixture clock, not a future progress flag.
	payClock := time.UnixMilli(beforeBoat.Character.StoryTimeMs).UTC()
	payClock = time.Date(payClock.Year(), payClock.Month(), payClock.Day(), 10, 0, 0, 0, time.UTC)
	if _, e := db.DB().ExecContext(ctx, "UPDATE characters SET story_time_ms=$2,yen=68999 WHERE id=$1", character.ID, payClock.UnixMilli()); e != nil {
		t.Fatal(e)
	}
	payDate := scriptevent.CalendarDate{Year: payClock.Year(), Month: int(payClock.Month()), Day: payClock.Day()}
	payHour := 10.0
	familyFacts.GameDate, familyFacts.GameHour = &payDate, &payHour
	opt = drainReturn(startFamily(purchase), "options")
	drainReturn(advance(opt, scriptruntime.Select(opt.Options[0].ID)), "complete")
	assertReturnUnchanged("story.s1.boat-ticket-purchase.completed", fmt.Sprint(beforeBoat.Inventory), 68999)
	if _, e := db.DB().ExecContext(ctx, "UPDATE characters SET yen=$2 WHERE id=$1", character.ID, beforeBoat.Character.Yen); e != nil {
		t.Fatal(e)
	}
	opt = drainReturn(startFamily(purchase), "options")
	advance(opt, scriptruntime.Select(opt.Options[1].ID))
	opt = drainReturn(startFamily(purchase), "options")
	live = advance(opt, scriptruntime.Select(opt.Options[0].ID))
	advance(live, scriptruntime.Cancel())
	assertReturnUnchanged("story.s1.boat-ticket-purchase.completed", fmt.Sprint(beforeBoat.Inventory), beforeBoat.Character.Yen)
	if _, e := engine.Advance(ctx, account.ID, character.ID, live.RunID, scriptruntime.Continue()); e == nil {
		t.Fatal("stale payment acknowledgement accepted")
	}
	opt = drainReturn(startFamily(purchase), "options")
	drainReturn(advance(opt, scriptruntime.Select(opt.Options[0].ID)), "complete")
	paidTicket, e := db.CharacterState(ctx, account.ID, character.ID)
	if e != nil {
		t.Fatal(e)
	}
	var paidMinute float64
	e = db.DB().QueryRowContext(ctx, "SELECT value FROM character_story_progress WHERE character_id=$1 AND key='story.s1.boat-ticket.paid-minute'", character.ID).Scan(&paidMinute)
	if e != nil || paidTicket.Character.Yen != beforeBoat.Character.Yen-69000 || !paidTicket.Character.StoryFlags["notebook.s1.boat-ticket-purchase"] || paidMinute != float64(payClock.Unix()/60) || fmt.Sprint(paidTicket.Inventory) != fmt.Sprint(beforeBoat.Inventory) {
		t.Fatal("payment/minute/notebook not atomic", e, paidTicket, paidMinute)
	}
	assertYield(t, startFamily(purchase), "declined", "pass_trigger")
	for _, minutes := range []int{0, 239} {
		payHour = 10 + float64(minutes)/60
		assertYield(t, startFamily(collection), "declined", "pass_trigger")
	}
	payHour = 14
	opt = drainReturn(startFamily(collection), "options")
	advance(opt, scriptruntime.Select(opt.Options[1].ID))
	opt = drainReturn(startFamily(collection), "options")
	live = advance(opt, scriptruntime.Select(opt.Options[0].ID))
	advance(live, scriptruntime.Cancel())
	assertReturnUnchanged("story.s1.boat-ticket-collection.completed", fmt.Sprint(paidTicket.Inventory), paidTicket.Character.Yen)
	opt = drainReturn(startFamily(collection), "options")
	drainReturn(advance(opt, scriptruntime.Select(opt.Options[0].ID)), "complete")
	collected, e := db.CharacterState(ctx, account.ID, character.ID)
	if e != nil || !collected.Character.StoryFlags["notebook.s1.jimmy-promise"] || collected.Character.Yen != paidTicket.Character.Yen || fmt.Sprint(collected.Inventory) != fmt.Sprint(paidTicket.Inventory) {
		t.Fatal("Jimmy promise changed money/items", e, collected)
	}
	assertYield(t, startFamily(collection), "declined", "pass_trigger")
}
