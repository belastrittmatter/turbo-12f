package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

func tinyPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{R: 200, G: uint8(x % 256), B: 30, A: 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func upload(t *testing.T, h handler, path string, v viewer, data []byte, pathValues map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "me.png")
	_, _ = fw.Write(data)
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	for k, val := range pathValues {
		req.SetPathValue(k, val)
	}
	rec := httptest.NewRecorder()
	h(rec, req, v)
	return rec
}

func TestAnUploadedPictureIsCroppedScaledAndServedOnlyWhileSomeoneUsesIt(t *testing.T) {
	f := newAccountFixture(t)
	f.addUser(t, "ada@example.com")
	ada := viewerOf(f, t, "ada@example.com")

	rec := upload(t, f.srv.setAccountAvatar, "/api/account/avatar", ada, tinyPNG(t, 640, 300), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
	}
	d := f.user(t, "ada@example.com").Avatar
	sha, ok := strings.CutPrefix(d, "blob:")
	if !ok || len(sha) != 64 {
		t.Fatalf("avatar = %q", d)
	}
	get := func(sum string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/avatar/"+sum, nil)
		r.SetPathValue("sha", sum)
		out := httptest.NewRecorder()
		f.srv.servePicture(out, r, ada)
		return out
	}
	served := get(sha)
	if served.Code != http.StatusOK || served.Header().Get("Content-Type") != "image/png" || !strings.Contains(served.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("serve: %d %v", served.Code, served.Header())
	}
	img, err := png.Decode(bytes.NewReader(served.Body.Bytes()))
	if err != nil || img.Bounds().Dx() != avatarSize || img.Bounds().Dy() != avatarSize {
		t.Fatalf("served picture: %v %v", err, img.Bounds())
	}
	other, err := f.srv.Home.DB.PutBlob(f.srv.ctx(), []byte("an evidence file"))
	if err != nil {
		t.Fatal(err)
	}
	if rec := get(other); rec.Code != http.StatusNotFound {
		t.Fatalf("an unused blob was served: %d", rec.Code)
	}
	if rec := get("../../etc/passwd"); rec.Code != http.StatusNotFound {
		t.Fatalf("a bad hash: %d", rec.Code)
	}
	if rec := postForm(f.srv.setAccountAvatar, "/api/account/avatar", ada, url.Values{"clear": {"1"}}, nil); rec.Code != http.StatusOK {
		t.Fatalf("clear: %d %s", rec.Code, rec.Body.String())
	}
	if rec := get(sha); rec.Code != http.StatusNotFound {
		t.Fatalf("a removed picture is still served: %d", rec.Code)
	}
}

func TestPicturesRefuseWhatIsNotAnImageOrTooBigAndPresetsMustExist(t *testing.T) {
	f := newAccountFixture(t)
	f.addUser(t, "ada@example.com")
	ada := viewerOf(f, t, "ada@example.com")
	if rec := upload(t, f.srv.setAccountAvatar, "/api/account/avatar", ada, []byte("<svg onload=alert(1)>"), nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("an SVG: %d %s", rec.Code, rec.Body.String())
	}
	if rec := upload(t, f.srv.setAccountAvatar, "/api/account/avatar", ada, bytes.Repeat([]byte{0}, maxAvatarUpload+1), nil); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("a huge file: %d %s", rec.Code, rec.Body.String())
	}
	if rec := postForm(f.srv.setAccountAvatar, "/api/account/avatar", ada, url.Values{"preset": {"nope"}}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("an unknown preset: %d", rec.Code)
	}
	if rec := postForm(f.srv.setAccountAvatar, "/api/account/avatar", ada, url.Values{"preset": {"apex"}}, nil); rec.Code != http.StatusOK || f.user(t, "ada@example.com").Avatar != "preset:apex" {
		t.Fatalf("a preset: %d %s", rec.Code, rec.Body.String())
	}
}

func TestATeamOwnerSetsTheTeamIconAndPeopleSharingATeamSeeEachOthersPictures(t *testing.T) {
	f := newAccountFixture(t)
	f.addUser(t, "ada@example.com")
	f.addUser(t, "kim@example.com")
	f.addUser(t, "eve@example.com")
	wt, err := f.acc.CreateTeam(f.user(t, "ada@example.com"), "", "Bakery", "")
	if err != nil {
		t.Fatal(err)
	}
	joinTeamForTest(t, f.acc, f.user(t, "ada@example.com"), wt.Slug, "kim@example.com", access.TeamDeveloper, access.InviteOptions{})
	ada, kim, eve := viewerOf(f, t, "ada@example.com"), viewerOf(f, t, "kim@example.com"), viewerOf(f, t, "eve@example.com")
	if rec := postForm(f.srv.setTeamIcon, "/api/t/"+wt.Slug+"/icon", kim, url.Values{"preset": {"podium"}}, map[string]string{"team": wt.Slug}); rec.Code != http.StatusForbidden {
		t.Fatalf("a member changed the icon: %d", rec.Code)
	}
	if rec := postForm(f.srv.setTeamIcon, "/api/t/"+wt.Slug+"/icon", ada, url.Values{"preset": {"podium"}}, map[string]string{"team": wt.Slug}); rec.Code != http.StatusOK {
		t.Fatalf("owner: %d %s", rec.Code, rec.Body.String())
	}
	if rec := postForm(f.srv.setAccountAvatar, "/api/account/avatar", kim, url.Values{"preset": {"lap"}}, nil); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	people := func(v viewer) string {
		rec := httptest.NewRecorder()
		f.srv.peoplePage(rec, httptest.NewRequest(http.MethodGet, "/api/people", nil), v)
		return rec.Body.String()
	}
	if got := people(ada); !strings.Contains(got, `"email":"kim@example.com"`) || !strings.Contains(got, `preset:lap`) {
		t.Fatalf("a teammate does not see kim: %s", got)
	}
	if got := people(eve); strings.Contains(got, "kim@example.com") || strings.Contains(got, "ada@example.com") || !strings.Contains(got, "eve@example.com") {
		t.Fatalf("a stranger sees people they share no team with: %s", got)
	}
}

