package daemonclient

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
)

// LinkedSend assigns an ID before the first write. Only an explicit rejection
// of that field on the first attempt permits a single untagged legacy send.
func LinkedSend(verb string, params map[string]any, send func(map[string]any) (json.RawMessage, error), retry func(error) bool) (json.RawMessage, error) {
	var field string
	switch verb {
	case "queue-prompt":
		if params["check_images"] == true || params["replace_id"] != nil {
			return send(params)
		}
		field = "client_id"
	case "send-agent-message":
		if params["select"] != nil || params["confirm"] != nil {
			return send(params)
		}
		field = "delivery_id"
	default:
		return send(params)
	}
	p := maps.Clone(params)
	if p[field] == nil || p[field] == "" {
		p[field] = rand.Text()
	}
	raw, err := send(p)
	if err == nil {
		return raw, nil
	}
	if far, ok := errors.AsType[*VerbCallError](err); ok {
		if far.Code == "invalid_params" && far.Message == "verb "+verb+" has no parameter "+field {
			delete(p, field)
			return send(p)
		}
	} else if retry(err) {
		return send(p)
	}
	return raw, err
}
