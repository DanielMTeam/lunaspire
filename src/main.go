package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"lunaspire/src/services"

	"github.com/go-chi/chi/v5"
	"github.com/joho/godotenv"
)

func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}

func main() {
	if err := godotenv.Load(); err != nil {
		log.Println("Warning: .env file not found, relying on environment variables")
	}

	port := getEnv("PORT", "8080")

	r := chi.NewRouter()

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
