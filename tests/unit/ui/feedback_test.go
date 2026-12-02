package ui_test

import (
	"bytes"
	"context"
	"image/color"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/chatdb"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/feedbackdb"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

type memObjects struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (m *memObjects) Get(_ context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.data[key]
	if !ok {
		return nil, db.ErrNotFound
	}
	return b, nil
}

func (m *memObjects) Put(_ context.Context, key string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = data
	return nil
}

type reportView struct {
	ID        int64
	Status    string
	Email     string
	WentWrong string
	Goal      string
	Page      string
	Detail    string
	Version   string
	Pictures  []struct{ Name, MimeType, URL string }
}

type reportList struct {
	Status string
	Counts struct{ New, Seen, Done int }
	Items  []reportView
}

var reportFields = map[string]string{
	"key": "k-1", "wentWrong": "The Send button did nothing", "goal": "Answer a question", "suggestion": "Show a spinner",
	"team": "acme", "detail": "Blocked at QA", "page": "/c/r-1/conversation", "browser": "Chrome 150 on Linux", "clientTime": "2026-12-02T10:00:00Z",
}

func fieldsWith(fields map[string]string, kv ...string) map[string]string {
	out := map[string]string{}
	for k, v := range fields {
		out[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i]] = kv[i+1]
	}
	return out
}

func (a *app) feedbackList(session, query string) reportList {
	a.t.Helper()
	rec := a.get("/api/feedback"+query, session)
	if rec.Code != http.StatusOK {
		a.t.Fatalf("GET /api/feedback%s = %d %s", query, rec.Code, rec.Body.String())
	}
	return decode[reportList](a.t, rec)
}

func TestAnySignedInPersonSendsAReportWithPicturesAndOnlyOperatorsListIt(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	client := a.member(op, "client@example.com", "bakery-blog", "client")
	other := a.member(op, "other@example.com", "bakery-blog", "developer")
	shot := pngBytes(t, color.RGBA{R: 255, A: 255})

	rec := a.postMultipart("/api/feedback", reportFields, []uploadFile{{name: "../../shot.png", data: shot}}, client)
	if rec.Code != http.StatusOK {
		t.Fatalf("a client's report = %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.postMultipart("/api/feedback", reportFields, nil, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("a report without a session = %d", rec.Code)
	}
	if rec := a.get("/api/feedback", client); rec.Code != http.StatusNotFound {
		t.Fatalf("a client listing feedback = %d, want 404", rec.Code)
	}
	if rec := a.get("/api/feedback", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("listing feedback without a session = %d", rec.Code)
	}

	list := a.feedbackList(op, "")
	if len(list.Items) != 1 || list.Counts.New != 1 {
		t.Fatalf("list = %+v", list)
	}
	it := list.Items[0]
	if it.Email != "client@example.com" || it.Status != "new" || it.WentWrong != reportFields["wentWrong"] || it.Page != reportFields["page"] || it.Detail != "Blocked at QA" || len(it.Pictures) != 1 {
		t.Fatalf("item = %+v", it)
	}
	if strings.Contains(it.Pictures[0].Name, "/") {
		t.Fatalf("picture name %q keeps a path", it.Pictures[0].Name)
	}

	for who, session := range map[string]string{"the sender": client, "an operator": op} {
		img := a.get(it.Pictures[0].URL, session)
		if img.Code != http.StatusOK || !bytes.Equal(img.Body.Bytes(), shot) || img.Header().Get("Content-Type") != "image/png" || img.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s reading the picture = %d %q", who, img.Code, img.Header().Get("Content-Type"))
		}
	}
	if img := a.get(it.Pictures[0].URL, other); img.Code != http.StatusNotFound {
		t.Fatalf("another person reading the picture = %d, want 404", img.Code)
	}
	if img := a.get(it.Pictures[0].URL, ""); img.Code != http.StatusUnauthorized {
		t.Fatalf("the picture without a session = %d, want 401", img.Code)
	}
	if img := a.get("/api/feedback/"+"99999"+"/images/0", op); img.Code != http.StatusNotFound {
		t.Fatalf("a picture of no report = %d", img.Code)
	}
}

