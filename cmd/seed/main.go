package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/joho/godotenv"
)

func main() {
	_ = godotenv.Load()

	defaultUsers := 100
	if envUsers := os.Getenv("SEED_USERS"); envUsers != "" {
		if parsed, err := strconv.Atoi(envUsers); err == nil && parsed > 0 {
			defaultUsers = parsed
		}
	}

	usersTarget := flag.Int("users", defaultUsers, "Total number of users to seed (e.g. 100, 1000, 10000)")
	resetSeed := flag.Bool("reset", false, "Reset seeded data before seeding the requested user count")
	flag.Parse()

	if *usersTarget < 4 {
		log.Fatalf("-users must be at least 4 (got %d)", *usersTarget)
	}

	migURL := os.Getenv("MIGRATION_DATABASE_URL")
	if migURL == "" {
		log.Fatalf("MIGRATION_DATABASE_URL environment variable is not set")
	}

	seedBytes, err := os.ReadFile("scripts/seed.sql")
	if err != nil {
		log.Fatalf("failed to read scripts/seed.sql: %v", err)
	}

	renderedSQL := strings.ReplaceAll(string(seedBytes), "$1::int", strconv.Itoa(*usersTarget))
	renderedSQL = strings.ReplaceAll(renderedSQL, "$1", strconv.Itoa(*usersTarget))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	conn, err := pgx.Connect(ctx, migURL)
	if err != nil {
		log.Fatalf("failed to connect with MIGRATION_DATABASE_URL: %v", err)
	}
	defer conn.Close(ctx)

	var currentUser string
	if err := conn.QueryRow(ctx, "SELECT current_user").Scan(&currentUser); err != nil {
		log.Fatalf("failed to get current user: %v", err)
	}
	log.Printf("Connected for seeding as user: %s (target users: %d, reset: %v)", currentUser, *usersTarget, *resetSeed)
	if currentUser == "api_app" {
		log.Fatalf("dev seed must run with MIGRATION_DATABASE_URL (e.g. postgres), not api_app")
	}

	start := time.Now()
	tx, err := conn.Begin(ctx)
	if err != nil {
		log.Fatalf("failed to begin seed transaction: %v", err)
	}
	defer tx.Rollback(ctx)

	if *resetSeed {
		resetSQL := `
TRUNCATE TABLE
  public.post_assets,
  public.comments,
  public.likes,
  public.shares,
  public.follows,
  public.posts,
  public.login_codes,
  public.refresh_tokens,
  public.assets,
  public.users
RESTART IDENTITY CASCADE;
`
		if _, err := tx.Exec(ctx, resetSQL); err != nil {
			log.Fatalf("failed to reset tables before seeding: %v", err)
		}
		log.Printf("Tables truncated cleanly prior to seeding")
	}

	if _, err := tx.Exec(ctx, renderedSQL); err != nil {
		log.Fatalf("failed to execute seed script: %v", err)
	}

	if err := tx.Commit(ctx); err != nil {
		log.Fatalf("failed to commit seed transaction: %v", err)
	}
	log.Printf("Seed transaction committed in %s", time.Since(start).Round(time.Millisecond))

	var usersCount, assetsCount, postsCount, postAssetsCount, commentsCount, likesCount, sharesCount, followsCount, loginCodesCount, refreshTokensCount int
	err = conn.QueryRow(ctx, `
SELECT
  (SELECT count(*) FROM public.users),
  (SELECT count(*) FROM public.assets),
  (SELECT count(*) FROM public.posts WHERE deleted_at IS NULL),
  (SELECT count(*) FROM public.post_assets),
  (SELECT count(*) FROM public.comments WHERE deleted_at IS NULL),
  (SELECT count(*) FROM public.likes),
  (SELECT count(*) FROM public.shares),
  (SELECT count(*) FROM public.follows),
  (SELECT count(*) FROM public.login_codes),
  (SELECT count(*) FROM public.refresh_tokens)
`).Scan(
		&usersCount, &assetsCount, &postsCount, &postAssetsCount,
		&commentsCount, &likesCount, &sharesCount, &followsCount,
		&loginCodesCount, &refreshTokensCount,
	)
	if err != nil {
		log.Fatalf("failed to query seeded counts: %v", err)
	}

	log.Printf(
		"Database counts -> users: %d, assets: %d, posts: %d, post_assets: %d, comments: %d, likes: %d, shares: %d, follows: %d, login_codes: %d, refresh_tokens: %d",
		usersCount, assetsCount, postsCount, postAssetsCount,
		commentsCount, likesCount, sharesCount, followsCount,
		loginCodesCount, refreshTokensCount,
	)
	fmt.Printf("Seed completed successfully for %d users.\n", *usersTarget)
}
