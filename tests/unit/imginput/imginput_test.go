package imginput_test

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/imginput"
)

func encodePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func encodeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{G: 200, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func encodeGIF(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{color.Black, color.White})
	var buf bytes.Buffer
	if err := gif.Encode(&buf, img, nil); err != nil {
		t.Fatalf("encode gif: %v", err)
	}
	return buf.Bytes()
}

func minimalWebPLossless() []byte {
	payload := []byte{0x2f, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(4+4+4+len(payload)))
	buf.WriteString("WEBP")
	buf.WriteString("VP8L")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(payload)))
	buf.Write(payload)
	return buf.Bytes()
}

func TestValidateBytesAcceptsSupportedFormats(t *testing.T) {
	cases := []struct {
		name     string
		rawName  string
		data     []byte
		wantMIME string
		wantExt  string
	}{
		{"png", "mockup.png", encodePNG(t, 4, 4), "image/png", ".png"},
		{"jpeg", "photo.JPG", encodeJPEG(t, 4, 4), "image/jpeg", ".jpg"},
		{"gif", "anim.gif", encodeGIF(t, 4, 4), "image/gif", ".gif"},
		{"webp", "hero.webp", minimalWebPLossless(), "image/webp", ".webp"},
		{"no-extension", "clipboard", encodePNG(t, 2, 2), "image/png", ".png"},
		{"path-traversal", "../../weird name!(1).png", encodePNG(t, 2, 2), "image/png", ".png"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := imginput.ValidateBytes(tc.rawName, tc.data)
			if err != nil {
				t.Fatalf("ValidateBytes(%q): %v", tc.rawName, err)
			}
			if got.MIMEType != tc.wantMIME {
				t.Errorf("MIMEType = %q, want %q", got.MIMEType, tc.wantMIME)
			}
			if !strings.HasSuffix(got.Name, tc.wantExt) {
				t.Errorf("Name = %q, want suffix %q", got.Name, tc.wantExt)
			}
			if strings.Contains(got.Name, "..") || strings.ContainsAny(got.Name, `/\`) {
				t.Errorf("Name %q still contains unsafe path characters", got.Name)
			}
		})
	}
}

func TestValidateBytesRejectsUnsupportedAndCorruptFiles(t *testing.T) {
	cases := []struct {
		name    string
		rawName string
		data    []byte
	}{
		{"empty", "empty.png", nil},
		{"svg", "icon.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><circle r="10"/></svg>`)},
		{"elf-executable", "bin.png", []byte("\x7fELF\x02\x01\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00")},
		{"pe-executable", "app.exe", []byte("MZ\x90\x00\x03\x00\x00\x00")},
		{"text-renamed-png", "notes.png", []byte("hello this is plain text masquerading as a png")},
		{"corrupt-png-header", "bad.png", []byte("\x89PNG\r\n\x1a\ncorrupt")},
		{"corrupt-jpeg-header", "bad.jpg", []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x02}},
		{"corrupt-webp-header", "bad.webp", []byte("RIFF\x10\x00\x00\x00WEBPBAD!1234")},
		{"corrupt-gif-header", "bad.gif", []byte("GIF89a")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := imginput.ValidateBytes(tc.rawName, tc.data); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestValidateFileSizeAndBatchLimits(t *testing.T) {
	dir := t.TempDir()
	basePNG := encodePNG(t, 2, 2)

	exactCap := filepath.Join(dir, "exact.png")
	paddedExact := append(append([]byte{}, basePNG...), bytes.Repeat([]byte{0}, imginput.MaxBytes-len(basePNG))...)
	if err := os.WriteFile(exactCap, paddedExact, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := imginput.ValidateFile(exactCap); err != nil {
		t.Fatalf("exact 5 MiB limit should pass: %v", err)
	} else if len(got.Data) != imginput.MaxBytes {
		t.Fatalf("len = %d, want %d", len(got.Data), imginput.MaxBytes)
	}

	overCap := filepath.Join(dir, "oversized.png")
	paddedOver := append(append([]byte{}, basePNG...), bytes.Repeat([]byte{0}, imginput.MaxBytes+1-len(basePNG))...)
	if err := os.WriteFile(overCap, paddedOver, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := imginput.ValidateFile(overCap); err == nil {
		t.Fatal("file over 5 MiB limit should be rejected")
	}

	var fivePaths []string
	for i := range imginput.MaxPerTurn {
		p := filepath.Join(dir, "img-"+string(rune('a'+i))+".png")
		if err := os.WriteFile(p, basePNG, 0o600); err != nil {
			t.Fatal(err)
		}
		fivePaths = append(fivePaths, p)
	}
	got, err := imginput.ValidateFiles(fivePaths)
	if err != nil {
		t.Fatalf("5 valid images should pass: %v", err)
	}
	if len(got) != imginput.MaxPerTurn {
		t.Fatalf("got %d images, want %d", len(got), imginput.MaxPerTurn)
	}

	sixPaths := append(fivePaths, exactCap)
	if _, err := imginput.ValidateFiles(sixPaths); err == nil {
		t.Fatal("6 images should fail per-turn limit of 5")
	}
}