func TestAReportWithoutPicturesWorksAndNeedsTheCSRFToken(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	if rec := a.postMultipart("/api/feedback", reportFields, nil, op); rec.Code != http.StatusOK {
		t.Fatalf("report without pictures = %d %s", rec.Code, rec.Body.String())
	}
	rec := a.raw(http.MethodPost, "/api/feedback", url.Values{"wentWrong": {"x"}, "goal": {"y"}}, op, map[string]string{"Origin": a.origin})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("a report without the CSRF token = %d, want 403", rec.Code)
	}
	if it := a.feedbackList(op, "").Items; len(it) != 1 || len(it[0].Pictures) != 0 {
		t.Fatalf("items = %+v", it)
	}
}

func TestAReportNeedsBothRequiredFieldsAndNamesTheMissingOne(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	for field := range map[string]bool{"wentWrong": true, "goal": true} {
		rec := a.postMultipart("/api/feedback", fieldsWith(reportFields, field, "  "), nil, op)
		body := decode[struct {
			Error  string
			Fields map[string]string
		}](t, rec)
		if rec.Code != http.StatusBadRequest || body.Fields[field] == "" {
			t.Fatalf("report without %s = %d %+v", field, rec.Code, body)
		}
	}
	if got := a.feedbackList(op, ""); len(got.Items) != 0 {
		t.Fatalf("a refused report was stored: %+v", got.Items)
	}
}

