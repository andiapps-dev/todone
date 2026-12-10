package merge

import (
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// A category is a named, coloured group a list has; a task names one by id. These are the rules for what may be stored.
func TestCategoryFields(t *testing.T) {
	spec := Schemas[TypeCategory]
	ok := func(field, v string) {
		t.Helper()
		if err := spec[field].Validate(json.RawMessage(v)); err != nil {
			t.Errorf("%s %s: %v", field, v, err)
		}
	}
	bad := func(field, v string) {
		t.Helper()
		if spec[field].Validate(json.RawMessage(v)) == nil {
			t.Errorf("%s %s was accepted", field, v)
		}
	}
	ok("name", `"Look at later"`)
	ok("name", `"`+strings.Repeat("é", MaxCategoryName)+`"`)
	bad("name", `""`)
	bad("name", `"`+strings.Repeat("x", MaxCategoryName+1)+`"`)
	bad("name", `null`)
	for _, c := range CategoryColors {
		ok("color", `"`+c+`"`)
	}
	bad("color", `"chartreuse"`)
	bad("color", `null`)
	ok("deleted", `true`)
	bad("deleted", `"yes"`)
	if !spec["list_id"].Immutable || !spec["list_id"].Required || !spec["name"].Required || !spec["position"].Required {
		t.Error("list_id, name and position must be required, and list_id fixed")
	}
	if Personal(TypeCategory) {
		t.Error("a category is the list's, not one person's")
	}
}

func TestTaskCategoryIdIsAnIdOrNullAndAHelperMayNotSetIt(t *testing.T) {
	spec, found := Schemas[TypeTask]["category_id"]
	if !found {
		t.Fatal("tasks have no category_id")
	}
	ok := func(v string) {
		t.Helper()
		if err := spec.Validate(json.RawMessage(v)); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
	ok(`null`)
	ok(`"3f1c2c52-6f1e-4c36-9d63-0a2b2a8f6c11"`)
	for _, bad := range []string{`"errands"`, `1`, `true`, `""`} {
		if spec.Validate(json.RawMessage(bad)) == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	if HelperTaskFields["category_id"] || !HelperDeniedTaskFields["category_id"] {
		t.Error("a helper must not be able to set category_id")
	}
}

func TestListPrefHasTheGroupingChoice(t *testing.T) {
	spec, found := Schemas[TypeListPref]["group_by_category"]
	if !found {
		t.Fatal("list settings have no group_by_category")
	}
	if err := spec.Validate(json.RawMessage(`false`)); err != nil {
		t.Error(err)
	}
	if spec.Validate(json.RawMessage(`null`)) == nil {
		t.Error("null was accepted")
	}
}

// The web app keeps its own copies of the category limits and colours, so it can refuse early and draw the right
// screens. They must say what the server says.
func TestTheWebAppAgreesAboutCategoryLimitsAndColours(t *testing.T) {
	b, err := os.ReadFile("../../web/src/lib/schema.ts")
	if err != nil {
		t.Fatal(err)
	}
	num := func(name string) int {
		m := regexp.MustCompile(`export const ` + name + ` = (\d+);`).FindSubmatch(b)
		if m == nil {
			t.Fatalf("web/src/lib/schema.ts has no %s", name)
		}
		n, _ := strconv.Atoi(string(m[1]))
		return n
	}
	if got := num("MAX_CATEGORIES"); got != MaxCategories {
		t.Errorf("the web app allows %d categories, the server %d", got, MaxCategories)
	}
	if got := num("MAX_CATEGORY_NAME"); got != MaxCategoryName {
		t.Errorf("the web app allows %d characters in a name, the server %d", got, MaxCategoryName)
	}
	m := regexp.MustCompile(`export const CATEGORY_COLORS = \[([^\]]*)\]`).FindSubmatch(b)
	if m == nil {
		t.Fatal("web/src/lib/schema.ts has no CATEGORY_COLORS")
	}
	var web []string
	for _, c := range strings.Split(string(m[1]), ",") {
		if c = strings.Trim(strings.TrimSpace(c), "'"); c != "" {
			web = append(web, c)
		}
	}
	if strings.Join(web, ",") != strings.Join(CategoryColors, ",") {
		t.Errorf("the web app's colours %v are not the server's %v", web, CategoryColors)
	}
}
