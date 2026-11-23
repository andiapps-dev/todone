package store

import (
	"fmt"
	"strings"

	"todone-web-api/internal/merge"
)

// A task is out of sight when any task above it is deleted. A task has at most merge.MaxTaskDepth-1 tasks above it, and
// the reminder and digest queries look at every one of them: the first is joined by hand as `pt`, and these two helpers
// write the rest, so raising the nesting limit cannot leave a query looking at too few.

// ancestorJoins is the LEFT JOINs for the second and further tasks above a task: pt2 is pt's parent, pt3 pt2's, and so on.
func ancestorJoins() string {
	var b strings.Builder
	prev := "pt"
	for i := 2; i < merge.MaxTaskDepth; i++ {
		cur := fmt.Sprintf("pt%d", i)
		fmt.Fprintf(&b, "LEFT JOIN entities %s ON %s.type='task' AND %s.id = (%s.fields->'parent_id'->>'value')::uuid\n", cur, cur, cur, prev)
		prev = cur
	}
	return b.String()
}

// ancestorsLive is the AND conditions that none of the tasks above (pt, pt2, ...) is deleted.
func ancestorsLive() string {
	var b strings.Builder
	for i := 1; i < merge.MaxTaskDepth; i++ {
		alias := "pt"
		if i > 1 {
			alias = fmt.Sprintf("pt%d", i)
		}
		fmt.Fprintf(&b, "  AND COALESCE((%s.fields->'deleted'->>'value')::boolean, false) = false\n", alias)
	}
	return b.String()
}
