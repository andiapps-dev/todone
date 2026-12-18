package store

import "context"

// A key can be limited to some lists. The limit rides on the request's context (set where the key is checked), and
// every way into a list asks it: the list queries, listRole (which every write passes through), reminders, the
// changes feed and capture. A list outside the limit is not found, exactly as a list the person cannot see.

type listScopeKey struct{}

// WithListScope limits what the request can reach to these lists. nil is no limit; an empty, non-nil list is none.
func WithListScope(ctx context.Context, lists []string) context.Context {
	if lists == nil {
		return ctx
	}
	set := make(map[string]bool, len(lists))
	for _, l := range lists {
		set[l] = true
	}
	return context.WithValue(ctx, listScopeKey{}, set)
}

// listScope is the limit on this request, and whether there is one.
func listScope(ctx context.Context) (map[string]bool, bool) {
	set, ok := ctx.Value(listScopeKey{}).(map[string]bool)
	return set, ok
}

// inScope reports whether the request may reach this list.
func inScope(ctx context.Context, listID string) bool {
	set, limited := listScope(ctx)
	return !limited || set[listID]
}

// Limited reports whether a key's limit is on this request (so something that makes new lists must refuse).
func Limited(ctx context.Context) bool {
	_, limited := listScope(ctx)
	return limited
}
