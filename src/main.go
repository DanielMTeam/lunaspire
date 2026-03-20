package main

import (
	"log"
	"net/http"
	"strings"
	"time"

	"lunaspire/src/common/env" // Should be imported before any other package that uses env.Get to ensure environment variables are loaded.
	"lunaspire/src/common/ratelimit"
	"lunaspire/src/services"

	"github.com/go-chi/chi/v5"
)

func main() {
	port := env.Get("PORT", "8080")

	r := chi.NewRouter()

	r.Use(ratelimit.RateLimit)

	filesDir := http.Dir("./public")
	FileServer(r, "/public", filesDir)

	// Services routes registration;
	for _, route := range services.AllRoutes {
		var finalHandler http.Handler = route.Handler

		// MW appending;
		for i := len(route.Middlewares) - 1; i >= 0; i-- {
			finalHandler = route.Middlewares[i](finalHandler)
		}

		// Registering route;
		r.Method(route.Method, route.Path, finalHandler)
	}

	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"error": "Not found", "status": 404}`))
	})

	srv := &http.Server{
		Addr:         ":" + port,
		Handler:      r,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	log.Printf("Server started at http://localhost%s", srv.Addr)

	if err := srv.ListenAndServe(); err != nil {
		log.Fatal("Error starting server:", err)
	}
}

func FileServer(r chi.Router, path string, root http.FileSystem) {
	if strings.ContainsAny(path, "{}*") {
		panic("FileServer does not permit any URL parameters.")
	}

	if path != "/" && path[len(path)-1] != '/' {
		r.Get(path, http.RedirectHandler(path+"/", http.StatusMovedPermanently).ServeHTTP)
		path += "/"
	}
	path += "*"

	r.Get(path, func(w http.ResponseWriter, r *http.Request) {
		rctx := chi.RouteContext(r.Context())
		pathPrefix := strings.TrimSuffix(rctx.RoutePattern(), "/*")
		fs := http.StripPrefix(pathPrefix, http.FileServer(root))
		fs.ServeHTTP(w, r)
	})
}
