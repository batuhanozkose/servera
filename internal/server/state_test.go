package server

import (
	"testing"

	"github.com/google/uuid"
)

// Every mix of what serves, what ended last and what is on its way, and the one answer to it.
func TestServiceState(t *testing.T) {
	for name, c := range map[string]struct {
		in     stateInput
		want   ServiceState
		serves bool
		status string // for apps from before the state
	}{
		"never deployed":                    {stateInput{}, ServiceState{Is: "none"}, false, ""},
		"first build":                       {stateInput{doing: StatusBuilding}, ServiceState{Is: "none", Doing: "building"}, false, "building"},
		"first pull of an image":            {stateInput{doing: StatusBuilding, image: true}, ServiceState{Is: "none", Doing: "deploying"}, false, "deploying"},
		"an image waits its turn":           {stateInput{doing: StatusQueued, image: true}, ServiceState{Is: "none", Doing: "queued"}, false, "queued"},
		"online":                            {stateInput{live: true, settled: StatusActive}, ServiceState{Is: "online"}, true, "active"},
		"online, last deployment failed":    {stateInput{live: true, settled: StatusFailed}, ServiceState{Is: "online", LastFailed: true}, true, "active"},
		"online, last one held back":        {stateInput{live: true, settled: StatusFailed, held: true}, ServiceState{Is: "online", LastFailed: true, LastHeld: true}, true, "active"},
		"online, the next one builds":       {stateInput{live: true, settled: StatusActive, doing: StatusQueued}, ServiceState{Is: "online", Doing: "queued"}, true, "queued"},
		"online, failed, tried again":       {stateInput{live: true, settled: StatusFailed, doing: StatusDeploying}, ServiceState{Is: "online", Doing: "deploying", LastFailed: true}, true, "deploying"},
		"first deploy failed":               {stateInput{settled: StatusFailed}, ServiceState{Is: "down"}, false, "failed"},
		"crashed":                           {stateInput{settled: StatusCrashed}, ServiceState{Is: "down"}, false, "failed"},
		"crashed, a fix builds":             {stateInput{settled: StatusCrashed, doing: StatusBuilding}, ServiceState{Is: "down", Doing: "building"}, false, "building"},
		"stopped":                           {stateInput{settled: StatusRemoved}, ServiceState{Is: "stopped"}, false, "removed"},
		"scheduled":                         {stateInput{live: true, settled: StatusActive, cron: true}, ServiceState{Is: "scheduled"}, true, "active"},
		"a job that never went live":        {stateInput{settled: StatusFailed, cron: true}, ServiceState{Is: "down"}, false, "failed"},
		"asleep":                            {stateInput{live: true, settled: StatusActive, asleep: true}, ServiceState{Is: "asleep"}, true, "active"},
		"idle":                              {stateInput{live: true, settled: StatusActive, idle: true}, ServiceState{Is: "idle"}, true, "active"},
		"its server is away":                {stateInput{live: true, settled: StatusActive, lost: true}, ServiceState{Is: "unknown"}, false, "active"},
		"its server is away, and it failed": {stateInput{live: true, settled: StatusFailed, lost: true}, ServiceState{Is: "unknown", LastFailed: true}, false, "active"},
	} {
		t.Run(name, func(t *testing.T) {
			got := serviceState(c.in)
			if got != c.want {
				t.Errorf("state %+v, want %+v", got, c.want)
			}
			if got.serves() != c.serves || got.status() != c.status {
				t.Errorf("serves %v, status %q; want %v, %q", got.serves(), got.status(), c.serves, c.status)
			}
		})
	}
}

func TestFirstSentence(t *testing.T) {
	for in, want := range map[string]string{
		"":                                      "",
		"The build failed. See its logs.":       "The build failed",
		"exit code 1\nnpm ERR! missing script":  "exit code 1",
		"node 22.4 is not available":            "node 22.4 is not available",
		"  It did not listen on port 3000.  \n": "It did not listen on port 3000",
	} {
		if got := firstSentence(in); got != want {
			t.Errorf("firstSentence(%q) = %q, want %q", in, got, want)
		}
	}
}

// The card of a project draws it as it opens: a service that is only in another environment is not on it, and a
// volume hangs only under the one that has it there.
func TestCardDrawsTheOpeningEnvironment(t *testing.T) {
	project, production, staging := uuid.New(), uuid.New(), uuid.New()
	both, only, bare := uuid.New(), uuid.New(), uuid.New()
	list := map[uuid.UUID][]ServicePreview{project: {
		{ID: both, Volume: true, Volumes: []VolumePreview{{EnvironmentID: staging}}},
		{ID: only, Volume: true, Volumes: []VolumePreview{{EnvironmentID: staging}}},
		{ID: bare},
	}}
	envs := map[uuid.UUID][]EnvironmentSummary{project: {{ID: staging}, {ID: production}}}
	in := func(service, environment uuid.UUID, is string) instanceState {
		return instanceState{ProjectID: project, ServiceID: service, EnvironmentID: environment, State: ServiceState{Is: is}}
	}
	withStates(list, envs, []instanceState{in(both, staging, isDown), in(only, staging, isOnline), in(both, production, isOnline)}, map[uuid.UUID]uuid.UUID{project: production})
	got := list[project]
	if got[0].Elsewhere || got[0].State.Is != isOnline || got[0].Volume {
		t.Errorf("in both: %+v, want it drawn as in production, without staging's volume", got[0])
	}
	if !got[1].Elsewhere || got[1].State.Is != isOnline || !got[1].Volume {
		t.Errorf("only in staging: %+v, want it elsewhere", got[1])
	}
	if !got[2].Elsewhere {
		t.Errorf("in none: %+v, want it elsewhere", got[2])
	}
	if e := envs[project]; e[0].Services != 2 || e[1].Services != 1 {
		t.Errorf("counts %+v", e)
	}
}
