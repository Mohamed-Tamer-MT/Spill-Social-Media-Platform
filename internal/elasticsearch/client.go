package elasticsearch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// PostDoc represents a post document stored in Elasticsearch.
type PostDoc struct {
	ID   string `json:"id"`
	Body string `json:"body"`
}

// UserDoc represents a user document stored in Elasticsearch.
type UserDoc struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

// CommentDoc represents a comment document stored in Elasticsearch.
type CommentDoc struct {
	ID     string `json:"id"`
	PostID string `json:"post_id"`
	Body   string `json:"body"`
}

// Client is a lightweight HTTP client for Elasticsearch 8.x REST APIs.
type Client struct {
	baseURL        string
	apiKey         string
	indexPrefix    string
	refreshOnWrite bool
	httpClient     *http.Client
}

// NewClient creates an Elasticsearch REST client.
// When refreshOnWrite is true, single-document writes pass ?refresh=wait_for so newly
// indexed documents are immediately visible to subsequent search queries.
func NewClient(baseURL, apiKey, indexPrefix string, refreshOnWrite bool) *Client {
	prefix := strings.TrimSpace(indexPrefix)
	if prefix == "" {
		prefix = "spill"
	}
	return &Client{
		baseURL:        strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		apiKey:         strings.TrimSpace(apiKey),
		indexPrefix:    prefix,
		refreshOnWrite: refreshOnWrite,
		httpClient:     &http.Client{Timeout: 10 * time.Second},
	}
}

func (c *Client) postsIndex() string    { return c.indexPrefix + "_posts" }
func (c *Client) usersIndex() string    { return c.indexPrefix + "_users" }
func (c *Client) commentsIndex() string { return c.indexPrefix + "_comments" }

// Ping verifies connectivity to the Elasticsearch cluster.
func (c *Client) Ping(ctx context.Context) error {
	status, body, err := c.doJSON(ctx, http.MethodGet, "/_cluster/health", nil)
	if err != nil {
		return fmt.Errorf("elasticsearch health check failed: %w", err)
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("elasticsearch health check returned %d: %s", status, string(body))
	}
	return nil
}

// EnsureIndexes creates the posts, users, and comments indexes with their mappings
// if they do not already exist.
func (c *Client) EnsureIndexes(ctx context.Context) error {
	specs := map[string]any{
		c.postsIndex(): map[string]any{
			"mappings": map[string]any{
				"properties": map[string]any{
					"body": map[string]any{
						"type":     "text",
						"analyzer": "english",
					},
				},
			},
		},
		c.usersIndex(): map[string]any{
			"mappings": map[string]any{
				"properties": map[string]any{
					"username": map[string]any{
						"type": "text",
						"fields": map[string]any{
							"raw": map[string]any{
								"type":       "keyword",
								"normalizer": "lowercase",
							},
						},
					},
					"display_name": map[string]any{
						"type": "text",
					},
				},
			},
		},
		c.commentsIndex(): map[string]any{
			"mappings": map[string]any{
				"properties": map[string]any{
					"post_id": map[string]any{
						"type": "keyword",
					},
					"body": map[string]any{
						"type":     "text",
						"analyzer": "english",
					},
				},
			},
		},
	}

	for indexName, mapping := range specs {
		status, respBody, err := c.doJSON(ctx, http.MethodPut, "/"+url.PathEscape(indexName), mapping)
		if err != nil {
			return fmt.Errorf("failed creating index %s: %w", indexName, err)
		}
		if status >= 200 && status < 300 {
			continue
		}
		if status == http.StatusBadRequest && strings.Contains(string(respBody), "resource_already_exists_exception") {
			continue
		}
		return fmt.Errorf("create index %s returned %d: %s", indexName, status, string(respBody))
	}
	return nil
}

// IndexPost upserts a post document into Elasticsearch.
func (c *Client) IndexPost(ctx context.Context, id, body string) error {
	return c.upsertDoc(ctx, c.postsIndex(), id, map[string]any{
		"body": body,
	})
}

// DeletePost removes a post document from Elasticsearch.
func (c *Client) DeletePost(ctx context.Context, id string) error {
	return c.deleteDoc(ctx, c.postsIndex(), id)
}

// IndexUser upserts a user document into Elasticsearch.
func (c *Client) IndexUser(ctx context.Context, id, username, displayName string) error {
	return c.upsertDoc(ctx, c.usersIndex(), id, map[string]any{
		"username":     username,
		"display_name": displayName,
	})
}

