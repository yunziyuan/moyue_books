package utils

import (
	"os"
	"path/filepath"
	"testing"
)

func setupPathGuard(t *testing.T) (string, string) {
	t.Helper()
	t.Setenv("TRIM_PKGVAR", "")
	t.Setenv("TRIM_APPSHARE", "")
	t.Setenv("FNNAS_GATEWAY_SOCKET", "")
	t.Setenv("TRIM_API_TOKEN", "")
	t.Setenv("MB_FNOS_UID", "")

	base := t.TempDir()
	allowed := filepath.Join(base, "allowed")
	outside := filepath.Join(base, "allowed-other")
	if err := os.MkdirAll(allowed, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MB_ALLOWED_PATHS", allowed)
	return allowed, outside
}

func TestValidUserPathRejectsTraversalAndEncoding(t *testing.T) {
	allowed, _ := setupPathGuard(t)
	for _, p := range []string{
		filepath.Join(allowed, "..", "allowed-other", "a.txt"),
		allowed + "/%2e%2e%2fetc/passwd",
		allowed + `\\..\..\etc`,
		"relative/path",
	} {
		if _, err := ValidUserPath(p, AccessRead); err == nil {
			t.Fatalf("expected reject: %s", p)
		}
	}
}

func TestValidUserPathDirectoryBoundary(t *testing.T) {
	allowed, outside := setupPathGuard(t)
	if got, err := ValidUserPath(filepath.Join(allowed, "book.epub"), AccessRead); err != nil || !IsWithinRoot(allowed, got) {
		t.Fatalf("allowed path rejected: got=%q err=%v", got, err)
	}
	if _, err := ValidUserPath(filepath.Join(outside, "book.epub"), AccessRead); err != ErrPathForbidden {
		t.Fatalf("sibling prefix should be forbidden, got %v", err)
	}
}

func TestValidUserPathResolvesSymlink(t *testing.T) {
	allowed, outside := setupPathGuard(t)
	if err := os.Symlink(outside, filepath.Join(allowed, "link")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if _, err := ValidUserPath(filepath.Join(allowed, "link", "secret.txt"), AccessRead); err != ErrPathForbidden {
		t.Fatalf("symlink escape should be forbidden, got %v", err)
	}
}

func TestFnosModeRejectsFakeVolume(t *testing.T) {
	setupPathGuard(t)
	t.Setenv("TRIM_PKGVAR", "/vol1/@appdata/moyue")
	if _, err := ValidUserPath("/volume-fake/1000/books", AccessRead); err == nil {
		t.Fatal("fake volume prefix should be rejected")
	}
}
