package store

import (
	"context"
	"database/sql"
)

// queryer is the database or a transaction on it.
type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// queryStrings runs a query that gives one column of text and returns what it holds.
func queryStrings(ctx context.Context, q queryer, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// audienceOf is everyone who can see a list: its owner and its members.
func audienceOf(ctx context.Context, q queryer, listID string) ([]string, error) {
	return queryStrings(ctx, q, `
SELECT owner_id::text FROM lists WHERE id=$1
UNION SELECT user_id::text FROM list_members WHERE list_id=$1`, listID)
}