// DeleteUser removes a user document from Elasticsearch.
func (c *Client) DeleteUser(ctx context.Context, id string) error {
	return c.deleteDoc(ctx, c.usersIndex(), id)
}

// IndexComment upserts a comment document into Elasticsearch.
func (c *Client) IndexComment(ctx context.Context, id, postID, body string) error {
	return c.upsertDoc(ctx, c.commentsIndex(), id, map[string]any{
		"post_id": postID,
		"body":    body,
	})
}

// DeleteComment removes a comment document from Elasticsearch.
func (c *Client) DeleteComment(ctx context.Context, id string) error {
	return c.deleteDoc(ctx, c.commentsIndex(), id)
}

// BulkIndexPosts indexes a slice of posts in a single _bulk request.
func (c *Client) BulkIndexPosts(ctx context.Context, docs []PostDoc) error {
	if len(docs) == 0 {
		return nil
	}
	items := make([]bulkItem, 0, len(docs))
	for _, d := range docs {
		items = append(items, bulkItem{
			index: c.postsIndex(),
			id:    d.ID,
			doc:   map[string]any{"body": d.Body},
		})
	}
	return c.sendBulk(ctx, items)
}

// BulkIndexUsers indexes a slice of users in a single _bulk request.
func (c *Client) BulkIndexUsers(ctx context.Context, docs []UserDoc) error {
	if len(docs) == 0 {
		return nil
	}
	items := make([]bulkItem, 0, len(docs))
	for _, d := range docs {
		items = append(items, bulkItem{
			index: c.usersIndex(),
			id:    d.ID,
			doc: map[string]any{
				"username":     d.Username,
				"display_name": d.DisplayName,
			},
		})
	}
	return c.sendBulk(ctx, items)
}

// BulkIndexComments indexes a slice of comments in a single _bulk request.
func (c *Client) BulkIndexComments(ctx context.Context, docs []CommentDoc) error {
	if len(docs) == 0 {
		return nil
	}
	items := make([]bulkItem, 0, len(docs))
	for _, d := range docs {
		items = append(items, bulkItem{
			index: c.commentsIndex(),
			id:    d.ID,
			doc: map[string]any{
				"post_id": d.PostID,
				"body":    d.Body,
			},
		})
	}
	return c.sendBulk(ctx, items)
}

// SearchPosts queries Elasticsearch for matching post IDs with pagination.
func (c *Client) SearchPosts(ctx context.Context, query string, limit, offset int) ([]string, bool, error) {
	payload := map[string]any{
		"from":    offset,
		"size":    limit + 1,
		"_source": false,
		"query": map[string]any{
			"match": map[string]any{
				"body": map[string]any{
					"query":    query,
					"operator": "and",
				},
			},
		},
	}
	return c.executeSearch(ctx, c.postsIndex(), payload, limit)
}

// SearchUsers queries Elasticsearch for matching user IDs by username prefix or display_name.
func (c *Client) SearchUsers(ctx context.Context, query string, limit, offset int) ([]string, bool, error) {
	lowerQ := strings.ToLower(strings.TrimSpace(query))
	payload := map[string]any{
		"from":    offset,
		"size":    limit + 1,
		"_source": false,
		"query": map[string]any{
			"bool": map[string]any{
				"should": []any{
					map[string]any{
						"prefix": map[string]any{
							"username.raw": map[string]any{
								"value": lowerQ,
								"boost": 3.0,
							},
						},
					},
					map[string]any{
						"match": map[string]any{
							"username": map[string]any{
								"query": query,
								"boost": 2.0,
							},
						},
					},
					map[string]any{
						"match": map[string]any{
							"display_name": map[string]any{
								"query":    query,
								"operator": "and",
							},
						},
					},
				},
				"minimum_should_match": 1,
			},
		},
	}
	return c.executeSearch(ctx, c.usersIndex(), payload, limit)
}

// SearchComments queries Elasticsearch for matching comment IDs with pagination.
func (c *Client) SearchComments(ctx context.Context, query string, limit, offset int) ([]string, bool, error) {
	payload := map[string]any{
		"from":    offset,
		"size":    limit + 1,
		"_source": false,
		"query": map[string]any{
			"match": map[string]any{
				"body": map[string]any{
					"query":    query,
					"operator": "and",
				},
			},
		},
	}
	return c.executeSearch(ctx, c.commentsIndex(), payload, limit)
}

