package developer

import (
	"net/http"

	"scalable-url-shortener/backend/internal/httpx"
)

// BuildOpenAPISpec returns the OpenAPI 3.0.3 document for the Ringkas Public REST API.
func BuildOpenAPISpec(baseURL string) map[string]any {
	if baseURL == "" {
		baseURL = "http://localhost:8080"
	}
	return map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":       "Ringkas Public REST API",
			"version":     "1.0.0",
			"description": "Programmatic REST API for creating, managing, and analyzing shortened URLs. Authenticate with an API key via `X-API-Key` header or `Authorization: Bearer rk_live_...`.",
		},
		"servers": []map[string]any{
			{"url": baseURL, "description": "Current server"},
		},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"ApiKeyHeader": map[string]any{
					"type": "apiKey",
					"in":   "header",
					"name": "X-API-Key",
				},
				"BearerApiKey": map[string]any{
					"type":         "http",
					"scheme":       "bearer",
					"bearerFormat": "rk_live_...",
				},
			},
			"schemas": map[string]any{
				"CreateLinkRequest": map[string]any{
					"type":     "object",
					"required": []string{"originalUrl"},
					"properties": map[string]any{
						"originalUrl":  map[string]any{"type": "string", "example": "https://example.com/article"},
						"mode":         map[string]any{"type": "string", "enum": []string{"auto", "custom"}, "default": "auto"},
						"customAlias":  map[string]any{"type": "string", "example": "promo-2026"},
						"codeLength":   map[string]any{"type": "integer", "minimum": 5, "maximum": 10},
						"expiresAt":    map[string]any{"type": "string", "format": "date-time", "nullable": true},
						"password":     map[string]any{"type": "string", "nullable": true},
						"redirectCode": map[string]any{"type": "integer", "enum": []int{301, 302, 307}, "default": 302},
						"tags":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					},
				},
				"UpdateLinkRequest": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"originalUrl":  map[string]any{"type": "string"},
						"customAlias":  map[string]any{"type": "string"},
						"expiresAt":    map[string]any{"type": "string", "format": "date-time", "nullable": true},
						"password":     map[string]any{"type": "string", "nullable": true},
						"redirectCode": map[string]any{"type": "integer", "enum": []int{301, 302, 307}},
						"tags":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					},
				},
				"ShortURL": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id":           map[string]any{"type": "string", "format": "uuid"},
						"code":         map[string]any{"type": "string"},
						"originalUrl":  map[string]any{"type": "string"},
						"mode":         map[string]any{"type": "string"},
						"clicks":       map[string]any{"type": "integer"},
						"redirectCode": map[string]any{"type": "integer"},
						"isActive":     map[string]any{"type": "boolean"},
						"isExpired":    map[string]any{"type": "boolean"},
						"hasPassword":  map[string]any{"type": "boolean"},
						"expiresAt":    map[string]any{"type": "string", "format": "date-time", "nullable": true},
						"createdAt":    map[string]any{"type": "string", "format": "date-time"},
					},
				},
				"ErrorResponse": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"error": map[string]any{"type": "string"},
					},
				},
			},
		},
		"security": []map[string]any{
			{"ApiKeyHeader": []string{}},
			{"BearerApiKey": []string{}},
		},
		"paths": map[string]any{
			"/api/v1/links": map[string]any{
				"get": map[string]any{
					"summary":     "List short URLs",
					"description": "Requires scope `links:read`.",
					"parameters": []map[string]any{
						{"name": "search", "in": "query", "schema": map[string]any{"type": "string"}},
						{"name": "page", "in": "query", "schema": map[string]any{"type": "integer", "default": 1}},
						{"name": "pageSize", "in": "query", "schema": map[string]any{"type": "integer", "default": 20}},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Paginated list of short URLs"},
						"401": map[string]any{"description": "Missing or invalid API key"},
						"429": map[string]any{"description": "Rate limit or daily quota exceeded"},
					},
				},
				"post": map[string]any{
					"summary":     "Create a short URL",
					"description": "Requires scope `links:write`. Emits `link.created` webhook.",
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{
								"schema": map[string]any{"$ref": "#/components/schemas/CreateLinkRequest"},
							},
						},
					},
					"responses": map[string]any{
						"201": map[string]any{"description": "Short URL created"},
						"400": map[string]any{"description": "Validation error"},
						"409": map[string]any{"description": "Alias collision"},
					},
				},
			},
			"/api/v1/links/{id}": map[string]any{
				"get": map[string]any{
					"summary":     "Retrieve link details",
					"description": "Requires scope `links:read`.",
					"parameters":  []map[string]any{{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string", "format": "uuid"}}},
					"responses": map[string]any{
						"200": map[string]any{"description": "Short URL details"},
						"404": map[string]any{"description": "Not found"},
					},
				},
				"put": map[string]any{
					"summary":     "Update a short URL",
					"description": "Requires scope `links:write`. Emits `link.updated` webhook.",
					"parameters":  []map[string]any{{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string", "format": "uuid"}}},
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{
								"schema": map[string]any{"$ref": "#/components/schemas/UpdateLinkRequest"},
							},
						},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Updated"},
						"404": map[string]any{"description": "Not found"},
					},
				},
				"delete": map[string]any{
					"summary":     "Delete a short URL",
					"description": "Requires scope `links:write`. Emits `link.deleted` webhook.",
					"parameters":  []map[string]any{{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string", "format": "uuid"}}},
					"responses": map[string]any{
						"200": map[string]any{"description": "Deleted"},
						"404": map[string]any{"description": "Not found"},
					},
				},
			},
			"/api/v1/links/{id}/analytics": map[string]any{
				"get": map[string]any{
					"summary":     "Retrieve link analytics",
					"description": "Requires scope `analytics:read`.",
					"parameters": []map[string]any{
						{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string", "format": "uuid"}},
						{"name": "range", "in": "query", "schema": map[string]any{"type": "string", "enum": []string{"24h", "7d", "30d", "90d", "all"}}},
						{"name": "from", "in": "query", "schema": map[string]any{"type": "string", "example": "2026-12-01"}},
						{"name": "to", "in": "query", "schema": map[string]any{"type": "string", "example": "2026-12-30"}},
						{"name": "includeBots", "in": "query", "schema": map[string]any{"type": "boolean", "default": false}},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Analytics report"},
						"403": map[string]any{"description": "Forbidden"},
						"404": map[string]any{"description": "Not found"},
					},
				},
			},
			"/api/abuse/reports": map[string]any{
				"post": map[string]any{
					"summary":     "Submit abuse report",
					"description": "Public endpoint to report phishing, malware, or spam short links.",
					"security":    []map[string]any{},
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{
								"schema": map[string]any{
									"type":     "object",
									"required": []string{"code", "reason"},
									"properties": map[string]any{
										"code":          map[string]any{"type": "string", "example": "abc123"},
										"reason":        map[string]any{"type": "string", "enum": []string{"phishing", "malware", "spam", "scam", "copyright", "other"}},
										"details":       map[string]any{"type": "string"},
										"reporterEmail": map[string]any{"type": "string", "format": "email"},
									},
								},
							},
						},
					},
					"responses": map[string]any{
						"201": map[string]any{"description": "Abuse report received"},
					},
				},
			},
		},
	}
}

func OpenAPIHandler(baseURL string) http.HandlerFunc {
	spec := BuildOpenAPISpec(baseURL)
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=300")
		httpx.WriteJSON(w, http.StatusOK, spec)
	}
}
