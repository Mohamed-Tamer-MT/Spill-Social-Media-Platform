package elasticsearch

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestNewClient_Defaults(t *testing.T) {
	c := NewClient("  http://localhost:9200/ ", " key ", "", false)
	if c.baseURL != "http://localhost:9200" {
		t.Fatalf("expected trimmed baseURL, got %q", c.baseURL)
	}
	if c.apiKey != "key" {
		t.Fatalf("expected trimmed apiKey, got %q", c.apiKey)
	}
	if c.postsIndex() != "spill_posts" || c.usersIndex() != "spill_users" || c.commentsIndex() != "spill_comments" {
		t.Fatalf("expected default 'spill' prefix, got %s, %s, %s", c.postsIndex(), c.usersIndex(), c.commentsIndex())
	}
	if c.refreshOnWrite {
		t.Fatalf("expected refreshOnWrite=false")
	}
}

func TestClient_PingAndEnsureIndexes_SuccessAndErrors(t *testing.T) {
	var mu sync.Mutex
	calls := make([]string, 0)
	var authHeader string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if authHeader == "" {
			authHeader = r.Header.Get("Authorization")
		}
		mu.Unlock()

		if r.Method == http.MethodPut && r.URL.Path == "/spill_users" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"type":"resource_already_exists_exception"}}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"acknowledged":true}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "my-api-key", "spill", true)
	ctx := context.Background()

	if err := client.Ping(ctx); err != nil {
		t.Fatalf("Ping failed: %v", err)
	}
	if err := client.EnsureIndexes(ctx); err != nil {
		t.Fatalf("EnsureIndexes failed: %v", err)
	}
	if authHeader != "ApiKey my-api-key" {
		t.Fatalf("expected ApiKey header, got %q", authHeader)
	}

	// Non-2xx status from Ping and EnsureIndexes
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"internal error"}`))
	}))
	defer errSrv.Close()

	errClient := NewClient(errSrv.URL, "", "spill", false)
	if err := errClient.Ping(ctx); err == nil {
		t.Fatalf("expected Ping error on 500")
	}
	if err := errClient.EnsureIndexes(ctx); err == nil {
		t.Fatalf("expected EnsureIndexes error on 500")
	}

	// Transport / URL error branches
	badClient := NewClient("http://127.0.0.1:0", "", "spill", false)
	if err := badClient.Ping(ctx); err == nil {
		t.Fatalf("expected Ping transport error")
	}
	if err := badClient.EnsureIndexes(ctx); err == nil {
		t.Fatalf("expected EnsureIndexes transport error")
	}
}

func TestClient_SingleDocCRUD_AndErrorPaths(t *testing.T) {
	var mu sync.Mutex
	requests := make([]string, 0)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		mu.Unlock()

		if r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/missing") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/fail500") {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`server error`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"result":"ok"}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "", "spill", true)
	ctx := context.Background()

	if err := client.IndexPost(ctx, "p1", "Hello Elasticsearch"); err != nil {
		t.Fatalf("IndexPost failed: %v", err)
	}
	if err := client.IndexUser(ctx, "u1", "amgad", "Amgad Emara"); err != nil {
		t.Fatalf("IndexUser failed: %v", err)
	}
	if err := client.IndexComment(ctx, "c1", "p1", "Nice post"); err != nil {
		t.Fatalf("IndexComment failed: %v", err)
	}
	if err := client.DeletePost(ctx, "missing"); err != nil {
		t.Fatalf("DeletePost 404 should succeed, got: %v", err)
	}
	if err := client.DeleteUser(ctx, "u1"); err != nil {
		t.Fatalf("DeleteUser failed: %v", err)
	}
	if err := client.DeleteComment(ctx, "c1"); err != nil {
		t.Fatalf("DeleteComment failed: %v", err)
	}

	// Non-2xx errors for upsertDoc and deleteDoc
	if err := client.IndexPost(ctx, "fail500", "body"); err == nil {
		t.Fatalf("expected IndexPost error on 500")
	}
	if err := client.DeleteUser(ctx, "fail500"); err == nil {
		t.Fatalf("expected DeleteUser error on 500")
	}

	// Verify refresh=wait_for was sent when refreshOnWrite=true
	mu.Lock()
	joined := strings.Join(requests, "\n")
	mu.Unlock()
	if !strings.Contains(joined, "PUT /spill_posts/_doc/p1?refresh=wait_for") {
		t.Fatalf("expected refresh=wait_for on IndexPost, requests:\n%s", joined)
	}
	if !strings.Contains(joined, "DELETE /spill_users/_doc/u1?refresh=wait_for") {
		t.Fatalf("expected refresh=wait_for on DeleteUser, requests:\n%s", joined)
	}

	// Invalid URL triggers http.NewRequestWithContext error in doRaw
	invalidURLClient := NewClient("http://\x7fbad-url", "", "spill", false)
	if err := invalidURLClient.IndexPost(ctx, "p1", "body"); err == nil {
		t.Fatalf("expected error on invalid base URL for IndexPost")
	}
	if err := invalidURLClient.DeletePost(ctx, "p1"); err == nil {
		t.Fatalf("expected error on invalid base URL for DeletePost")
	}
}

func TestClient_BulkIndex_PostsUsersComments(t *testing.T) {
	var mu sync.Mutex
	var bulkRequests []struct {
		uri         string
		contentType string
		body        string
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		bulkRequests = append(bulkRequests, struct {
			uri         string
			contentType string
			body        string
		}{
			uri:         r.URL.RequestURI(),
			contentType: r.Header.Get("Content-Type"),
			body:        string(raw),
		})
		mu.Unlock()

		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"errors":false}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "", "test", true)
	ctx := context.Background()

	// Empty slices should make 0 HTTP calls
	if err := client.BulkIndexPosts(ctx, nil); err != nil {
		t.Fatalf("empty BulkIndexPosts failed: %v", err)
	}
	if err := client.BulkIndexUsers(ctx, nil); err != nil {
		t.Fatalf("empty BulkIndexUsers failed: %v", err)
	}
	if err := client.BulkIndexComments(ctx, nil); err != nil {
		t.Fatalf("empty BulkIndexComments failed: %v", err)
	}
	if len(bulkRequests) != 0 {
		t.Fatalf("expected 0 bulk calls for empty slices, got %d", len(bulkRequests))
	}

	if err := client.BulkIndexPosts(ctx, []PostDoc{
		{ID: "p1", Body: "first post"},
		{ID: "p2", Body: "second post"},
	}); err != nil {
		t.Fatalf("BulkIndexPosts failed: %v", err)
	}
	if err := client.BulkIndexUsers(ctx, []UserDoc{
		{ID: "u1", Username: "amgad", DisplayName: "Amgad Emara"},
	}); err != nil {
		t.Fatalf("BulkIndexUsers failed: %v", err)
	}
	if err := client.BulkIndexComments(ctx, []CommentDoc{
		{ID: "c1", PostID: "p1", Body: "first comment"},
	}); err != nil {
		t.Fatalf("BulkIndexComments failed: %v", err)
	}

	if len(bulkRequests) != 3 {
		t.Fatalf("expected 3 bulk requests, got %d", len(bulkRequests))
	}
	if bulkRequests[0].uri != "/_bulk?refresh=wait_for" || bulkRequests[0].contentType != "application/x-ndjson" {
		t.Fatalf("unexpected bulk request metadata: %+v", bulkRequests[0])
	}
	if !strings.Contains(bulkRequests[0].body, `"_index":"test_posts"`) || strings.Count(bulkRequests[0].body, "\n") != 4 {
		t.Fatalf("unexpected posts bulk NDJSON: %q", bulkRequests[0].body)
	}
	if !strings.Contains(bulkRequests[1].body, `"_index":"test_users"`) || !strings.Contains(bulkRequests[1].body, `"username":"amgad"`) {
		t.Fatalf("unexpected users bulk NDJSON: %q", bulkRequests[1].body)
	}
	if !strings.Contains(bulkRequests[2].body, `"_index":"test_comments"`) || !strings.Contains(bulkRequests[2].body, `"post_id":"p1"`) {
		t.Fatalf("unexpected comments bulk NDJSON: %q", bulkRequests[2].body)
	}

	// Bulk HTTP 500 error & transport error
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`bulk fail`))
	}))
	defer errSrv.Close()

	if err := NewClient(errSrv.URL, "", "test", false).BulkIndexPosts(ctx, []PostDoc{{ID: "p1", Body: "x"}}); err == nil {
		t.Fatalf("expected bulk error on 500")
	}
	if err := NewClient("http://127.0.0.1:0", "", "test", false).BulkIndexUsers(ctx, []UserDoc{{ID: "u1", Username: "x", DisplayName: "X"}}); err == nil {
		t.Fatalf("expected bulk transport error")
	}
}

func TestClient_Search_PostsUsersComments_AndErrors(t *testing.T) {
	var mu sync.Mutex
	var searchPaths []string
	var lastSearchBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		searchPaths = append(searchPaths, r.URL.Path)
		_ = json.Unmarshal(raw, &lastSearchBody)
		mu.Unlock()

		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{
			"hits": {
				"hits": [
					{"_id": "id-1"},
					{"_id": "id-2"},
					{"_id": "id-3"}
				]
			}
		}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "", "test", false)
	ctx := context.Background()

	ids, hasMore, err := client.SearchPosts(ctx, "post", 2, 0)
	if err != nil {
		t.Fatalf("SearchPosts failed: %v", err)
	}
	if !hasMore || len(ids) != 2 || ids[0] != "id-1" || ids[1] != "id-2" {
		t.Fatalf("expected [id-1 id-2] with hasMore=true, got ids=%v hasMore=%v", ids, hasMore)
	}
	if int(lastSearchBody["size"].(float64)) != 3 {
		t.Fatalf("expected ES query size=limit+1 (3), got %v", lastSearchBody["size"])
	}

	uIDs, uMore, err := client.SearchUsers(ctx, "Amg", 5, 0)
	if err != nil {
		t.Fatalf("SearchUsers failed: %v", err)
	}
	if uMore || len(uIDs) != 3 {
		t.Fatalf("expected 3 users with hasMore=false, got ids=%v hasMore=%v", uIDs, uMore)
	}

	cIDs, cMore, err := client.SearchComments(ctx, "nice", 2, 4)
	if err != nil {
		t.Fatalf("SearchComments failed: %v", err)
	}
	if !cMore || len(cIDs) != 2 {
		t.Fatalf("expected 2 comments with hasMore=true, got ids=%v hasMore=%v", cIDs, cMore)
	}
	if int(lastSearchBody["from"].(float64)) != 4 {
		t.Fatalf("expected ES query from=4, got %v", lastSearchBody["from"])
	}

	expectedPaths := []string{"/test_posts/_search", "/test_users/_search", "/test_comments/_search"}
	for i, want := range expectedPaths {
		if searchPaths[i] != want {
			t.Fatalf("searchPaths[%d] = %q, want %q", i, searchPaths[i], want)
		}
	}

	// Non-2xx status, invalid JSON response, and transport error in executeSearch
	badJSONSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{not-json`))
	}))
	defer badJSONSrv.Close()
	if _, _, err := NewClient(badJSONSrv.URL, "", "test", false).SearchComments(ctx, "q", 10, 0); err == nil {
		t.Fatalf("expected JSON decode error")
	}

	err500Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`bad gateway`))
	}))
	defer err500Srv.Close()
	if _, _, err := NewClient(err500Srv.URL, "", "test", false).SearchPosts(ctx, "q", 10, 0); err == nil {
		t.Fatalf("expected 502 error")
	}

	if _, _, err := NewClient("http://127.0.0.1:0", "", "test", false).SearchUsers(ctx, "q", 10, 0); err == nil {
		t.Fatalf("expected transport error")
	}
}
