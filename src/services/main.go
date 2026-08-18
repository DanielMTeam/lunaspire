package services

import (
	"lunaspire/src/common/env"
	"lunaspire/src/common/types"
	"lunaspire/src/services/cdn"
	"lunaspire/src/services/dev"
	"lunaspire/src/services/images"
	"lunaspire/src/services/notifications"
	"net/http"
)

var AllRoutes = []types.RouteOptions{}

func init() {
	// This is some kind of a health check route;
	AllRoutes = []types.RouteOptions{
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
	AllRoutes = append(AllRoutes, images.Routes...)
	AllRoutes = append(AllRoutes, notifications.Routes...)

	if env.IsDev() {
		AllRoutes = append(AllRoutes, dev.Routes...)
	}
}
