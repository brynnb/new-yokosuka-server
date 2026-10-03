package npc

// Fork shares immutable actor data and compiled programs, while keeping a
// viewer's schedule, movement and avoidance state separate from public NPCs.
func (e *Engine) Fork() *Engine {
	e.mu.RLock()
	defer e.mu.RUnlock()
	view := &Engine{actors: e.actors, actorByID: e.actorByID, interpreter: e.interpreter,
		runtimes:      make(map[string]*runtimeState, len(e.actors)),
		selectorState: ScheduleSelectorState{BaseSelector: 1, StoryFlags: map[int]bool{}}}
	for _, actor := range e.actors {
		view.runtimes[actor.InstanceID] = &runtimeState{dayNumber: -1}
	}
	return view
}

func (e *Engine) SetStoryFlags(bank []byte) {
	flags := make(map[int]bool)
	for index, bits := range bank {
		for bit := 0; bit < 8; bit++ {
			if bits&(1<<bit) != 0 {
				flags[index*8+bit] = true
			}
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	changed := len(flags) != len(e.selectorState.StoryFlags)
	for bit := range flags {
		if !e.selectorState.StoryFlags[bit] {
			changed = true
			break
		}
	}
	if !changed {
		return
	}
	e.selectorState.StoryFlags = flags
	for _, runtime := range e.runtimes {
		runtime.dayNumber = -1
		runtime.scheduleVariantID = ""
		runtime.accumulatedDelay = 0
		runtime.resetAvoidance()
	}
}
