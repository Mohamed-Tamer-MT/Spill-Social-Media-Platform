package services

import (
	"context"
	"log"
	"time"
)

// SearchIndexer defines optional search index synchronization hooks triggered on writes.
type SearchIndexer interface {
	IndexPost(ctx context.Context, id, body string) error
	DeletePost(ctx context.Context, id string) error
	IndexUser(ctx context.Context, id, username, displayName string) error
	IndexComment(ctx context.Context, id, postID, body string) error
	DeleteComment(ctx context.Context, id string) error
}

// SearchEngine defines the query contract used by SearchService when Elasticsearch is configured.
type SearchEngine interface {
	SearchPosts(ctx context.Context, query string, limit, offset int) ([]string, bool, error)
	SearchUsers(ctx context.Context, query string, limit, offset int) ([]string, bool, error)
	SearchComments(ctx context.Context, query string, limit, offset int) ([]string, bool, error)
}

func runIndexHook(indexer SearchIndexer, op string, fn func(context.Context) error) {
	if indexer == nil {
		return
	}
	idxCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := fn(idxCtx); err != nil {
		log.Printf("[Elasticsearch] %s failed: %v", op, err)
	}
}
