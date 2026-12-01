package types

import (
	"net/http"
)

type Middleware func(http.Handler) http.Handler

type RouteOptions struct {
	Method      string
	Path        string
	Middlewares []Middleware
	RateLimit   Middleware
	Handler     http.HandlerFunc
}
