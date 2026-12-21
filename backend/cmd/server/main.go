package main

import (
	"context"
	"log"
	"net/http"
	"os"

	"cloud.google.com/go/firestore"
	"github.com/demborg/trafik/backend/internal/handlers"
	"github.com/demborg/trafik/backend/internal/sl"
)

func main() {
	ctx := context.Background()
	projectID := os.Getenv("GOOGLE_CLOUD_PROJECT")
	if projectID == "" {
		projectID = "trafik-489607"
	}

	var fs *firestore.Client
	var err error
	fs, err = firestore.NewClient(ctx, projectID)
	if err != nil {
		log.Printf("failed to initialize firestore client: %v", err)
	} else {
		defer fs.Close()
	}

	allowedOrigin := os.Getenv("ALLOWED_ORIGIN")
	if allowedOrigin == "" {
		allowedOrigin = "*"
	}

	client := sl.NewClient()
	h := handlers.New(client, fs)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /departures", h.Departures)
	mux.HandleFunc("GET /battery", h.Battery)
	mux.HandleFunc("GET /telemetry", h.Telemetry)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("listening on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, withCORS(allowedOrigin, mux)))
}

func withCORS(origin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
