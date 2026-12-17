package model

// ExternalSignals includes entry points and waits in every executable path.
// Use the pinned definition, never the live draft, for sender restrictions.
func (d Definition) ExternalSignals() []string {
	var names []string
	for _, h := range d.SignalHandlers {
		if h.ExternalOnly {
			names = append(names, h.SignalName)
		}
	}
	var walk func([]Step)
	walk = func(steps []Step) {
		for i := range steps {
			s := &steps[i]
			if s.Type == "signal" && s.ExternalOnly {
				names = append(names, s.SignalName)
			}
			walk(s.Then)
			walk(s.Else)
			for _, b := range s.Branches {
				walk(b.Steps)
			}
		}
	}
	walk(ExecutionSteps(d))
	return names
}

const ExternalSignalUpdate = "runloom.external-signal"