type searchHitsResponse struct {
	Hits struct {
		Hits []struct {
			ID string `json:"_id"`
		} `json:"hits"`
	} `json:"hits"`
}

func (c *Client) executeSearch(ctx context.Context, indexName string, payload any, limit int) ([]string, bool, error) {
	path := fmt.Sprintf("/%s/_search", url.PathEscape(indexName))
	status, body, err := c.doJSON(ctx, http.MethodPost, path, payload)
	if err != nil {
		return nil, false, fmt.Errorf("elasticsearch search %s failed: %w", indexName, err)
	}
	if status < 200 || status >= 300 {
		return nil, false, fmt.Errorf("elasticsearch search %s returned %d: %s", indexName, status, string(body))
	}

	var parsed searchHitsResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, false, fmt.Errorf("failed to decode elasticsearch search response: %w", err)
	}

	hasMore := len(parsed.Hits.Hits) > limit
	count := len(parsed.Hits.Hits)
	if hasMore {
		count = limit
	}

	ids := make([]string, 0, count)
	for i := 0; i < count; i++ {
		ids = append(ids, parsed.Hits.Hits[i].ID)
	}
	return ids, hasMore, nil
}

func (c *Client) upsertDoc(ctx context.Context, indexName, id string, doc any) error {
	path := fmt.Sprintf("/%s/_doc/%s", url.PathEscape(indexName), url.PathEscape(id))
	if c.refreshOnWrite {
		path += "?refresh=wait_for"
	}
	status, body, err := c.doJSON(ctx, http.MethodPut, path, doc)
	if err != nil {
		return fmt.Errorf("elasticsearch index %s/%s failed: %w", indexName, id, err)
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("elasticsearch index %s/%s returned %d: %s", indexName, id, status, string(body))
	}
	return nil
}

func (c *Client) deleteDoc(ctx context.Context, indexName, id string) error {
	path := fmt.Sprintf("/%s/_doc/%s", url.PathEscape(indexName), url.PathEscape(id))
	if c.refreshOnWrite {
		path += "?refresh=wait_for"
	}
	status, body, err := c.doJSON(ctx, http.MethodDelete, path, nil)
	if err != nil {
		return fmt.Errorf("elasticsearch delete %s/%s failed: %w", indexName, id, err)
	}
	if status == http.StatusNotFound {
		return nil
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("elasticsearch delete %s/%s returned %d: %s", indexName, id, status, string(body))
	}
	return nil
}

type bulkItem struct {
	index string
	id    string
	doc   any
}

func (c *Client) sendBulk(ctx context.Context, items []bulkItem) error {
	var buf bytes.Buffer
	for _, it := range items {
		metaLine, err := json.Marshal(map[string]any{
			"index": map[string]any{
				"_index": it.index,
				"_id":    it.id,
			},
		})
		if err != nil {
			return fmt.Errorf("failed to marshal bulk meta: %w", err)
		}
		docLine, err := json.Marshal(it.doc)
		if err != nil {
			return fmt.Errorf("failed to marshal bulk doc: %w", err)
		}
		buf.Write(metaLine)
		buf.WriteByte('\n')
		buf.Write(docLine)
		buf.WriteByte('\n')
	}

	path := "/_bulk"
	if c.refreshOnWrite {
		path += "?refresh=wait_for"
	}

	status, body, err := c.doRaw(ctx, http.MethodPost, path, "application/x-ndjson", buf.Bytes())
	if err != nil {
		return fmt.Errorf("elasticsearch bulk request failed: %w", err)
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("elasticsearch bulk returned %d: %s", status, string(body))
	}
	return nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, payload any) (int, []byte, error) {
	var raw []byte
	if payload != nil {
		var err error
		raw, err = json.Marshal(payload)
		if err != nil {
			return 0, nil, fmt.Errorf("failed to marshal request JSON: %w", err)
		}
	}
	return c.doRaw(ctx, method, path, "application/json", raw)
}

func (c *Client) doRaw(ctx context.Context, method, path, contentType string, raw []byte) (int, []byte, error) {
	var bodyReader io.Reader
	if raw != nil {
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return 0, nil, err
	}
	if raw != nil {
		req.Header.Set("Content-Type", contentType)
	}
	if c.apiKey != "" {
		req.Header.Set("Authorization", "ApiKey "+c.apiKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, respBody, nil
}
