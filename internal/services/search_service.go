package services

import (
	"context"
	"encoding/base64"
	"fmt"
	"strconv"
	"time"

	"github.com/TheAmgadX/Spill-Social-Media-Platform/internal/models"
	"github.com/TheAmgadX/Spill-Social-Media-Platform/internal/views"
)

type SearchRepository interface {
	SearchUsers(ctx context.Context, q string, limit, offset int) ([]*models.UserDetail, error)
	SearchPosts(ctx context.Context, q string, currentUserID *string, limit, offset int) ([]*models.PostDetail, error)
	SearchComments(ctx context.Context, q string, limit, offset int) ([]*models.CommentDetail, error)
	GetPostsByIDs(ctx context.Context, ids []string, currentUserID *string) ([]*models.PostDetail, error)
	GetUsersByIDs(ctx context.Context, ids []string) ([]*models.UserDetail, error)
	GetCommentsByIDs(ctx context.Context, ids []string) ([]*models.CommentDetail, error)
}

type SearchService struct {
	repo                 SearchRepository
	storagePublicBaseURL string
	engine               SearchEngine
}

func NewSearchService(repo SearchRepository, storagePublicBaseURL string) *SearchService {
	return &SearchService{
		repo:                 repo,
		storagePublicBaseURL: storagePublicBaseURL,
	}
}

// NewSearchServiceWithEngine creates a SearchService backed by an external SearchEngine
// (such as Elasticsearch) for query execution, hydrating full records from PostgreSQL.
func NewSearchServiceWithEngine(repo SearchRepository, storagePublicBaseURL string, engine SearchEngine) *SearchService {
	return &SearchService{
		repo:                 repo,
		storagePublicBaseURL: storagePublicBaseURL,
		engine:               engine,
	}
}

func (s *SearchService) Search(ctx context.Context, q, searchType string, currentUserID *string, limit int, cursorStr string) (*views.SearchResponse, error) {
	cleanQ, cleanType, cleanUserID, cleanLimit, offset, err := ValidateSearch(q, searchType, currentUserID, limit, cursorStr)
	if err != nil {
		return nil, err
	}

	switch cleanType {
	case "users":
		var users []*models.UserDetail
		var hasMore bool

		if s.engine != nil {
			var ids []string
			ids, hasMore, err = s.engine.SearchUsers(ctx, cleanQ, cleanLimit, offset)
			if err != nil {
				return nil, err
			}
			users, err = s.repo.GetUsersByIDs(ctx, ids)
			if err != nil {
				return nil, err
			}
		} else {
			users, err = s.repo.SearchUsers(ctx, cleanQ, cleanLimit+1, offset)
			if err != nil {
				return nil, err
			}
			hasMore = len(users) > cleanLimit
			if hasMore {
				users = users[:cleanLimit]
			}
		}

		return s.buildUsersSearchResponse(users, cleanLimit, offset, hasMore), nil

	case "posts":
		var posts []*models.PostDetail
		var hasMore bool

		if s.engine != nil {
			var ids []string
			ids, hasMore, err = s.engine.SearchPosts(ctx, cleanQ, cleanLimit, offset)
			if err != nil {
				return nil, err
			}
			posts, err = s.repo.GetPostsByIDs(ctx, ids, cleanUserID)
			if err != nil {
				return nil, err
			}
		} else {
			posts, err = s.repo.SearchPosts(ctx, cleanQ, cleanUserID, cleanLimit+1, offset)
			if err != nil {
				return nil, err
			}
			hasMore = len(posts) > cleanLimit
			if hasMore {
				posts = posts[:cleanLimit]
			}
		}

		return s.buildPostsSearchResponse(posts, cleanLimit, offset, hasMore), nil

	case "comments":
		var comments []*models.CommentDetail
		var hasMore bool

		if s.engine != nil {
			var ids []string
			ids, hasMore, err = s.engine.SearchComments(ctx, cleanQ, cleanLimit, offset)
			if err != nil {
				return nil, err
			}
			comments, err = s.repo.GetCommentsByIDs(ctx, ids)
			if err != nil {
				return nil, err
			}
		} else {
			comments, err = s.repo.SearchComments(ctx, cleanQ, cleanLimit+1, offset)
			if err != nil {
				return nil, err
			}
			hasMore = len(comments) > cleanLimit
			if hasMore {
				comments = comments[:cleanLimit]
			}
		}

		return s.buildCommentsSearchResponse(comments, cleanLimit, offset, hasMore), nil

	default:
		return nil, fmt.Errorf("%w: invalid search type '%s' (allowed: users, posts, comments)", ErrValidation, searchType)
	}
}

func nextSearchCursor(limit, offset int, hasMore bool) *string {
	if !hasMore {
		return nil
	}
	c := base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(offset + limit)))
	return &c
}

