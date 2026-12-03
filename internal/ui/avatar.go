package ui

import (
	"bytes"
	"errors"
	"image"
	"image/color"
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
	x0, y0 := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	dst := downscaleSquare(src, x0, y0, side)
	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// downscaleSquare box-averages the centered side×side crop of src into an opaque avatarSize×avatarSize NRGBA
// composited over white. Direct buffer paths avoid per-pixel color.Color interface boxing on multi-megapixel uploads.
func downscaleSquare(src image.Image, x0, y0, side int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, avatarSize, avatarSize))
	switch im := src.(type) {
	case *image.NRGBA:
		downscaleNRGBA(im, dst, x0, y0, side)
	case *image.RGBA:
		downscaleRGBA(im, dst, x0, y0, side)
	case *image.YCbCr:
		downscaleYCbCr(im, dst, x0, y0, side)
	case *image.Paletted:
		downscalePaletted(im, dst, x0, y0, side)
	case *image.Gray:
		downscaleGray(im, dst, x0, y0, side)
	default:
		downscaleGeneric(src, dst, x0, y0, side)
	}
	return dst
}

func downscaleNRGBA(src, dst *image.NRGBA, x0, y0, side int) {
	minX, minY, stride, pix := src.Rect.Min.X, src.Rect.Min.Y, src.Stride, src.Pix
	for y := range avatarSize {
		sy0, sy1 := y0+y*side/avatarSize, y0+(y+1)*side/avatarSize
		sy1 = max(sy1, sy0+1)
		dRow := y * dst.Stride
		for x := range avatarSize {
			sx0, sx1 := x0+x*side/avatarSize, x0+(x+1)*side/avatarSize
			sx1 = max(sx1, sx0+1)
			var r, g, bl, a uint64
			n := uint64((sy1 - sy0) * (sx1 - sx0))
			for sy := sy0; sy < sy1; sy++ {
				rowOff := (sy-minY)*stride + (sx0-minX)*4
				for sx := sx0; sx < sx1; sx++ {
					pa := uint64(pix[rowOff+3])
					r += uint64(pix[rowOff]) * pa
					g += uint64(pix[rowOff+1]) * pa
					bl += uint64(pix[rowOff+2]) * pa
					a += pa
					rowOff += 4
				}
			}
			denom := 255 * n
			white := 255 * (denom - a)
			di := dRow + x*4
			dst.Pix[di] = uint8((r + white) / denom)
			dst.Pix[di+1] = uint8((g + white) / denom)
			dst.Pix[di+2] = uint8((bl + white) / denom)
			dst.Pix[di+3] = 255
		}
	}
}

func downscaleRGBA(src *image.RGBA, dst *image.NRGBA, x0, y0, side int) {
	minX, minY, stride, pix := src.Rect.Min.X, src.Rect.Min.Y, src.Stride, src.Pix
	for y := range avatarSize {
		sy0, sy1 := y0+y*side/avatarSize, y0+(y+1)*side/avatarSize
		sy1 = max(sy1, sy0+1)
		dRow := y * dst.Stride
		for x := range avatarSize {
			sx0, sx1 := x0+x*side/avatarSize, x0+(x+1)*side/avatarSize
			sx1 = max(sx1, sx0+1)
			var r, g, bl, a uint64
			n := uint64((sy1 - sy0) * (sx1 - sx0))
			for sy := sy0; sy < sy1; sy++ {
				rowOff := (sy-minY)*stride + (sx0-minX)*4
				for sx := sx0; sx < sx1; sx++ {
					r += uint64(pix[rowOff])
					g += uint64(pix[rowOff+1])
					bl += uint64(pix[rowOff+2])
					a += uint64(pix[rowOff+3])
					rowOff += 4
				}
			}
			white := 255*n - a
			di := dRow + x*4
			dst.Pix[di] = uint8((r + white) / n)
			dst.Pix[di+1] = uint8((g + white) / n)
			dst.Pix[di+2] = uint8((bl + white) / n)
			dst.Pix[di+3] = 255
		}
	}
}

