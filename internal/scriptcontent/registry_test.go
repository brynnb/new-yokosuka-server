package scriptcontent

import (
	"encoding/json"
	"testing"
)

func TestStoryDestinationAuthorityRejectsMalformedCatalogs(t *testing.T) {
	valid := StoryDestination{ID: "s1.home.example", WorldID: "ydb1", Area: "YDB1", Scene: 2}
	encode := func(schema string, rows []StoryDestination) []byte {
		b, e := json.Marshal(map[string]any{"schema": schema, "destinations": rows})
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	if _, err := parseStoryDestinations(encode("new-yokosuka-story-travel-v1", []StoryDestination{valid})); err != nil {
		t.Fatal(err)
	}
	cases := [][]StoryDestination{{}, {valid, valid}}
	for _, change := range []func(*StoryDestination){
		func(d *StoryDestination) { d.ID = "browser-selected" },
		func(d *StoryDestination) { d.Area = "bad-area" },
		func(d *StoryDestination) { d.WorldID = "" },
		func(d *StoryDestination) { d.Scene = 0 },
		func(d *StoryDestination) { d.Position[0] = 1_000_001 },
	} {
		d := valid
		change(&d)
		cases = append(cases, []StoryDestination{d})
	}
	other := valid
	other.ID = "s1.home.other"
	other.Area = "JOMO"
	cases = append(cases, []StoryDestination{valid, other})
	for _, rows := range cases {
		if _, err := parseStoryDestinations(encode("new-yokosuka-story-travel-v1", rows)); err == nil {
			t.Fatalf("malformed destination accepted: %#v", rows)
		}
	}
	if _, err := parseStoryDestinations(encode("unknown", []StoryDestination{valid})); err == nil {
		t.Fatal("unversioned authority accepted")
	}
}

func TestCommandRegistryIsPinnedAndInternallyConsistent(t *testing.T) {
	registry, err := Registry()
	if err != nil {
		t.Fatal(err)
	}
	if registry.Version != YarnCommandSchemaVersion || len(registry.Entries) < 20 {
		t.Fatalf("unexpected registry: %#v", registry)
	}
	want := map[string]string{
		"flag_set":              "function",
		"game_date_on_or_after": "function",
		"start_camera":          "command",
		"play_player_motion":    "command",
		"play_sequence":         "command",
		"pass_trigger":          "command",
		"start_activity":        "command",
		"complete":              "command",
	}
	for _, entry := range registry.Entries {
		if kind, ok := want[entry.Name]; ok {
			if entry.Kind != kind {
				t.Fatalf("%s kind = %s, want %s", entry.Name, entry.Kind, kind)
			}
			delete(want, entry.Name)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing representative entries: %#v", want)
	}
	for _, unsupported := range []string{
		"face_actor", "move_actor", "play_actor_motion", "play_sound",
		"play_music", "stop_music", "set_object_state", "attach_prop",
		"detach_prop", "transition_room", "run_script", "actor_state",
		"object_exists", "activity_result",
	} {
		for _, entry := range registry.Entries {
			if entry.Name == unsupported {
				t.Fatalf("unimplemented command %q remains authorable", unsupported)
			}
		}
	}
}
