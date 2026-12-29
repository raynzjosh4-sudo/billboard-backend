package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"billboard-backent/api/internal/agents"
	"billboard-backent/api/internal/platform/config"
	"billboard-backent/api/internal/platform/db"
)

func main() {
	outJSON := flag.String("out-json", "", "Write generated 1,000 personas JSON to this path")
	inJSON := flag.String("in-json", "", "Read personas JSON from this path instead of generating")
	applyDB := flag.Bool("apply", false, "Seed personas into PostgreSQL from DATABASE_URL")
	avatarBase := flag.String("avatar-base-url", "", "Optional R2 base URL for agent-avatars/slot-XXXX.webp")
	flag.Parse()

	var specs []agents.PersonaSeedSpec
	var err error
	if *inJSON != "" {
		specs, err = agents.ReadPersonasJSON(*inJSON)
		if err != nil {
			fmt.Fprintf(os.Stderr, "read personas json: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("Loaded %d personas from %s\n", len(specs), *inJSON)
	} else {
		specs = agents.BuildDefault1000Personas(*avatarBase)
		fmt.Printf("Generated %d personas (75 creators, 240 chatters, 685 quiet)\n", len(specs))
	}

	if *outJSON != "" {
		if err := agents.WritePersonasJSON(*outJSON, specs); err != nil {
			fmt.Fprintf(os.Stderr, "write personas json: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("Wrote personas JSON to %s\n", *outJSON)
	}

	if !*applyDB {
		return
	}

	cfg, err := config.LoadEnvConfig()
	if err != nil || cfg.DatabaseURL == "" {
		fmt.Fprintf(os.Stderr, "DATABASE_URL is required with -apply: %v\n", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	pool, err := db.OpenPostgresPool(ctx, cfg.DatabaseURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect postgres: %v\n", err)
		os.Exit(1)
	}
	defer pool.Close()

	res, err := agents.SeedPersonasIdempotent(ctx, pool, specs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "seed personas: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf(
		"Seed complete: %d automated users, %d follow edges, real_users=%d active_agents=%d retired_agents=%d\n",
		res.SeededUsers, res.FollowEdges, res.PoolStats.RealUsers, res.PoolStats.ActiveAgents, res.PoolStats.RetiredAgents,
	)
}
