package record_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

// A transcript compresses well, so its chunks are stored gzip; ReadFiles joins blob_chunks itself and must
// decode them, or every compressible request file reads back as damaged.
func TestReadFilesReturnsCompressedAndRawFilesIntact(t *testing.T) {
	home := recordtest.New(t)
	transcript := []byte(strings.Repeat(`{"type":"message","text":"the same line again"}`+"\n", 50000))
	tiny := []byte("ok")
	png := make([]byte, 4096)
	for i := range png {
		png[i] = byte(i*7919 + i>>3)
	}
	files := map[string][]byte{"sessions/transcript.jsonl": transcript, "tiny.txt": tiny, "shot.bin": png}
	for p, data := range files {
		if _, err := home.WriteFile("request:r-1", p, data); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}
	got, err := home.ReadFiles("request:r-1", []string{"sessions/transcript.jsonl", "tiny.txt", "shot.bin"})
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range files {
		if !bytes.Equal(got[p], want) {
			t.Fatalf("%s: read %d bytes, want %d identical bytes", p, len(got[p]), len(want))
		}
	}
}