func TestOnlyPngJpegWebpAndGifPicturesAreAccepted(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	for name, data := range map[string][]byte{"a.svg": svg, "b.png": []byte("not a picture at all"), "c.html": []byte("<script>alert(1)</script>"), "d.png": svg} {
		rec := a.postMultipart("/api/feedback", reportFields, []uploadFile{{name: name, data: data}}, op)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s accepted: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	tooMany := make([]uploadFile, 6)
	for i := range tooMany {
		tooMany[i] = uploadFile{name: "s.png", data: pngBytes(t, color.RGBA{B: uint8(i), A: 255})}
	}
	if rec := a.postMultipart("/api/feedback", reportFields, tooMany, op); rec.Code != http.StatusBadRequest {
		t.Errorf("six pictures accepted: %d", rec.Code)
	}
	if got := a.feedbackList(op, ""); len(got.Items) != 0 {
		t.Fatalf("a refused report was stored: %+v", got.Items)
	}
}

func TestTheEleventhReportInAnHourIsRefused(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	other := a.member(op, "other@example.com", "bakery-blog", "developer")
	for i := range feedbackdb.MaxPerHour {
		rec := a.postMultipart("/api/feedback", fieldsWith(reportFields, "key", "k"+string(rune('a'+i))), nil, op)
		if rec.Code != http.StatusOK {
			t.Fatalf("report %d = %d %s", i+1, rec.Code, rec.Body.String())
		}
	}
	rec := a.postMultipart("/api/feedback", fieldsWith(reportFields, "key", "one-more"), nil, op)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("report over the limit = %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.postMultipart("/api/feedback", reportFields, nil, other); rec.Code != http.StatusOK {
		t.Fatalf("another person's report = %d, the limit is per person", rec.Code)
	}
}

func TestAnOperatorTriagesReportsNewestFirstByStatus(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	client := a.member(op, "client@example.com", "bakery-blog", "client")
	for _, k := range []string{"first", "second"} {
		if rec := a.postMultipart("/api/feedback", fieldsWith(reportFields, "key", k, "wentWrong", "Problem "+k), nil, client); rec.Code != http.StatusOK {
			t.Fatalf("report %s = %d", k, rec.Code)
		}
	}
	list := a.feedbackList(op, "")
	if len(list.Items) != 2 || list.Items[0].WentWrong != "Problem second" || list.Status != "all" {
		t.Fatalf("list = %+v, want newest first", list)
	}
	id := list.Items[1].ID
	path := "/api/feedback/" + itoa(id) + "/status"
	if rec := a.post(path, url.Values{"status": {"done"}}, client); rec.Code != http.StatusForbidden {
		t.Fatalf("a client setting a status = %d, want 403", rec.Code)
	}
	if rec := a.post(path, url.Values{"status": {"archived"}}, op); rec.Code != http.StatusBadRequest {
		t.Fatalf("an unknown status = %d, want 400", rec.Code)
	}
	if rec := a.post(path, url.Values{"status": {"done"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("setting done = %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/feedback/424242/status", url.Values{"status": {"seen"}}, op); rec.Code != http.StatusNotFound {
		t.Fatalf("status of a missing report = %d, want 404", rec.Code)
	}
	done := a.feedbackList(op, "?status=done")
	if len(done.Items) != 1 || done.Items[0].ID != id || done.Counts.New != 1 || done.Counts.Done != 1 {
		t.Fatalf("done list = %+v", done)
	}
	if rec := a.get("/api/feedback?status=bogus", op); rec.Code != http.StatusBadRequest {
		t.Fatalf("a bogus filter = %d, want 400", rec.Code)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func multipartFields(t *testing.T, body *bytes.Buffer, fields map[string]string) string {
	t.Helper()
	mw := multipart.NewWriter(body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return mw.FormDataContentType()
}

func TestPicturesGoToTheBucketWhenTheServerHasOne(t *testing.T) {
	t.Parallel()
	objects := &memObjects{data: map[string][]byte{}}
	a := newApp(t, func(s *ui.Server) { s.Feedback = feedbackdb.New(dbtest.Scratch(t), objects) })
	op := a.operator()
	shot := pngBytes(t, color.RGBA{G: 255, A: 255})
	if rec := a.postMultipart("/api/feedback", reportFields, []uploadFile{{name: "s.png", data: shot}}, op); rec.Code != http.StatusOK {
		t.Fatalf("report = %d %s", rec.Code, rec.Body.String())
	}
	key := "feedback/" + db.BlobHash(shot)
	if !bytes.Equal(objects.data[key], shot) {
		t.Fatalf("bucket holds %d objects, none at %s", len(objects.data), key)
	}
	it := a.feedbackList(op, "").Items[0]
	if img := a.get(it.Pictures[0].URL, op); img.Code != http.StatusOK || !bytes.Equal(img.Body.Bytes(), shot) {
		t.Fatalf("picture from the bucket = %d", img.Code)
	}
}

func TestWhileTheFactoryDatabaseIsDownASignedInPersonCanStillReport(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	chat := chatdb.New(dbtest.Scratch(t))
	fbClient := dbtest.Scratch(t)
	fb, err := feedbackdb.Open(func(k string) string {
		return map[string]string{feedbackdb.EnvURL: dbtest.URL(), feedbackdb.EnvSchema: fbClient.Schema()}[k]
	}, nil)
	if err != nil || fb == nil {
		t.Fatalf("Open = %v, %v", fb, err)
	}
	offline := ui.ChatOnly(chat, fb, io.Discard)
	send := func(session string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		ct := multipartFields(t, &body, reportFields)
		req := httptest.NewRequest(http.MethodPost, a.origin+"/api/feedback", &body)
		req.Header.Set("Content-Type", ct)
		req.Header.Set("X-CSRF-Token", a.csrf(op))
		req.AddCookie(&http.Cookie{Name: ui.CookieName, Value: session})
		rec := httptest.NewRecorder()
		offline.ServeHTTP(rec, req)
		return rec
	}
	if rec := send(op); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("a report from a person the chat database does not know = %d, want 503", rec.Code)
	}
	if err := chat.Remember(context.Background(), chatdb.SessionKey(op), "", chatdb.Grant{Email: "lan@example.com", Operator: true}, time.Hour); err != nil {
		t.Fatal(err)
	}
	if rec := send(op); rec.Code != http.StatusOK {
		t.Fatalf("a report while the factory is down = %d %s", rec.Code, rec.Body.String())
	}
	items, err := fb.List(context.Background(), "", 10)
	if err != nil || len(items) != 1 || items[0].Email != "lan@example.com" {
		t.Fatalf("feedback database holds %+v, %v", items, err)
	}
}
