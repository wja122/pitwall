package setup

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGinPortalServesMobileSetupPage(t *testing.T) {
	r := Handler(&Controller{status: Status{Phase: "hotspot"}})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Connect Pitwall") {
		t.Fatal("setup page missing")
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
}

func TestGinPortalReportsSetupState(t *testing.T) {
	r := Handler(&Controller{status: Status{Phase: "connecting", Network: "Workshop"}})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"phase":"connecting"`) {
		t.Fatalf("unexpected response: %d %s", w.Code, w.Body.String())
	}
}

func TestMatrixStubRendersSetupScreen(t *testing.T) {
	r := Handler(NewPreviewController())
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/matrix-preview.png", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("Content-Type = %q", got)
	}
	if len(w.Body.Bytes()) < 100 {
		t.Fatal("matrix image is unexpectedly small")
	}
}

func TestPreviewCanSimulateBLEConnection(t *testing.T) {
	controller := NewPreviewController()
	r := Handler(controller)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/preview/ble-connect", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if controller.renderer.activity != "ble" {
		t.Fatalf("activity = %q", controller.renderer.activity)
	}
}
