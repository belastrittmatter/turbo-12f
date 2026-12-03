package ui

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

const (
	avatarSize      = 256
	maxAvatarUpload = 4 << 20
	maxAvatarPixels = 40_000_000
)

var avatarHashRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

var errAvatarImage = errors.New("that picture could not be read; upload a PNG, JPEG or GIF")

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
	if side < 1 {
		return nil, errAvatarImage
	}
	x0, y0 := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	dst := downscaleSquare(src, x0, y0, side)
	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// downscaleSquare box-averages the centered side×side crop of src into an opaque avatarSize×avatarSize NRGBA
// composited over white. It reuses one horizontal RGBA strip per output row via image/draw fast paths so every
// image format (YCbCr, NRGBA, RGBA, Paletted, Gray, 16-bit, sub-images) avoids per-pixel interface boxing.
func downscaleSquare(src image.Image, x0, y0, side int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, avatarSize, avatarSize))
	maxStripH := max(1, (side+avatarSize-1)/avatarSize)
	strip := image.NewRGBA(image.Rect(0, 0, side, maxStripH))
	opaque := isOpaqueImage(src)
	for y := range avatarSize {
		sy0, sy1 := y0+y*side/avatarSize, y0+(y+1)*side/avatarSize
		sy1 = max(sy1, sy0+1)
		h := sy1 - sy0
		rowRect := image.Rect(0, 0, side, h)
		if opaque {
			draw.Draw(strip, rowRect, src, image.Pt(x0, sy0), draw.Src)
		} else {
			fillWhite(strip.Pix[:h*strip.Stride])
			draw.Draw(strip, rowRect, src, image.Pt(x0, sy0), draw.Over)
		}
		dRow := y * dst.Stride
		for x := range avatarSize {
			sx0, sx1 := x*side/avatarSize, (x+1)*side/avatarSize
			sx1 = max(sx1, sx0+1)
			var r, g, bl uint64
			n := uint64(h * (sx1 - sx0))
			for row := range h {
				off := row*strip.Stride + sx0*4
				for sx := sx0; sx < sx1; sx++ {
					r += uint64(strip.Pix[off])
					g += uint64(strip.Pix[off+1])
					bl += uint64(strip.Pix[off+2])
					off += 4
				}
			}
			di := dRow + x*4
			dst.Pix[di] = uint8(r / n)
			dst.Pix[di+1] = uint8(g / n)
			dst.Pix[di+2] = uint8(bl / n)
			dst.Pix[di+3] = 255
		}
	}
	return dst
}

func isOpaqueImage(src image.Image) bool {
	switch src.(type) {
	case *image.YCbCr, *image.Gray, *image.Gray16, *image.CMYK:
		return true
	default:
		return false
	}
}

func fillWhite(pix []byte) {
	for i := range pix {
		pix[i] = 0xff
	}
}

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
		s.denyAccessErr(w, err, "only a team admin can change the team's icon")
		return
	}
	okJSON(w, fields{"notice": "Team icon saved.", "icon": d})
}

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
