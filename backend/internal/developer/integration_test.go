package developer

import (
	"net"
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
	sigTs1 := SignWebhookPayloadAt("whsec_test", "1700000001", []byte(`{"event":"link.created"}`))
	sigTs2 := SignWebhookPayloadAt("whsec_test", "1700000002", []byte(`{"event":"link.created"}`))
	if !strings.HasPrefix(sigTs1, "sha256=") || sigTs1 == sigTs2 || sigTs1 == sig {
		t.Fatalf("expected distinct timestamped signatures, got %q vs %q", sigTs1, sigTs2)
	}
	for _, ipStr := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "100.64.0.1"} {
		if !isBlockedWebhookIP(net.ParseIP(ipStr)) {
			t.Fatalf("expected webhook IP %s to be blocked", ipStr)
		}
	}
	if isBlockedWebhookIP(net.ParseIP("93.184.216.34")) {
		t.Fatal("expected public webhook IP to be allowed")
	}
}
