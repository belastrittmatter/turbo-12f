package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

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
	// A hash nobody uses is not served, even though the blob exists: the route cannot read other blobs.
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
	// Removing the picture takes it out of reach.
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
	if _, _, err := f.acc.InviteTeamMember(f.user(t, "ada@example.com"), wt.Slug, "kim@example.com", "member", access.InviteOptions{}); err != nil {
		t.Fatal(err)
	}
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
