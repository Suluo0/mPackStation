package catalogresolver

import (
	"bytes"
	"encoding/json"
)

// DefinitionCondition keeps an explicit load expression unresolved until a
// versioned evaluator can bind its result to this runtime. Parse completeness
// is a separate fact. Loot predicates using an unqualified "conditions" key
// are data rather than a loader activation expression.
func DefinitionCondition(source Truth, stored, payload []byte) Truth {
	if source != True {
		return source
	}
	stored = bytes.TrimSpace(stored)
	if len(stored) > 0 && !bytes.Equal(stored, []byte("{}")) && !bytes.Equal(stored, []byte("[]")) {
		return Unknown
	}
	if !bytes.Contains(payload, []byte("condition")) && !bytes.Contains(payload, []byte(`\u`)) {
		return True
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(payload, &object) != nil {
		return True
	}
	for _, key := range []string{"neoforge:conditions", "forge:conditions", "fabric:load_conditions"} {
		if raw, present := object[key]; present {
			var expressions []json.RawMessage
			if len(raw) == 0 || raw[0] != '[' || json.Unmarshal(raw, &expressions) != nil || len(expressions) > 0 {
				return Unknown
			}
		}
	}
	return True
}
