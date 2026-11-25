package voice

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// What the app's Help page tells people to say must do what it says.
func TestTheHelpPageExamplesWork(t *testing.T) {
	raw, err := os.ReadFile("../../web/testdata/help-voice.json")
	if err != nil {
		t.Fatal(err)
	}
	var help struct {
		Examples []struct {
			Say   string   `json:"say"`
			Items []string `json:"items"`
			List  string   `json:"list"`
			Under string   `json:"under"`
		} `json:"examples"`
	}
	if err := json.Unmarshal(raw, &help); err != nil || len(help.Examples) == 0 {
		t.Fatalf("no examples: %v", err)
	}
	lists := []List{{ID: "Groceries", Name: "Groceries"}, {ID: "Inbox", Name: "Inbox"}}
	tasks := []Task{{ID: "Shoprite", ListID: "Groceries", Title: "Shoprite"}, {ID: "BJs", ListID: "Groceries", Title: "BJs"}}
	for _, ex := range help.Examples {
		p := Route(ex.Say, lists, tasks)
		if p.Target == nil || p.Target.ListID != ex.List || p.Target.TaskID != ex.Under || p.Fuzzy || strings.Join(p.Items, "|") != strings.Join(ex.Items, "|") {
			t.Errorf("%q: got items %v, target %+v, fuzzy %v", ex.Say, p.Items, p.Target, p.Fuzzy)
		}
	}
}
