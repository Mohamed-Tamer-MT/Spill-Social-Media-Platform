package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/TheAmgadX/Spill-Social-Media-Platform/internal/config"
	"github.com/TheAmgadX/Spill-Social-Media-Platform/internal/controllers"
	"github.com/TheAmgadX/Spill-Social-Media-Platform/internal/db"
	"github.com/TheAmgadX/Spill-Social-Media-Platform/internal/elasticsearch"
	"github.com/TheAmgadX/Spill-Social-Media-Platform/internal/mailer"
	"github.com/TheAmgadX/Spill-Social-Media-Platform/internal/middleware"
	"github.com/TheAmgadX/Spill-Social-Media-Platform/internal/models"
	"github.com/TheAmgadX/Spill-Social-Media-Platform/internal/routes"
	"github.com/TheAmgadX/Spill-Social-Media-Platform/internal/services"
	"github.com/TheAmgadX/Spill-Social-Media-Platform/internal/storage"
)

func main() {
	startTime := time.Now()
	log.Println("Starting Spill backend...")

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Configuration error: %v", err)
	}

	if cfg.AppEnv == "production" {
		slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	} else {
		slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	appPool, err := db.NewAppPool(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("Database initialization failed: %v", err)
	}
	defer appPool.Close()

	emailMailer, err := mailer.NewMailer(cfg)
	if err != nil {
		log.Fatalf("Mailer initialization failed: %v", err)
	}
	log.Printf("[Mailer] Initialized (%s)", cfg.Mailer)

	storageClient := storage.NewClient(cfg.SupabaseURL, cfg.SupabaseServiceRoleKey)
	repo := models.NewRepository(appPool.Pool)

	authService := services.NewAuthService(repo, emailMailer, cfg)
	userService := services.NewUserService(repo, cfg.StoragePublicBaseURL)
	postService := services.NewPostService(repo, cfg.StoragePublicBaseURL)
	commentService := services.NewCommentService(repo, cfg.StoragePublicBaseURL)
	assetService := services.NewAssetService(repo, storageClient, cfg.StorageBucket, cfg.StoragePublicBaseURL)

	var searchService *services.SearchService
	if cfg.ElasticsearchURL != "" {
		esClient := elasticsearch.NewClient(cfg.ElasticsearchURL, cfg.ElasticsearchAPIKey, cfg.ElasticsearchIndexPrefix, cfg.ElasticsearchRefreshOnWrite)
		authService.SetIndexer(esClient)
		userService.SetIndexer(esClient)
		postService.SetIndexer(esClient)
		commentService.SetIndexer(esClient)
		searchService = services.NewSearchServiceWithEngine(repo, cfg.StoragePublicBaseURL, esClient)

		go backfillElasticsearch(ctx, repo, esClient)
		log.Printf("[Elasticsearch] Enabled (%s, prefix=%s)", cfg.ElasticsearchURL, cfg.ElasticsearchIndexPrefix)
	} else {
		searchService = services.NewSearchService(repo, cfg.StoragePublicBaseURL)
		log.Println("[Search] ELASTICSEARCH_URL not set; using PostgreSQL full-text search")
	}

	assetService.StartCleanupJob(ctx, 5*time.Minute)

	authController := controllers.NewAuthController(authService, cfg.JWTSecret)
	userController := controllers.NewUserController(userService)
	postController := controllers.NewPostController(postService)
	interactionController := controllers.NewInteractionController(postService)
	commentController := controllers.NewCommentController(commentService)
	assetController := controllers.NewAssetController(assetService)
	searchController := controllers.NewSearchController(searchService)

	r := routes.SetupRouter(routes.RouterConfig{
		AuthController:        authController,
		UserController:        userController,
		PostController:        postController,
		InteractionController: interactionController,
		CommentController:     commentController,
		AssetController:       assetController,
		SearchController:      searchController,
		JWTSecret:             cfg.JWTSecret,
	})

	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(60 * time.Second))

	r.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"app":     "Spill Social Media Platform API",
			"status":  "ok",
			"env":     cfg.AppEnv,
			"db_user": appPool.CurrentUser,
		})
	}).Methods(http.MethodGet)

	r.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		pingCtx, pingCancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer pingCancel()

		if err := appPool.Ping(pingCtx); err != nil {
			http.Error(w, `{"status":"error","message":"database unreachable"}`, http.StatusServiceUnavailable)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":         "healthy",
			"current_user":   appPool.CurrentUser,
			"server_version": appPool.ServerVersion,
		})
	}).Methods(http.MethodGet)

	r.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		stat := appPool.Stat()

		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = fmt.Fprintf(w,
			"# HELP spill_up Application health status (1 = up)\n"+
				"# TYPE spill_up gauge\n"+
				"spill_up 1\n"+
				"# HELP spill_uptime_seconds Application uptime in seconds\n"+
				"# TYPE spill_uptime_seconds gauge\n"+
				"spill_uptime_seconds %.2f\n"+
				"# HELP spill_goroutines Number of active goroutines\n"+
				"# TYPE spill_goroutines gauge\n"+
				"spill_goroutines %d\n"+
				"# HELP spill_memory_alloc_bytes Allocated heap memory in bytes\n"+
				"# TYPE spill_memory_alloc_bytes gauge\n"+
				"spill_memory_alloc_bytes %d\n"+
				"# HELP spill_db_pool_total_conns Total database pool connections\n"+
				"# TYPE spill_db_pool_total_conns gauge\n"+
				"spill_db_pool_total_conns %d\n"+
				"# HELP spill_db_pool_idle_conns Idle database pool connections\n"+
				"# TYPE spill_db_pool_idle_conns gauge\n"+
				"spill_db_pool_idle_conns %d\n"+
				"# HELP spill_db_pool_acquired_conns Currently acquired database pool connections\n"+
				"# TYPE spill_db_pool_acquired_conns gauge\n"+
				"spill_db_pool_acquired_conns %d\n",
			time.Since(startTime).Seconds(),
			runtime.NumGoroutine(),
			mem.Alloc,
			stat.TotalConns(),
			stat.IdleConns(),
			stat.AcquiredConns(),
		)
	}).Methods(http.MethodGet)

	server := &http.Server{
		Addr:         ":" + cfg.HTTPPort,
		Handler:      r,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 75 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("HTTP server listening on port %s", cfg.HTTPPort)
		serverErrors <- server.ListenAndServe()
	}()

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-serverErrors:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("Server error: %v", err)
		}
	case sig := <-shutdown:
		log.Printf("Received signal %v, initiating graceful shutdown...", sig)
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()

		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("Graceful shutdown failed: %v, forcing close", err)
			_ = server.Close()
		}
		log.Println("Server gracefully stopped.")
	}
}

