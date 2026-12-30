package developer

import (
	"strings"
	"testing"
)

func TestOpenAPISpecValid(t *testing.T) {
	spec := BuildOpenAPISpec("https://ringkas.id")
	if spec["openapi"] != "3.0.3" {
		t.Fatalf("expected openapi 3.0.3, got %v", spec["openapi"])
	}
	paths, ok := spec["paths"].(map[string]any)
	if !ok {
		t.Fatal("missing paths map")
	}
	for _, p := range []string{"/api/v1/links", "/api/v1/links/{id}", "/api/v1/links/{id}/analytics"} {
		if _, exists := paths[p]; !exists {
			t.Fatalf("expected path %s in OpenAPI spec", p)
		}
	}
}

func TestWebhookValidationAndSignature(t *testing.T) {
	if _, err := validateWebhookURL("http://127.0.0.1:8080/hook"); err != ErrWebhookURLUnsafe {
		t.Fatalf("expected loopback URL to be rejected, got %v", err)
	}
	if _, err := validateWebhookURL("https://192.168.1.5/hook"); err != ErrWebhookURLUnsafe {
		t.Fatalf("expected private IP URL to be rejected, got %v", err)
	}
	if _, err := validateWebhookURL("https://example.com/webhooks/ringkas"); err != nil {
		t.Fatalf("expected valid public webhook URL, got %v", err)
	}
	sig := SignWebhookPayload("whsec_test", []byte(`{"event":"link.created"}`))
	if !strings.HasPrefix(sig, "sha256=") || len(sig) != len("sha256=")+64 {
		t.Fatalf("unexpected signature format: %q", sig)
	}
}
