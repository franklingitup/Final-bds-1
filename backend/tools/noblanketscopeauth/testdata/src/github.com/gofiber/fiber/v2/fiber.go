// Package fiber provides a minimal stub of github.com/gofiber/fiber/v2
// for use by the noblanketscopeauth analysistest fixture.
// Only the types and methods referenced by testdata/src/a/a.go are present.
package fiber

// Handler is a function that handles an HTTP request.
type Handler func(*Ctx) error

// Ctx is the Fiber request context.
type Ctx struct{}

// Next calls the next handler in the chain.
func (c *Ctx) Next() error { return nil }

// Router is the common interface returned by App.Group and Router.Group.
type Router interface {
	Group(prefix string, handlers ...Handler) Router
}

// App is the top-level Fiber application.
type App struct{}

// Group creates a new route group.
func (a *App) Group(prefix string, handlers ...Handler) Router {
	return &router{}
}

type router struct{}

func (r *router) Group(prefix string, handlers ...Handler) Router {
	return r
}