func TestSquarePNGCenterCropsCompositesAndScalesFast(t *testing.T) {
	// Wide 600x200 NRGBA: left/right margins are red, center 200x200 is semi-transparent blue over white.
	img := image.NewNRGBA(image.Rect(0, 0, 600, 200))
	for y := range 200 {
		for x := range 600 {
			if x >= 200 && x < 400 {
				img.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 255, A: 128})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	outBytes, err := squarePNG(buf.Bytes())
	if err != nil {
		t.Fatalf("squarePNG(NRGBA): %v", err)
	}
	out, err := png.Decode(bytes.NewReader(outBytes))
	if err != nil {
		t.Fatal(err)
	}
	if out.Bounds().Dx() != avatarSize || out.Bounds().Dy() != avatarSize {
		t.Fatalf("bounds = %v, want %dx%d", out.Bounds(), avatarSize, avatarSize)
	}
	r, g, bl, a := out.At(128, 128).RGBA()
	// Semi-transparent blue over white -> R≈127, G≈127, B=255, A=255 (no red margin leaked).
	if r>>8 < 120 || r>>8 > 135 || g>>8 < 120 || g>>8 > 135 || bl>>8 < 250 || a>>8 != 255 {
		t.Fatalf("center pixel = (%d,%d,%d,%d), expected blue composited over white", r>>8, g>>8, bl>>8, a>>8)
	}

	// Paletted GIF path
	pal := image.NewPaletted(image.Rect(0, 0, 300, 400), color.Palette{color.RGBA{R: 10, G: 200, B: 30, A: 255}})
	var gifBuf bytes.Buffer
	if err := gif.Encode(&gifBuf, pal, nil); err != nil {
		t.Fatal(err)
	}
	gifOut, err := squarePNG(gifBuf.Bytes())
	if err != nil {
		t.Fatalf("squarePNG(GIF): %v", err)
	}
	decodedGif, err := png.Decode(bytes.NewReader(gifOut))
	if err != nil || decodedGif.Bounds().Dx() != avatarSize || decodedGif.Bounds().Dy() != avatarSize {
		t.Fatalf("gif output = %v (%v)", decodedGif, err)
	}

	// 12 MP JPEG (4000x3000 YCbCr) latency & crop check
	big := image.NewRGBA(image.Rect(0, 0, 4000, 3000))
	for y := range 3000 {
		off := y * big.Stride
		for x := range 4000 {
			if x >= 500 && x < 3500 {
				big.Pix[off] = 20
				big.Pix[off+1] = 180
				big.Pix[off+2] = 90
			} else {
				big.Pix[off] = 240
				big.Pix[off+1] = 20
				big.Pix[off+2] = 20
			}
			big.Pix[off+3] = 255
			off += 4
		}
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, big, &jpeg.Options{Quality: 75}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	jpgOut, err := squarePNG(jpgBuf.Bytes())
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("squarePNG(12MP JPEG): %v", err)
	}
	decodedJpg, err := png.Decode(bytes.NewReader(jpgOut))
	if err != nil || decodedJpg.Bounds().Dx() != avatarSize || decodedJpg.Bounds().Dy() != avatarSize {
		t.Fatalf("12MP output = %v (%v)", decodedJpg, err)
	}
	jr, jg, jb, _ := decodedJpg.At(128, 128).RGBA()
	if jg>>8 <= jr>>8 || jg>>8 <= jb>>8 {
		t.Fatalf("12MP center crop pixel = (%d,%d,%d), expected green center", jr>>8, jg>>8, jb>>8)
	}
	t.Logf("12MP JPEG squarePNG elapsed: %v", elapsed)

	// Small 16x16 image + non-zero Rect.Min sub-image + Gray path
	gray := image.NewGray(image.Rect(0, 0, 16, 16))
	for i := range gray.Pix {
		gray.Pix[i] = 100
	}
	var grayBuf bytes.Buffer
	if err := png.Encode(&grayBuf, gray); err != nil {
		t.Fatal(err)
	}
	grayOut, err := squarePNG(grayBuf.Bytes())
	if err != nil {
		t.Fatalf("squarePNG(16x16 Gray): %v", err)
	}
	decodedGray, err := png.Decode(bytes.NewReader(grayOut))
	if err != nil || decodedGray.Bounds().Dx() != avatarSize || decodedGray.Bounds().Dy() != avatarSize {
		t.Fatalf("gray output = %v (%v)", decodedGray, err)
	}
	gr, _, _, _ := decodedGray.At(10, 10).RGBA()
	if gr>>8 != 100 {
		t.Fatalf("gray pixel = %d, want 100", gr>>8)
	}

	sub := img.SubImage(image.Rect(200, 50, 350, 150))
	subDst := downscaleSquare(sub, 225, 50, 100)
	sr, _, sb, sa := subDst.At(128, 128).RGBA()
	if sr>>8 < 120 || sr>>8 > 135 || sb>>8 < 250 || sa>>8 != 255 {
		t.Fatalf("sub-image pixel = (%d,%d,%d), expected blue over white", sr>>8, sb>>8, sa>>8)
	}
}
