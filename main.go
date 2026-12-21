package main

import (
	"github.com/DOME-Marketplace/tmfgo/cmd"
)

func main() {
	cmd.Execute()
}

func cleanup(db *repository.DBService) {
	// This deferred function will run!
	fmt.Println("Running deferred cleanup functions...")

	// Close database connection (triggers WAL cleanup)
	fmt.Println("Closing database connection and exiting...")
	_ = db.Close()

	fmt.Println("Database connections closed.")
}
