package imginput

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	MaxBytes   = 5 << 20
	MaxPerTurn = 5
)

type Input struct {
	Name     string
	MIMEType string
	Data     []byte
}

var extForMIME = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

func IsValidMIME(mimeType string) bool {
	_, ok := extForMIME[mimeType]
	return ok
}

func ValidateBatchCount(n int) error {
	if n > MaxPerTurn {
		return fmt.Errorf("too many images attached (%d); maximum is %d per turn", n, MaxPerTurn)
	}
	return nil
}

func ValidateFile(path string) (Input, error) {
	f, err := os.Open(path)
	if err != nil {
		return Input{}, fmt.Errorf("image %q: %w", path, err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return Input{}, fmt.Errorf("image %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return Input{}, fmt.Errorf("image %q is not a regular file", path)
	}
	if info.Size() > MaxBytes {
		return Input{}, fmt.Errorf("%s exceeds 5 MiB limit (%d bytes)", filepath.Base(path), info.Size())
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if err != nil {
		return Input{}, fmt.Errorf("read image %q: %w", path, err)
	}
	return ValidateBytes(filepath.Base(path), data)
}

func ValidateFiles(paths []string) ([]Input, error) {
	if err := ValidateBatchCount(len(paths)); err != nil {
		return nil, err
	}
	out := make([]Input, 0, len(paths))
	for _, p := range paths {
		img, err := ValidateFile(p)
		if err != nil {
			return nil, err
		}
		out = append(out, img)
	}
	return out, nil
}

func ValidateBytes(rawName string, data []byte) (Input, error) {
	label := sanitizeLabel(rawName)
	if len(data) == 0 {
		return Input{}, fmt.Errorf("%s: image file is empty", label)
	}
	if len(data) > MaxBytes {
		return Input{}, fmt.Errorf("%s exceeds 5 MiB limit (%d bytes)", label, len(data))
	}
	mimeType, err := sniffImage(data)
	if err != nil {
		return Input{}, fmt.Errorf("%s: %w", label, err)
	}
	return Input{
		Name:     sanitizeName(rawName, mimeType),
		MIMEType: mimeType,
		Data:     data,
	}, nil
}

func sniffImage(data []byte) (string, error) {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err == nil && cfg.Width > 0 && cfg.Height > 0 {
			return "image/png", nil
		}
	case len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err == nil && cfg.Width > 0 && cfg.Height > 0 {
			return "image/jpeg", nil
		}
	case bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")):
		cfg, err := gif.DecodeConfig(bytes.NewReader(data))
		if err == nil && cfg.Width > 0 && cfg.Height > 0 {
			return "image/gif", nil
		}
	case isValidWebP(data):
		return "image/webp", nil
	}
	return "", fmt.Errorf("unsupported or corrupted image (allowed: PNG, JPEG, WebP, GIF)")
}

func isValidWebP(data []byte) bool {
	if len(data) < 20 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return false
	}
	riffSize := uint64(binary.LittleEndian.Uint32(data[4:8]))
	if riffSize < 12 || riffSize+8 > uint64(len(data)) {
		return false
	}
	chunkType := string(data[12:16])
	chunkSize := uint64(binary.LittleEndian.Uint32(data[16:20]))
	if chunkSize == 0 || 20+chunkSize > uint64(len(data)) {
		return false
	}
	switch chunkType {
	case "VP8 ":
		return chunkSize >= 10 && len(data) >= 30 && data[23] == 0x9d && data[24] == 0x01 && data[25] == 0x2a
	case "VP8L":
		return chunkSize >= 5 && len(data) >= 25 && data[20] == 0x2f
	case "VP8X":
		return chunkSize >= 10 && len(data) >= 30
	default:
		return false
	}
}

func sanitizeLabel(rawName string) string {
	base := filepath.Base(strings.ReplaceAll(rawName, "\\", "/"))
	base = strings.TrimSpace(base)
	if base == "" || base == "." || base == "/" {
		return "image"
	}
	return base
}

func sanitizeName(rawName, mimeType string) string {
	base := sanitizeLabel(rawName)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	var b strings.Builder
	prevDash := false
	for _, r := range stem {
		isSafe := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-'
		if isSafe {
			b.WriteRune(r)
			prevDash = false
			continue
		}
		if b.Len() > 0 && !prevDash {
			b.WriteByte('-')
			prevDash = true
		}
	}
	clean := strings.Trim(b.String(), "-_")
	if len(clean) > 64 {
		clean = strings.Trim(clean[:64], "-_")
	}
	if clean == "" {
		clean = "image"
	}
	return clean + extForMIME[mimeType]
}
