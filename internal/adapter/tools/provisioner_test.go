package tools_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/tools"
)

func TestProvisionerSHA256VerificationAndExtraction(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// Build a deterministic in-memory zip containing fakebin.exe.
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	fw, err := zw.Create("fakebin.exe")
	if err != nil {
		t.Fatal(err)
	}
	const payload = "orbix-binary-payload-v1"
	_, _ = fw.Write([]byte(payload))
	_ = zw.Close()

	sum := sha256.Sum256(zipBuf.Bytes())
	goodSHA := hex.EncodeToString(sum[:])

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(zipBuf.Bytes())
	}))
	defer ts.Close()

	prov := tools.NewProvisioner(t.TempDir())

	// 1. Wrong SHA256 must be rejected before extraction.
	_, err = prov.InstallSpec(ctx, tools.ToolSpec{
		Name:       "fakebin",
		Version:    "1.0.0",
		URL:        ts.URL + "/fakebin.zip",
		SHA256:     strings.Repeat("0", 64),
		Format:     "zip",
		BinaryName: "fakebin.exe",
	})
	if err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("expected sha256 mismatch error, got %v", err)
	}

	// 2. Valid SHA256 installs binary atomically.
	installed, err := prov.InstallSpec(ctx, tools.ToolSpec{
		Name:       "fakebin",
		Version:    "1.0.0",
		URL:        ts.URL + "/fakebin.zip",
		SHA256:     goodSHA,
		Format:     "zip",
		BinaryName: "fakebin.exe",
	})
	if err != nil {
		t.Fatalf("install spec failed: %v", err)
	}
	got, err := os.ReadFile(installed)
	if err != nil || string(got) != payload {
		t.Fatalf("unexpected installed content: %q err=%v", string(got), err)
	}
}
