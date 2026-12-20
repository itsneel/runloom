// Package configaccess carries an authenticated MCP operation into the same
// atomic store mutation used by Studio. It never trusts incoming HTTP headers.
package configaccess

import "context"

type (
	key   struct{}
	Grant struct {
		Actor, Team, Org, Action string
		Machine                  bool
	}
)

func With(ctx context.Context, g Grant) context.Context { return context.WithValue(ctx, key{}, g) }

func Current(
	ctx context.Context,
) (Grant, bool) {
	g, ok := ctx.Value(key{}).(Grant)
	return g, ok
}

func Matches(ctx context.Context, exists bool) bool {
	g, ok := Current(ctx)
	if !ok {
		return true
	}
	return !(g.Action == "create" && exists || g.Action == "update" && !exists)
}
