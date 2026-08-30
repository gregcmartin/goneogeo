package biosdata

import (
	"crypto/sha256"
	"fmt"
	"testing"
)

func TestBundledOpenBIOS(t *testing.T) {
	files := Files()
	if len(files) != 1 || files[0].Name != "neopenbios.bin" {
		t.Fatalf("embedded files = %v; want only neopenbios.bin", fileNames(files))
	}
	if len(files[0].Data) != 0x20000 {
		t.Fatalf("neopenbios.bin size = %d; want 131072", len(files[0].Data))
	}
	const wantSHA256 = "7c54aa1d218be8985dd4f57f32441c04572f5bf548769721ee9e6a40985dfb98"
	got := fmt.Sprintf("%x", sha256.Sum256(files[0].Data))
	if got != wantSHA256 {
		t.Fatalf("neopenbios.bin SHA-256 = %s; want %s", got, wantSHA256)
	}
}

func fileNames(files []File) []string {
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = f.Name
	}
	return names
}
