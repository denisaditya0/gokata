package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"

	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/dbx"
)

func main() {
	// Load configuration
	cfg, err := config.Load("../config-example.yml")
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	// Example 1: Using a specific database connection
	if billingDB, ok := cfg.Database["billing"]; ok {
		fmt.Printf("Billing database config: Driver=%s, MaxOpenConns=%d\n", 
			billingDB.Driver, billingDB.MaxOpenConns)

		// Create a database connection using the configuration
		db, err := sql.Open(billingDB.Driver, billingDB.DSN)
		if err != nil {
			log.Fatalf("Failed to open billing database: %v", err)
		}
		defer db.Close()

		// Set connection pool settings
		db.SetMaxOpenConns(billingDB.MaxOpenConns)
		db.SetMaxIdleConns(billingDB.MaxIdleConns)
		
		// Parse duration strings
		if connMaxLifetime, err := time.ParseDuration(billingDB.ConnMaxLifetime); err == nil {
			db.SetConnMaxLifetime(connMaxLifetime)
		}
		
		if connMaxIdleTime, err := time.ParseDuration(billingDB.ConnMaxIdleTime); err == nil {
			db.SetConnMaxIdleTime(connMaxIdleTime)
		}

		// Test the connection
		pingTimeout, err := time.ParseDuration(billingDB.PingTimeout)
		if err != nil {
			log.Printf("Failed to parse ping timeout: %v", err)
			pingTimeout = 5 * time.Second // fallback
		}
		
		ctx, cancel := context.WithTimeout(context.Background(), pingTimeout)
		defer cancel()
		
		if err := db.PingContext(ctx); err != nil {
			log.Printf("Failed to ping billing database: %v", err)
		} else {
			fmt.Println("Successfully connected to billing database")
		}
	}

	// Example 2: Using the dbx package for easier database operations
	if ordersDB, ok := cfg.Database["orders"]; ok {
		fmt.Printf("Orders database config: Driver=%s\n", ordersDB.Driver)

		// Use dbx to create a database connection with built-in configuration
		db, err := dbx.Open(ordersDB.DSN, "orders")
		if err != nil {
			log.Printf("Failed to open orders database with dbx: %v", err)
			return
		}
		defer db.Close()

		// The dbx package automatically applies the configuration settings
		fmt.Println("Orders database connection created with dbx")
	}

	// Example 3: Using multiple database connections
	fmt.Println("\nAvailable database connections:")
	for name, dbConfig := range cfg.Database {
		fmt.Printf("- %s: %s\n", name, dbConfig.Driver)
	}
}