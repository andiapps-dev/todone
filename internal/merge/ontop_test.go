package merge

import (
	"encoding/json"
	"testing"
)

// "Keep on top" is a yes or no on a task, and it is about the order of the list, which a helper may not change.
func TestOnTopFieldAndHelpers(t *testing.T) {
	spec, ok := Schemas[TypeTask]["on_top"]
	if !ok {
		t.Fatal("tasks have no on_top field")
	}
	if err := spec.Validate(json.RawMessage(`true`)); err != nil {
		t.Errorf("true: %v", err)
	}
	for _, bad := range []string{`"yes"`, `1`, `null`} {
		if spec.Validate(json.RawMessage(bad)) == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	if HelperTaskFields["on_top"] || !HelperDeniedTaskFields["on_top"] {
		t.Error("a helper must not be able to set on_top")
	}
}
