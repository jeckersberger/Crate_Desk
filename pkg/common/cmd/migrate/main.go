// Command migrate applies the same versioned migrations used by service startup.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
)

func main() {
	path := flag.String("path", "", "directory containing numbered SQL migrations")
	flag.Parse()
	if *path == "" || flag.NArg() != 0 || os.Getenv("DATABASE_URL") == "" {
		fmt.Fprintln(os.Stderr, "Usage: DATABASE_URL=<connection string> migrate -path <migrations directory>")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, err := database.NewPool(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		// Connection parser errors may include credentials from the URL.
		fmt.Fprintln(os.Stderr, "Cannot connect: verify DATABASE_URL and database availability")
		os.Exit(1)
	}
	defer pool.Close()
	if err := database.RunMigrations(ctx, pool, *path); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Database migrations applied successfully")
}
