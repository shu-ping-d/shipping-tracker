package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shu-ping-d/shipping-tracker/backend/internal/auth"
	"github.com/shu-ping-d/shipping-tracker/backend/internal/handlers"
	"github.com/shu-ping-d/shipping-tracker/backend/internal/storage"
)

func main() {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		log.Fatal("DATABASE_URL is not set")
	}
	
	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		log.Fatal("JWT_SECRET is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		log.Fatalf("create database pool: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		log.Fatalf("connect to database: %v", err)
	}
	log.Println("connected to PostgreSQL")

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})
	
	authHandler := &handlers.AuthHandler{Pool: pool, JWTSecret: jwtSecret}
	mux.HandleFunc("POST /api/auth/register", authHandler.Register)
	mux.HandleFunc("POST /api/auth/login", authHandler.Login)
	mux.Handle("GET /api/me", auth.Middleware(jwtSecret)(http.HandlerFunc(authHandler.Me)))

	// 4A
	shipmentHandler := &handlers.ShipmentHandler{Pool: pool}
	mux.Handle("POST /api/workspaces/{id}/shipments", auth.Middleware(jwtSecret)(http.HandlerFunc(shipmentHandler.Create)))
	mux.Handle("GET /api/workspaces/{id}/shipments", auth.Middleware(jwtSecret)(http.HandlerFunc(shipmentHandler.List)))
	mux.Handle("GET /api/shipments/{id}", auth.Middleware(jwtSecret)(http.HandlerFunc(shipmentHandler.Get)))
	mux.Handle("PATCH /api/shipments/{id}", auth.Middleware(jwtSecret)(http.HandlerFunc(shipmentHandler.Update)))
	mux.Handle("POST /api/shipments/{id}/status", auth.Middleware(jwtSecret)(http.HandlerFunc(shipmentHandler.UpdateStatus)))
	mux.Handle("DELETE /api/shipments/{id}", auth.Middleware(jwtSecret)(http.HandlerFunc(shipmentHandler.Delete)))
	//4B
	expenseHandler := &handlers.ExpenseHandler{Pool: pool}
	mux.Handle("POST /api/workspaces/{id}/expenses", auth.Middleware(jwtSecret)(http.HandlerFunc(expenseHandler.Create)))
	mux.Handle("GET /api/workspaces/{id}/expenses", auth.Middleware(jwtSecret)(http.HandlerFunc(expenseHandler.List)))
	mux.Handle("PATCH /api/expenses/{id}", auth.Middleware(jwtSecret)(http.HandlerFunc(expenseHandler.Update)))
	mux.Handle("DELETE /api/expenses/{id}", auth.Middleware(jwtSecret)(http.HandlerFunc(expenseHandler.Delete)))

	statsHandler := &handlers.StatsHandler{Pool: pool}
	mux.Handle("GET /api/workspaces/{id}/summary", auth.Middleware(jwtSecret)(http.HandlerFunc(statsHandler.Summary)))
	mux.Handle("GET /api/workspaces/{id}/stats", auth.Middleware(jwtSecret)(http.HandlerFunc(statsHandler.Stats)))
	//4c
	settlementHandler := &handlers.SettlementHandler{Pool: pool}
	mux.Handle("POST /api/workspaces/{id}/settlements", auth.Middleware(jwtSecret)(http.HandlerFunc(settlementHandler.Create)))
	mux.Handle("GET /api/workspaces/{id}/settlements", auth.Middleware(jwtSecret)(http.HandlerFunc(settlementHandler.List)))
	mux.Handle("POST /api/settlements/{id}/undo", auth.Middleware(jwtSecret)(http.HandlerFunc(settlementHandler.Undo)))
	// 5
	store, err := storage.New(ctx)
	if err != nil {
		log.Fatalf("init storage: %v", err)
	}
	uploadHandler := &handlers.UploadHandler{Pool: pool, Storage: store}
	mux.Handle("POST /api/workspaces/{id}/uploads/presign", auth.Middleware(jwtSecret)(http.HandlerFunc(uploadHandler.Presign)))
	mux.Handle("PATCH /api/shipments/{id}/photos", auth.Middleware(jwtSecret)(http.HandlerFunc(uploadHandler.AttachShipmentPhoto)))	

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("API listening on http://localhost:%s", port)
	log.Fatal(http.ListenAndServe(":"+port, mux))
}