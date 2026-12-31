package app

import (
	"context"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scalable-url-shortener/backend/internal/developer"
	"scalable-url-shortener/backend/internal/httpx"
)

func TestRouteManifestIntegrity(t *testing.T) {
	manifest := RouteManifest()
	if len(manifest) == 0 {
		t.Fatal("route manifest must not be empty")
	}

	seen := make(map[string]struct{}, len(manifest))
	validMethods := map[string]bool{
		http.MethodGet: true, http.MethodPost: true, http.MethodPut: true, http.MethodDelete: true,
	}
	validAuth := map[AuthMode]bool{
		AuthPublic: true, AuthOptional: true, AuthRequired: true, AuthAdmin: true, AuthAPIKey: true,
	}

	for _, entry := range manifest {
		if !validMethods[entry.Method] {
			t.Fatalf("invalid HTTP method %q for %s", entry.Method, entry.Path)
		}
		if !strings.HasPrefix(entry.Path, "/") {
			t.Fatalf("route path must start with '/': %+v", entry)
		}
		if !validAuth[entry.Auth] {
			t.Fatalf("invalid auth mode %q for %s %s", entry.Auth, entry.Method, entry.Path)
		}
		if strings.TrimSpace(entry.Module) == "" {
			t.Fatalf("route missing module label: %+v", entry)
		}
		if entry.Auth == AuthAPIKey && strings.TrimSpace(entry.Scope) == "" {
			t.Fatalf("api_key route must declare a required scope: %+v", entry)
		}
		key := entry.Method + " " + entry.Path
		if _, dup := seen[key]; dup {
			t.Fatalf("duplicate route registration in manifest: %s", key)
		}
		seen[key] = struct{}{}
	}
}

func TestOpenAPIContractMatchesRouteManifest(t *testing.T) {
	spec := developer.BuildOpenAPISpec("https://example.com")
	paths, ok := spec["paths"].(map[string]any)
	if !ok || len(paths) == 0 {
		t.Fatal("OpenAPI spec must define paths")
	}

	manifest := make(map[string]RouteEntry)
	for _, r := range RouteManifest() {
		manifest[r.Method+" "+r.Path] = r
	}

	for path, rawOps := range paths {
		ops, ok := rawOps.(map[string]any)
		if !ok {
			t.Fatalf("OpenAPI path %q has invalid operations map", path)
		}
		for method := range ops {
			key := strings.ToUpper(method) + " " + path
			entry, exists := manifest[key]
			if !exists {
				t.Fatalf("OpenAPI contract drift: %s is not registered in RouteManifest()", key)
			}
			if strings.HasPrefix(path, "/api/v1/") && entry.Auth != AuthAPIKey {
				t.Fatalf("OpenAPI public v1 route %s must use AuthAPIKey, got %s", key, entry.Auth)
			}
		}
	}
}

func TestLayerBoundaries(t *testing.T) {
	// Ensure domain modules never import the composition root (internal/app),
	// and service/handler files never import pgxpool directly.
	internalRoot := filepath.Join("..")
	entries, err := os.ReadDir(internalRoot)
	if err != nil {
		t.Fatalf("read internal dir: %v", err)
	}

	fset := token.NewFileSet()
	for _, dir := range entries {
		if !dir.IsDir() || dir.Name() == "app" || dir.Name() == "database" {
			continue
		}
		pkgDir := filepath.Join(internalRoot, dir.Name())
		files, err := os.ReadDir(pkgDir)
		if err != nil {
			t.Fatalf("read package %s: %v", dir.Name(), err)
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
				continue
			}
			fullPath := filepath.Join(pkgDir, f.Name())
			parsed, err := parser.ParseFile(fset, fullPath, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", fullPath, err)
			}
			for _, imp := range parsed.Imports {
				impPath := strings.Trim(imp.Path.Value, `"`)
				if impPath == "scalable-url-shortener/backend/internal/app" {
					t.Fatalf("layer violation: %s must not import internal/app", fullPath)
				}
				if impPath == "github.com/jackc/pgx/v5/pgxpool" {
					if f.Name() == "service.go" || f.Name() == "handler.go" || f.Name() == "system.go" {
						t.Fatalf("repository layer violation: %s imports pgxpool directly", fullPath)
					}
				}
			}
		}
	}
}

func TestHealthEndpointContract(t *testing.T) {
	mux := http.NewServeMux()
	c := &Container{
		PingDB: func(context.Context) error { return nil },
	}
	c.registerSystemRoutes(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var okResp HealthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &okResp); err != nil || okResp.Status != "ok" {
		t.Fatalf("unexpected health body: %s (err=%v)", rec.Body.String(), err)
	}

	c.PingDB = func(context.Context) error { return errors.New("connection refused") }
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	var errResp httpx.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil || errResp.Error == "" {
		t.Fatalf("expected ErrorResponse contract on 503, got %s", rec.Body.String())
	}
}
