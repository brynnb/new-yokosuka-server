package scriptevent

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
)

func resolveStoryWorldBoundsQuery(facts map[string]map[string]bool, actor, bounds string) (scriptruntime.Value, error) {
	state := eventState{facts: WorldFacts{ActorBounds: facts}}
	return state.resolveQuery(scriptruntime.Event{
		Name: "actor_in_bounds",
		Arguments: []scriptcontent.CompiledArgument{
			{Type: "string", Value: &actor},
			{Type: "string", Value: &bounds},
		},
	})
}

func TestStoryWorldBoundsKeepSiblingWorldFactsKnown(t *testing.T) {
	for _, tc := range []struct {
		name, world, area string
		position          [3]float64
		want              map[string]bool
	}{
		{
			name: "controllable_motorcycle_road", world: "nbik", area: "NBIK",
			position: [3]float64{18, 0, -66},
			want:     map[string]bool{"s1.nbik.nozomi-ride": true, "s1.nbik.nozomi-home": false},
		},
		{
			name: "cinematic_motorcycle_road", world: "nbik-home", area: "NBIK",
			position: [3]float64{18, 0, -66},
			want:     map[string]bool{"s1.nbik.nozomi-ride": false, "s1.nbik.nozomi-home": true},
		},
		{
			name: "forklift_practice", world: "ma00", area: "MA00",
			position: [3]float64{63, 0, 99},
			want:     map[string]bool{"s1.ma00.workday-one-race": false},
		},
		{
			name: "forklift_race", world: "ma00race", area: "MA00",
			position: [3]float64{63, 0, 99},
			want:     map[string]bool{"s1.ma00.workday-one-race": true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			facts := AuthoritativeActorBounds(tc.world, tc.area, "AKIR", tc.position[0], tc.position[1], tc.position[2], 0)
			for bounds, want := range tc.want {
				got, known := facts["AKIR"][bounds]
				if !known || got != want {
					t.Fatalf("%s in %s: value=%v known=%v, want value=%v known=true", bounds, tc.world, got, known, want)
				}
				value, err := resolveStoryWorldBoundsQuery(facts, "AKIR", bounds)
				if err != nil || value.Type != "bool" || value.Value != strconv.FormatBool(want) {
					t.Fatalf("authoritative query %s in %s: value=%+v error=%v", bounds, tc.world, value, err)
				}
			}
		})
	}
}

func TestStoryWorldBoundsRejectUnregisteredQueries(t *testing.T) {
	for _, tc := range []struct {
		name, area, actor, queryActor, bounds string
		emptyFacts                            bool
	}{
		{name: "unknown_region", area: "NBIK", actor: "AKIR", queryActor: "AKIR", bounds: "s1.nbik.unregistered"},
		{name: "other_area_region", area: "NBIK", actor: "AKIR", queryActor: "AKIR", bounds: "s1.jomo.first-allowance.hall"},
		{name: "unknown_area", area: "UNREGISTERED", actor: "AKIR", queryActor: "AKIR", bounds: "s1.nbik.nozomi-ride", emptyFacts: true},
		{name: "unknown_authoritative_actor", area: "NBIK", actor: "UNREGISTERED", queryActor: "UNREGISTERED", bounds: "s1.nbik.nozomi-ride", emptyFacts: true},
		{name: "unknown_query_actor", area: "NBIK", actor: "AKIR", queryActor: "UNREGISTERED", bounds: "s1.nbik.nozomi-ride"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			facts := AuthoritativeActorBounds("nbik", tc.area, tc.actor, 18, 0, -66, 0)
			if tc.emptyFacts && len(facts) != 0 {
				t.Fatalf("unknown scope supplied authoritative facts: %+v", facts)
			}
			if _, known := facts[tc.queryActor][tc.bounds]; known {
				t.Fatalf("unregistered query became a known bounds fact: %s/%s", tc.queryActor, tc.bounds)
			}
			_, err := resolveStoryWorldBoundsQuery(facts, tc.queryActor, tc.bounds)
			if err == nil || !strings.Contains(err.Error(), "were not supplied by the authoritative world") {
				t.Fatalf("missing authoritative bounds were not rejected: %v", err)
			}
		})
	}
}

func TestStoryWorldBoundsRejectNonfiniteTransforms(t *testing.T) {
	for axis, name := range []string{"x", "y", "z", "yaw"} {
		for _, invalid := range []struct {
			name  string
			value float64
		}{{"nan", math.NaN()}, {"positive_infinity", math.Inf(1)}, {"negative_infinity", math.Inf(-1)}} {
			t.Run(name+"/"+invalid.name, func(t *testing.T) {
				pose := [4]float64{18, 0, -66, 0}
				pose[axis] = invalid.value
				facts := AuthoritativeActorBounds("nbik", "NBIK", "AKIR", pose[0], pose[1], pose[2], pose[3])
				if len(facts) != 0 {
					t.Fatalf("nonfinite %s supplied authoritative facts: %+v", name, facts)
				}
				if _, err := resolveStoryWorldBoundsQuery(facts, "AKIR", "s1.nbik.nozomi-ride"); err == nil {
					t.Fatal("nonfinite transform silently answered a bounds query")
				}
			})
		}
	}
}
