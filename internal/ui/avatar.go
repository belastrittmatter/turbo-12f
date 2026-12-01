package ui

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"  // decoders for what people upload
	_ "image/jpeg" // decoders for what people upload
	"image/png"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

// Pictures: a person's avatar and a team's icon. Choosing a generated one only stores its name. An upload is decoded,
// cropped to a square, scaled to avatarSize and stored once in the blob store as a PNG, so whatever the person sent
// (any size, any metadata, a decoder bomb) never reaches another person's browser.

const (
	avatarSize      = 256
	maxAvatarUpload = 4 << 20
	maxAvatarPixels = 40_000_000
)

var avatarHashRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

var errAvatarImage = errors.New("that picture could not be read; upload a PNG, JPEG or GIF")

// squarePNG returns data cropped to its centre square and scaled to avatarSize, as a PNG.
func squarePNG(data []byte) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return nil, errAvatarImage
	}
	if cfg.Width*cfg.Height > maxAvatarPixels {
		return nil, errors.New("that picture is too large; upload one under 40 megapixels")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errAvatarImage
	}
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	x0, y0 := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	dst := image.NewNRGBA(image.Rect(0, 0, avatarSize, avatarSize))
	// Fill with white first so a transparent picture does not turn black.
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	for y := range avatarSize {
		sy0, sy1 := y0+y*side/avatarSize, y0+(y+1)*side/avatarSize
		sy1 = max(sy1, sy0+1)
		for x := range avatarSize {
			sx0, sx1 := x0+x*side/avatarSize, x0+(x+1)*side/avatarSize
			sx1 = max(sx1, sx0+1)
			var r, g, bl, a, n uint64
			for sy := sy0; sy < sy1; sy++ {
				for sx := sx0; sx < sx1; sx++ {
					pr, pg, pb, pa := src.At(sx, sy).RGBA()
					r, g, bl, a, n = r+uint64(pr), g+uint64(pg), bl+uint64(pb), a+uint64(pa), n+1
				}
			}
			// Premultiplied averages composited on white.
			alpha := a / n
			white := 0xffff - alpha
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8((r/n + white) >> 8), G: uint8((g/n + white) >> 8), B: uint8((bl/n + white) >> 8), A: 255,
			})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// pictureChoice reads what the person chose from the form: a generated one, a cleared one, or an uploaded file.
// It returns the descriptor to store.
func (s *Server) pictureChoice(w http.ResponseWriter, r *http.Request) (string, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAvatarUpload+(64<<10))
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(maxAvatarUpload); err != nil {
			deny(w, http.StatusRequestEntityTooLarge, "that picture is too large; upload one under 4 MB")
			return "", false
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			deny(w, http.StatusBadRequest, "choose a picture to upload")
			return "", false
		}
		defer f.Close()
		var raw bytes.Buffer
		if _, err := raw.ReadFrom(f); err != nil {
			deny(w, http.StatusBadRequest, "that picture could not be read")
			return "", false
		}
		if raw.Len() > maxAvatarUpload {
			deny(w, http.StatusRequestEntityTooLarge, "that picture is too large; upload one under 4 MB")
			return "", false
		}
		png, err := squarePNG(raw.Bytes())
		if err != nil {
			deny(w, http.StatusBadRequest, err.Error())
			return "", false
		}
		sum, err := s.Home.DB.PutBlob(s.ctx(), png)
		if err != nil {
			s.fail(w, err)
			return "", false
		}
		return "blob:" + sum, true
	}
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return "", false
	}
	if preset := strings.TrimSpace(r.PostFormValue("preset")); preset != "" {
		return "preset:" + preset, true
	}
	if r.PostFormValue("clear") == "1" {
		return "", true
	}
	deny(w, http.StatusBadRequest, "choose a generated picture, upload one, or remove yours")
	return "", false
}

func (s *Server) setAccountAvatar(w http.ResponseWriter, r *http.Request, v viewer) {
	d, ok := s.pictureChoice(w, r)
	if !ok {
		return
	}
	if err := s.Access.SetAvatar(v.User, d); err != nil {
		s.denyAccessErr(w, err, "")
		return
	}
	okJSON(w, fields{"notice": "Picture saved.", "avatar": d})
}

func (s *Server) setTeamIcon(w http.ResponseWriter, r *http.Request, v viewer) {
	d, ok := s.pictureChoice(w, r)
	if !ok {
		return
	}
	slug := strings.TrimSpace(r.PathValue("team"))
	if err := s.Access.SetTeamIcon(v.User, slug, d); err != nil {
		s.denyAccessErr(w, err, "only an Operator or team Owner can change the team's icon")
		return
	}
	okJSON(w, fields{"notice": "Team icon saved.", "icon": d})
}

// servePicture sends an uploaded picture. Only a hash that some account or team really uses is served, so the route
// cannot be used to read other blobs by their hash. The picture is addressed by its content hash, so the browser
// keeps it for good (immutable) and the server keeps it in the blob cache.
func (s *Server) servePicture(w http.ResponseWriter, r *http.Request, _ viewer) {
	sum := r.PathValue("sha")
	if !avatarHashRe.MatchString(sum) {
		notFound(w)
		return
	}
	st, err := s.Access.Read()
	if err != nil {
		s.fail(w, err)
		return
	}
	if !st.UsesPicture("blob:" + sum) {
		notFound(w)
		return
	}
	data, err := s.Home.DB.GetBlob(s.ctx(), sum)
	if err != nil {
		notFound(w)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	_, _ = w.Write(data)
}

type personView struct {
	Email  string `json:"email"`
	Handle string `json:"handle,omitempty"`
	Avatar string `json:"avatar,omitempty"`
}

type peoplePage struct {
	People []personView `json:"people"`
}

// peoplePageFor lists the people the viewer shares a team with, and themselves: who they may see a picture and a
// handle of anywhere in the app.
func (s *Server) peoplePage(w http.ResponseWriter, _ *http.Request, v viewer) {
	st, err := s.Access.Read()
	if err != nil {
		s.fail(w, err)
		return
	}
	known := map[string]bool{access.Normalize(v.User.Email): true}
	for _, wt := range st.VisibleTeams(v.User) {
		for email := range wt.Members {
			known[email] = true
		}
	}
	out := make([]personView, 0, len(known))
	for _, u := range st.Users {
		if known[u.Email] {
			out = append(out, personView{Email: u.Email, Handle: u.Handle, Avatar: u.Avatar})
		}
	}
	slices.SortFunc(out, func(a, b personView) int { return strings.Compare(a.Email, b.Email) })
	writeJSON(w, http.StatusOK, peoplePage{People: out})
}

type handleCheck struct {
	Handle     string `json:"handle"`
	Ok         bool   `json:"ok"`
	Reason     string `json:"reason,omitempty"`
	Suggestion string `json:"suggestion,omitempty"`
}

// handleCheckPage says whether a handle can be claimed while the person types it.
func (s *Server) handleCheckPage(w http.ResponseWriter, r *http.Request, v viewer) {
	st, err := s.Access.Read()
	if err != nil {
		s.fail(w, err)
		return
	}
	handle := access.NormalizeHandle(r.URL.Query().Get("handle"))
	ok, reason, suggestion := st.CheckHandle(v.User.Email, handle)
	writeJSON(w, http.StatusOK, handleCheck{Handle: handle, Ok: ok, Reason: reason, Suggestion: suggestion})
}
