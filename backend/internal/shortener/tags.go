package shortener

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/httpx"
)

const (
	MaxTagNameLength = 40
	MaxTagsPerLink   = 10
)

var (
	ErrTagNotFound = errors.New("tag tidak ditemukan")
	ErrTagTaken    = errors.New("tag dengan nama tersebut sudah ada")
	ErrInvalidTag  = errors.New("format tag tidak valid")

	tagWhitespacePattern = regexp.MustCompile(`\s+`)
	tagSlugInvalidChars  = regexp.MustCompile(`[^a-z0-9]+`)
)

type Tag struct {
	ID        string    `json:"id"`
	UserID    string    `json:"userId,omitempty"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	LinkCount int       `json:"linkCount,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type CreateTagRequest struct {
	Name string `json:"name"`
}

type UpdateLinkTagsRequest struct {
	Tags []string `json:"tags"`
}

type TagListResponse struct {
	Tags []Tag `json:"tags"`
}

type TagResponse struct {
	Message string `json:"message"`
	Tag     Tag    `json:"tag"`
}

type LinkTagsResponse struct {
	Message string `json:"message"`
	URLID   string `json:"urlId"`
	Tags    []Tag  `json:"tags"`
}

// NormalizeTagName cleans whitespace and validates tag length.
func NormalizeTagName(raw string) (name string, slug string, err error) {
	cleaned := tagWhitespacePattern.ReplaceAllString(strings.TrimSpace(raw), " ")
	if cleaned == "" {
		return "", "", errors.New("Nama tag wajib diisi.")
	}
	if len([]rune(cleaned)) > MaxTagNameLength {
		return "", "", fmt.Errorf("Nama tag maksimal %d karakter.", MaxTagNameLength)
	}

	slug = strings.ToLower(cleaned)
	slug = tagSlugInvalidChars.ReplaceAllString(slug, "-")
	slug = strings.Trim(slug, "-")
	if slug == "" {
		return "", "", errors.New("Nama tag harus mengandung setidaknya satu huruf atau angka.")
	}
	return cleaned, slug, nil
}

// NormalizeTagInputs trims, validates, and deduplicates a list of tag names by slug.
func NormalizeTagInputs(raw []string) ([]Tag, error) {
	if len(raw) == 0 {
		return []Tag{}, nil
	}
	result := make([]Tag, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, entry := range raw {
		if strings.TrimSpace(entry) == "" {
			continue
		}
		name, slug, err := NormalizeTagName(entry)
		if err != nil {
			return nil, err
		}
		if _, dup := seen[slug]; dup {
			continue
		}
		seen[slug] = struct{}{}
		result = append(result, Tag{Name: name, Slug: slug})
		if len(result) > MaxTagsPerLink {
			return nil, fmt.Errorf("Maksimal %d tag per short URL.", MaxTagsPerLink)
		}
	}
	return result, nil
}

func (s *Service) ListTags(ctx context.Context, actorID string) ([]Tag, error) {
	tags, err := s.repo.ListTagsByUser(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if tags == nil {
		return []Tag{}, nil
	}
	return tags, nil
}

func (s *Service) CreateTag(ctx context.Context, actorID string, rawName string) (Tag, error) {
	name, slug, err := NormalizeTagName(rawName)
	if err != nil {
		return Tag{}, &auth.ValidationError{
			Message: err.Error(),
			Fields:  map[string]string{"name": err.Error()},
		}
	}
	return s.repo.CreateTag(ctx, actorID, name, slug)
}

func (s *Service) DeleteTag(ctx context.Context, actorID string, actorRole auth.Role, tagID string) error {
	trimmedID := strings.TrimSpace(tagID)
	if trimmedID == "" {
		return ErrTagNotFound
	}
	tag, err := s.repo.FindTagByID(ctx, trimmedID)
	if err != nil {
		return err
	}
	if actorRole != auth.RoleAdmin && tag.UserID != actorID {
		return ErrForbidden
	}
	return s.repo.DeleteTagByID(ctx, tag.ID)
}

func (s *Service) SetLinkTags(ctx context.Context, actorID string, actorRole auth.Role, linkID string, rawTags []string) ([]Tag, error) {
	trimmedID := strings.TrimSpace(linkID)
	if trimmedID == "" {
		return nil, ErrNotFound
	}
	item, err := s.repo.FindByID(ctx, trimmedID)
	if err != nil {
		return nil, err
	}
	if actorRole != auth.RoleAdmin && (item.UserID == nil || *item.UserID != actorID) {
		return nil, ErrForbidden
	}

	// Owner of the tags is the link owner (fallback to actor if admin is editing an orphan link).
	tagOwnerID := actorID
	if item.UserID != nil && *item.UserID != "" {
		tagOwnerID = *item.UserID
	}

	normalized, err := NormalizeTagInputs(rawTags)
	if err != nil {
		return nil, &auth.ValidationError{
			Message: err.Error(),
			Fields:  map[string]string{"tags": err.Error()},
		}
	}

	return s.repo.SetTagsForLink(ctx, tagOwnerID, item.ID, normalized)
}

func (h *Handler) ListTags(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}

	tags, err := h.service.ListTags(r.Context(), actorID)
	if err != nil {
		h.writeError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, TagListResponse{Tags: tags})
}

func (h *Handler) CreateTag(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}

	var req CreateTagRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	tag, err := h.service.CreateTag(r.Context(), actorID, req.Name)
	if err != nil {
		h.writeError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, TagResponse{
		Message: "Tag berhasil dibuat.",
		Tag:     tag,
	})
}

func (h *Handler) DeleteTag(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())

	if err := h.service.DeleteTag(r.Context(), actorID, actorRole, r.PathValue("id")); err != nil {
		h.writeError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, MessageResponse{Message: "Tag berhasil dihapus."})
}

func (h *Handler) UpdateLinkTags(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())
	targetID := r.PathValue("id")

	var req UpdateLinkTagsRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	tags, err := h.service.SetLinkTags(r.Context(), actorID, actorRole, targetID, req.Tags)
	if err != nil {
		h.writeError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, LinkTagsResponse{
		Message: "Tag short URL berhasil diperbarui.",
		URLID:   targetID,
		Tags:    tags,
	})
}