func backfillElasticsearch(ctx context.Context, repo *models.Repository, esClient *elasticsearch.Client) {
	syncCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	if err := esClient.EnsureIndexes(syncCtx); err != nil {
		log.Printf("[Elasticsearch] Index initialization warning: %v", err)
		return
	}

	posts, err := repo.ListPostsForIndex(syncCtx)
	if err != nil {
		log.Printf("[Elasticsearch] Failed listing posts for backfill: %v", err)
	} else if err := esClient.BulkIndexPosts(syncCtx, posts); err != nil {
		log.Printf("[Elasticsearch] Posts backfill warning: %v", err)
	}

	users, err := repo.ListUsersForIndex(syncCtx)
	if err != nil {
		log.Printf("[Elasticsearch] Failed listing users for backfill: %v", err)
	} else if err := esClient.BulkIndexUsers(syncCtx, users); err != nil {
		log.Printf("[Elasticsearch] Users backfill warning: %v", err)
	}

	comments, err := repo.ListCommentsForIndex(syncCtx)
	if err != nil {
		log.Printf("[Elasticsearch] Failed listing comments for backfill: %v", err)
	} else if err := esClient.BulkIndexComments(syncCtx, comments); err != nil {
		log.Printf("[Elasticsearch] Comments backfill warning: %v", err)
	}

	log.Printf("[Elasticsearch] Backfill completed (posts=%d, users=%d, comments=%d)", len(posts), len(users), len(comments))
}