func downscaleYCbCr(src *image.YCbCr, dst *image.NRGBA, x0, y0, side int) {
	minX, minY := src.Rect.Min.X, src.Rect.Min.Y
	yPix, cbPix, crPix := src.Y, src.Cb, src.Cr
	yStride, cStride := src.YStride, src.CStride
	ratio := src.SubsampleRatio
	for y := range avatarSize {
		sy0, sy1 := y0+y*side/avatarSize, y0+(y+1)*side/avatarSize
		sy1 = max(sy1, sy0+1)
		dRow := y * dst.Stride
		for x := range avatarSize {
			sx0, sx1 := x0+x*side/avatarSize, x0+(x+1)*side/avatarSize
			sx1 = max(sx1, sx0+1)
			var r, g, bl uint64
			n := uint64((sy1 - sy0) * (sx1 - sx0))
			for sy := sy0; sy < sy1; sy++ {
				yRow := (sy-minY)*yStride + (sx0 - minX)
				var cRow int
				switch ratio {
				case image.YCbCrSubsampleRatio420, image.YCbCrSubsampleRatio440, image.YCbCrSubsampleRatio410:
					cRow = (sy/2 - minY/2) * cStride
				default:
					cRow = (sy - minY) * cStride
				}
				for sx := sx0; sx < sx1; sx++ {
					var ci int
					switch ratio {
					case image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio440:
						ci = cRow + (sx - minX)
					case image.YCbCrSubsampleRatio422, image.YCbCrSubsampleRatio420:
						ci = cRow + (sx/2 - minX/2)
					case image.YCbCrSubsampleRatio411, image.YCbCrSubsampleRatio410:
						ci = cRow + (sx/4 - minX/4)
					default:
						ci = src.COffset(sx, sy)
					}
					pr, pg, pb := color.YCbCrToRGB(yPix[yRow], cbPix[ci], crPix[ci])
					r += uint64(pr)
					g += uint64(pg)
					bl += uint64(pb)
					yRow++
				}
			}
			di := dRow + x*4
			dst.Pix[di] = uint8(r / n)
			dst.Pix[di+1] = uint8(g / n)
			dst.Pix[di+2] = uint8(bl / n)
			dst.Pix[di+3] = 255
		}
	}
}

func downscalePaletted(src *image.Paletted, dst *image.NRGBA, x0, y0, side int) {
	var lut [256][4]uint64
	for i, c := range src.Palette {
		if i >= len(lut) {
			break
		}
		pr, pg, pb, pa := c.RGBA()
		lut[i] = [4]uint64{uint64(pr), uint64(pg), uint64(pb), uint64(pa)}
	}
	minX, minY, stride, pix := src.Rect.Min.X, src.Rect.Min.Y, src.Stride, src.Pix
	for y := range avatarSize {
		sy0, sy1 := y0+y*side/avatarSize, y0+(y+1)*side/avatarSize
		sy1 = max(sy1, sy0+1)
		dRow := y * dst.Stride
		for x := range avatarSize {
			sx0, sx1 := x0+x*side/avatarSize, x0+(x+1)*side/avatarSize
			sx1 = max(sx1, sx0+1)
			var r, g, bl, a uint64
			n := uint64((sy1 - sy0) * (sx1 - sx0))
			for sy := sy0; sy < sy1; sy++ {
				rowOff := (sy-minY)*stride + (sx0 - minX)
				for sx := sx0; sx < sx1; sx++ {
					entry := lut[pix[rowOff]]
					r += entry[0]
					g += entry[1]
					bl += entry[2]
					a += entry[3]
					rowOff++
				}
			}
			white := 0xffff - a/n
			di := dRow + x*4
			dst.Pix[di] = uint8((r/n + white) >> 8)
			dst.Pix[di+1] = uint8((g/n + white) >> 8)
			dst.Pix[di+2] = uint8((bl/n + white) >> 8)
			dst.Pix[di+3] = 255
		}
	}
}

func downscaleGray(src *image.Gray, dst *image.NRGBA, x0, y0, side int) {
	minX, minY, stride, pix := src.Rect.Min.X, src.Rect.Min.Y, src.Stride, src.Pix
	for y := range avatarSize {
		sy0, sy1 := y0+y*side/avatarSize, y0+(y+1)*side/avatarSize
		sy1 = max(sy1, sy0+1)
		dRow := y * dst.Stride
		for x := range avatarSize {
			sx0, sx1 := x0+x*side/avatarSize, x0+(x+1)*side/avatarSize
			sx1 = max(sx1, sx0+1)
			var sum uint64
			n := uint64((sy1 - sy0) * (sx1 - sx0))
			for sy := sy0; sy < sy1; sy++ {
				rowOff := (sy-minY)*stride + (sx0 - minX)
				for sx := sx0; sx < sx1; sx++ {
					sum += uint64(pix[rowOff])
					rowOff++
				}
			}
			v := uint8(sum / n)
			di := dRow + x*4
			dst.Pix[di] = v
			dst.Pix[di+1] = v
			dst.Pix[di+2] = v
			dst.Pix[di+3] = 255
		}
	}
}

func downscaleGeneric(src image.Image, dst *image.NRGBA, x0, y0, side int) {
	for y := range avatarSize {
		sy0, sy1 := y0+y*side/avatarSize, y0+(y+1)*side/avatarSize
		sy1 = max(sy1, sy0+1)
		dRow := y * dst.Stride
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
			white := 0xffff - a/n
			di := dRow + x*4
			dst.Pix[di] = uint8((r/n + white) >> 8)
			dst.Pix[di+1] = uint8((g/n + white) >> 8)
			dst.Pix[di+2] = uint8((bl/n + white) >> 8)
			dst.Pix[di+3] = 255
		}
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
