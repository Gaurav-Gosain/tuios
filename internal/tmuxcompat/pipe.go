package tmuxcompat

import "errors"

func init() {
	commands["pipe-pane"] = (*Shim).pipePane
	specs["pipe-pane"] = spec{bools: "IOo", values: "t"}
}

func (s *Shim) pipePane(name string, args []string) (string, []string, error) {
	p, err := parseFlags(name, specs[name], args)
	if err != nil {
		return OutcomeUnsupported, nil, err
	}
	if len(p.Args) > 1 {
		return OutcomeError, nil, errors.New("too many arguments")
	}
	v, err := s.loadView()
	if err != nil {
		return OutcomeError, nil, err
	}
	tv, _ := p.Value('t')
	target, err := v.resolvePane(tv, s.callerPane(v))
	if err != nil {
		return OutcomeError, nil, err
	}
	line := ""
	if len(p.Args) == 1 {
		line = p.Args[0]
	}
	var detail []string
	if line != "" {
		line, detail = s.expand(line, s.paneVars(target))
	}
	params := map[string]any{"session": target.sess.name, "window": target.ID}
	if line == "" {
		if _, err := s.Caller.Call("stop-pipe-pane", params); err != nil && !isCode(err, "no_pipe") {
			return OutcomeError, detail, err
		}
		return outcomeFor(detail), detail, nil
	}
	params["command"] = line
	params["input"] = p.Has('I')
	params["output"] = p.Has('O')
	params["toggle"] = p.Has('o')
	if _, err := s.Caller.Call("pipe-pane", params); err != nil {
		return OutcomeError, detail, err
	}
	return outcomeFor(detail), detail, nil
}
