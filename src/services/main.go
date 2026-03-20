package services

import (
	"lunaspire/src/router"
	"lunaspire/src/services/cdn"
	"net/http"
)

var AllRoutes = []router.RouteOptions{}

func init() {
	// This is some kind of a health check route;
	AllRoutes = []router.RouteOptions{
		{
			Method: "GET",
			Path:   "/",
			Handler: func(w http.ResponseWriter, r *http.Request) {
				http.ServeFile(w, r, "public/index.html")
			},
		},
	}

	// Append services here:

	AllRoutes = append(AllRoutes, cdn.Routes...)
}