func (s *SearchService) buildUsersSearchResponse(users []*models.UserDetail, limit, offset int, hasMore bool) *views.SearchResponse {
	data := make([]views.PublicUserResponse, 0, len(users))
	for _, u := range users {
		var avatarURL *string
		if u.AvatarStorageKey != nil && *u.AvatarStorageKey != "" {
			url := fmt.Sprintf("%s/%s", s.storagePublicBaseURL, *u.AvatarStorageKey)
			avatarURL = &url
		}
		data = append(data, views.PublicUserResponse{
			ID:             u.ID,
			Username:       u.Username,
			DisplayName:    u.DisplayName,
			AvatarURL:      avatarURL,
			Role:           u.Role,
			FollowerCount:  u.FollowerCount,
			FollowingCount: u.FollowingCount,
			CreatedAt:      u.CreatedAt.Format(time.RFC3339),
		})
	}

	return &views.SearchResponse{
		Data: data,
		Pagination: views.PaginationMeta{
			NextCursor: nextSearchCursor(limit, offset, hasMore),
			Limit:      limit,
			HasMore:    hasMore,
		},
	}
}

func (s *SearchService) buildPostsSearchResponse(posts []*models.PostDetail, limit, offset int, hasMore bool) *views.SearchResponse {
	data := make([]views.PostResponse, 0, len(posts))
	for _, p := range posts {
		var avatarURL *string
		if p.AuthorAvatarStorageKey != nil && *p.AuthorAvatarStorageKey != "" {
			u := fmt.Sprintf("%s/%s", s.storagePublicBaseURL, *p.AuthorAvatarStorageKey)
			avatarURL = &u
		}
		author := views.PublicUserResponse{
			ID:             p.AuthorID,
			Username:       p.AuthorUsername,
			DisplayName:    p.AuthorDisplayName,
			AvatarURL:      avatarURL,
			Role:           p.AuthorRole,
			FollowerCount:  p.AuthorFollowerCount,
			FollowingCount: p.AuthorFollowingCount,
			CreatedAt:      p.AuthorCreatedAt.Format(time.RFC3339),
		}

		assets := make([]views.AssetResponse, 0, len(p.Assets))
		for _, a := range p.Assets {
			assets = append(assets, views.AssetResponse{
				ID:        a.ID,
				URL:       fmt.Sprintf("%s/%s", s.storagePublicBaseURL, a.StorageKey),
				MimeType:  a.MimeType,
				SizeBytes: a.SizeBytes,
				Status:    a.Status,
			})
		}

		data = append(data, views.PostResponse{
			ID:           p.ID,
			AuthorID:     p.AuthorID,
			Author:       &author,
			Body:         p.Body,
			Assets:       assets,
			LikeCount:    p.LikeCount,
			CommentCount: p.CommentCount,
			ShareCount:   p.ShareCount,
			Liked:        p.Liked,
			CreatedAt:    p.CreatedAt.Format(time.RFC3339),
		})
	}

	return &views.SearchResponse{
		Data: data,
		Pagination: views.PaginationMeta{
			NextCursor: nextSearchCursor(limit, offset, hasMore),
			Limit:      limit,
			HasMore:    hasMore,
		},
	}
}

func (s *SearchService) buildCommentsSearchResponse(comments []*models.CommentDetail, limit, offset int, hasMore bool) *views.SearchResponse {
	data := make([]views.CommentResponse, 0, len(comments))
	for _, c := range comments {
		var avatarURL *string
		if c.AuthorAvatarStorageKey != nil && *c.AuthorAvatarStorageKey != "" {
			u := fmt.Sprintf("%s/%s", s.storagePublicBaseURL, *c.AuthorAvatarStorageKey)
			avatarURL = &u
		}
		author := views.PublicUserResponse{
			ID:             c.AuthorID,
			Username:       c.AuthorUsername,
			DisplayName:    c.AuthorDisplayName,
			AvatarURL:      avatarURL,
			Role:           c.AuthorRole,
			FollowerCount:  c.AuthorFollowerCount,
			FollowingCount: c.AuthorFollowingCount,
			CreatedAt:      c.AuthorCreatedAt.Format(time.RFC3339),
		}

		data = append(data, views.CommentResponse{
			ID:        c.ID,
			PostID:    c.PostID,
			AuthorID:  c.AuthorID,
			Author:    &author,
			Body:      c.Body,
			CreatedAt: c.CreatedAt.Format(time.RFC3339),
		})
	}

	return &views.SearchResponse{
		Data: data,
		Pagination: views.PaginationMeta{
			NextCursor: nextSearchCursor(limit, offset, hasMore),
			Limit:      limit,
			HasMore:    hasMore,
		},
	}
}
