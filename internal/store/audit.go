package store

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"todone-web-api/internal/merge"
)

// StructureAudit describes the shape of everyone's tasks: how deep they nest and whether anything is wrong
// with how they point at each other. It reads only; it never changes data. It is run when the server starts
// (and by a test), so a change to the nesting rules can be checked against real data before anyone relies on it.
type StructureAudit struct {
	Tasks    int         `json:"tasks"`
	ByDepth  map[int]int `json:"byDepth"`  // how many tasks sit at each depth (1 = directly in a list)
	MaxDepth int         `json:"maxDepth"` // the deepest one found

	// Problems. Any of these is data the rules would not have allowed (or that was written by an older version).
	MissingParent  int `json:"missingParent"`  // names a parent that does not exist
	CrossListChild int `json:"crossListChild"` // its parent is in a different list
	TooDeep        int `json:"tooDeep"`        // deeper than merge.MaxTaskDepth
	InCycle        int `json:"inCycle"`        // its chain of parents loops back on itself

	// Not problems, but worth knowing: live tasks that are hidden because an ancestor was deleted.
	HiddenByDeletedAncestor int `json:"hiddenByDeletedAncestor"`
}

// Anomalies is the number of tasks with something wrong (not counting the hidden ones, which are normal).
func (a StructureAudit) Anomalies() int {
	return a.MissingParent + a.CrossListChild + a.TooDeep + a.InCycle
}

// String is a one-line summary for the log.
func (a StructureAudit) String() string {
	depths := make([]int, 0, len(a.ByDepth))
	for d := range a.ByDepth {
		depths = append(depths, d)
	}
	sort.Ints(depths)
	var by []string
	for _, d := range depths {
		by = append(by, fmt.Sprintf("%d:%d", d, a.ByDepth[d]))
	}
	return fmt.Sprintf("%d tasks, deepest %d (by depth %s), %d problems, %d hidden by a deleted ancestor",
		a.Tasks, a.MaxDepth, strings.Join(by, " "), a.Anomalies(), a.HiddenByDeletedAncestor)
}

// AuditStructure reads every task once and checks how they nest.
func (s *Store) AuditStructure(ctx context.Context) (StructureAudit, error) {
	type node struct {
		list, parent string
		deleted      bool
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id::text, list_id::text, COALESCE(fields->'parent_id'->>'value',''),
       COALESCE((fields->'deleted'->>'value')::boolean, false)
FROM entities WHERE type='task'`)
	if err != nil {
		return StructureAudit{}, err
	}
	defer rows.Close()
	nodes := map[string]node{}
	for rows.Next() {
		var id string
		var n node
		if err := rows.Scan(&id, &n.list, &n.parent, &n.deleted); err != nil {
			return StructureAudit{}, err
		}
		nodes[id] = n
	}
	if err := rows.Err(); err != nil {
		return StructureAudit{}, err
	}

	a := StructureAudit{Tasks: len(nodes), ByDepth: map[int]int{}}
	for id, n := range nodes {
		depth, hidden, problem := 1, false, ""
		cur, seen := n, map[string]bool{id: true}
		for cur.parent != "" {
			if seen[cur.parent] {
				problem = "cycle"
				break
			}
			seen[cur.parent] = true
			p, ok := nodes[cur.parent]
			if !ok {
				problem = "missing"
				break
			}
			if p.list != cur.list {
				problem = "cross"
				break
			}
			if p.deleted {
				hidden = true
			}
			depth++
			cur = p
		}
		switch problem {
		case "cycle":
			a.InCycle++
		case "missing":
			a.MissingParent++
		case "cross":
			a.CrossListChild++
		}
		if depth > merge.MaxTaskDepth {
			a.TooDeep++
		}
		a.ByDepth[depth]++
		if depth > a.MaxDepth {
			a.MaxDepth = depth
		}
		if hidden && !n.deleted {
			a.HiddenByDeletedAncestor++
		}
	}
	return a, nil
}
