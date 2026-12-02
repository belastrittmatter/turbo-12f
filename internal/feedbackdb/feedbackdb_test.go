package feedbackdb_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/feedbackdb"
	"github.com/huyle-gradion/turbo-12f/internal/imginput"
)

type fakeObjects struct {
	mu   sync.Mutex
	data map[string][]byte
}

func newObjects() *fakeObjects { return &fakeObjects{data: map[string][]byte{}} }

func (f *fakeObjects) Get(_ context.Context, key string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.data[key]
	if !ok {
		return nil, db.ErrNotFound
	}
	return b, nil
}

func (f *fakeObjects) Put(_ context.Context, key string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.data[key] = append([]byte(nil), data...)
	return nil
}

func picture(t *testing.T, c color.RGBA) imginput.Input {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, c)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	in, err := imginput.ValidateBytes("shot.png", buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func draft(email, key string) feedbackdb.Draft {
	return feedbackdb.Draft{Key: key, Email: email, WentWrong: "The Send button did nothing", Goal: "Answer a question", Team: "acme", Page: "/c/r-1", Browser: "Chrome 150"}
}

func TestMigrateIsIdempotentAndKeepsItsOwnTable(t *testing.T) {
	c := dbtest.Scratch(t)
	s := feedbackdb.New(c, nil)
	ctx := context.Background()
	did, err := s.Migrate(ctx)
	if err != nil || len(did) != feedbackdb.Latest() {
		t.Fatalf("first Migrate = %v, %v", did, err)
	}
	if did, err = s.Migrate(ctx); err != nil || len(did) != 0 {
		t.Fatalf("second Migrate = %v, %v; want nothing to do", did, err)
	}
	if v, err := s.Version(ctx); err != nil || v != feedbackdb.Latest() {
		t.Fatalf("Version = %d, %v", v, err)
	}
	if _, err := c.Query(ctx, `SELECT 1 FROM schema_migrations`); err == nil {
		t.Fatal("the feedback migrations created the factory's schema_migrations table")
	}
	if _, err := c.Query(ctx, `SELECT 1 FROM chat_migrations`); err == nil {
		t.Fatal("the feedback migrations created the chat database's bookkeeping table")
	}
}

func TestOpenFallsBackToTheFactoryDatabaseWhenNoURLIsSet(t *testing.T) {
	none := func(string) string { return "  " }
	if s, err := feedbackdb.Open(none, nil); s != nil || err != nil {
		t.Fatalf("Open without a URL or a factory = %v, %v; want nil, nil", s, err)
	}
	c := dbtest.Scratch(t)
	s, err := feedbackdb.Open(none, c)
	if err != nil || s == nil || s.DB() != c || s.Separate() {
		t.Fatalf("Open without a URL = %+v, %v; want a store on the factory client that is not separate", s, err)
	}
	if _, err := s.Post(context.Background(), draft("ada@example.com", "k"), nil); err != nil {
		t.Fatalf("Post on the factory database: %v", err)
	}
	own, err := feedbackdb.Open(func(k string) string {
		return map[string]string{feedbackdb.EnvURL: dbtest.URL(), feedbackdb.EnvSchema: c.Schema()}[k]
	}, nil)
	if err != nil || !own.Separate() {
		t.Fatalf("Open with %s = %+v, %v; want a separate store", feedbackdb.EnvURL, own, err)
	}
}

func TestPostStoresTheReportAndPicturesInTheDatabase(t *testing.T) {
	s := feedbackdb.New(dbtest.Scratch(t), nil)
	ctx := context.Background()
	shot := picture(t, color.RGBA{R: 255, A: 255})
	d := draft("ada@example.com", "k1")
	d.Suggestion = "Show a spinner"
	d.Name = "Ada"
	it, err := s.Post(ctx, d, []imginput.Input{shot})
	if err != nil {
		t.Fatal(err)
	}
	if it.Status != feedbackdb.StatusNew || it.WentWrong != d.WentWrong || it.Goal != d.Goal || it.Suggestion != "Show a spinner" || it.Team != "acme" || it.Page != "/c/r-1" || it.Email != "ada@example.com" {
		t.Fatalf("stored report = %+v", it)
	}
	if len(it.Pictures) != 1 || it.Pictures[0].Store != "db" || it.Pictures[0].MIME != "image/png" || it.Pictures[0].Bytes != len(shot.Data) {
		t.Fatalf("pictures = %+v", it.Pictures)
	}
	p, data, err := s.Picture(ctx, it.ID, 0)
	if err != nil || !bytes.Equal(data, shot.Data) || p.SHA != db.BlobHash(shot.Data) {
		t.Fatalf("Picture = %+v, %d bytes, %v; want the bytes that were sent", p, len(data), err)
	}
	if _, _, err := s.Picture(ctx, it.ID, 1); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("Picture past the last = %v, want ErrNotFound", err)
	}
	again, err := s.Post(ctx, d, []imginput.Input{shot})
	if err != nil || again.ID != it.ID {
		t.Fatalf("the same Key stored a second report: %+v, %v", again, err)
	}
}

func TestPostWithoutPicturesKeepsNoPictureRows(t *testing.T) {
	c := dbtest.Scratch(t)
	s := feedbackdb.New(c, nil)
	it, err := s.Post(context.Background(), draft("ada@example.com", "k"), nil)
	if err != nil || len(it.Pictures) != 0 {
		t.Fatalf("Post = %+v, %v", it, err)
	}
	res, err := c.Query(context.Background(), `SELECT count(*) FROM feedback_pictures`)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := res.Row(0).Scan(&n); err != nil || n != 0 {
		t.Fatalf("feedback_pictures rows = %d, %v", n, err)
	}
}

func TestPicturesGoToTheBucketWhenOneIsConfigured(t *testing.T) {
	c := dbtest.Scratch(t)
	objects := newObjects()
	s := feedbackdb.New(c, objects)
	ctx := context.Background()
	shot := picture(t, color.RGBA{G: 255, A: 255})
	it, err := s.Post(ctx, draft("ada@example.com", "k"), []imginput.Input{shot})
	if err != nil {
		t.Fatal(err)
	}
	key := "feedback/" + db.BlobHash(shot.Data)
	if !bytes.Equal(objects.data[key], shot.Data) || it.Pictures[0].Store != "r2" {
		t.Fatalf("objects = %v, picture = %+v; want the picture under %s", len(objects.data), it.Pictures, key)
	}
	res, err := c.Query(ctx, `SELECT count(*) FROM feedback_pictures`)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := res.Row(0).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a bucket picture was also stored in the database: %d rows, %v", n, err)
	}
	if _, data, err := s.Picture(ctx, it.ID, 0); err != nil || !bytes.Equal(data, shot.Data) {
		t.Fatalf("Picture from the bucket = %d bytes, %v", len(data), err)
	}
	objects.data[key] = []byte("tampered")
	if _, _, err := s.Picture(ctx, it.ID, 0); err == nil {
		t.Fatal("a picture that no longer matches its hash was served")
	}
	if _, _, err := feedbackdb.New(c, nil).Picture(ctx, it.ID, 0); err == nil {
		t.Fatal("a bucket picture was read by a process with no bucket")
	}
}

func TestAReportNeedsWhatWentWrongAndTheGoal(t *testing.T) {
	s := feedbackdb.New(dbtest.Scratch(t), nil)
	for field, mutate := range map[string]func(*feedbackdb.Draft){
		"wentWrong": func(d *feedbackdb.Draft) { d.WentWrong = "  \n" },
		"goal":      func(d *feedbackdb.Draft) { d.Goal = "" },
	} {
		d := draft("ada@example.com", "k-"+field)
		mutate(&d)
		_, err := s.Post(context.Background(), d, nil)
		var fe *feedbackdb.FieldError
		if !errors.As(err, &fe) || fe.Field != field {
			t.Errorf("Post without %s = %v, want a FieldError on it", field, err)
		}
	}
	long := draft("ada@example.com", "long")
	long.WentWrong = string(bytes.Repeat([]byte("x"), feedbackdb.MaxWentWrong+1))
	if _, err := s.Post(context.Background(), long, nil); err == nil {
		t.Error("an over-long report was accepted")
	}
	many := make([]imginput.Input, feedbackdb.MaxImages+1)
	for i := range many {
		many[i] = picture(t, color.RGBA{B: uint8(i), A: 255})
	}
	if _, err := s.Post(context.Background(), draft("ada@example.com", "many"), many); err == nil {
		t.Error("more pictures than the limit were accepted")
	}
}

func TestOnePersonCannotSendMoreThanTheHourlyLimit(t *testing.T) {
	s := feedbackdb.New(dbtest.Scratch(t), nil)
	ctx := context.Background()
	var first feedbackdb.Item
	for i := range feedbackdb.MaxPerHour {
		it, err := s.Post(ctx, draft("ada@example.com", "k"+string(rune('a'+i))), nil)
		if err != nil {
			t.Fatalf("report %d: %v", i+1, err)
		}
		if i == 0 {
			first = it
		}
	}
	if _, err := s.Post(ctx, draft("ada@example.com", "one-more"), nil); !errors.Is(err, feedbackdb.ErrRateLimited) {
		t.Fatalf("report over the limit = %v, want ErrRateLimited", err)
	}
	if it, err := s.Post(ctx, draft("ada@example.com", "ka"), nil); err != nil || it.ID != first.ID {
		t.Fatalf("a retry of a stored report over the limit = %+v, %v; want the stored one", it, err)
	}
	if _, err := s.Post(ctx, draft("grace@example.com", "k"), nil); err != nil {
		t.Fatalf("another person was limited by ada: %v", err)
	}
}

func TestListIsNewestFirstFiltersByStatusAndCounts(t *testing.T) {
	s := feedbackdb.New(dbtest.Scratch(t), nil)
	ctx := context.Background()
	var ids []int64
	for _, k := range []string{"a", "b", "c"} {
		it, err := s.Post(ctx, draft("ada@example.com", k), nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, it.ID)
	}
	if _, err := s.SetStatus(ctx, ids[0], feedbackdb.StatusDone, "op@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetStatus(ctx, ids[1], feedbackdb.StatusSeen, "op@example.com"); err != nil {
		t.Fatal(err)
	}
	all, err := s.List(ctx, "", 10)
	if err != nil || len(all) != 3 || all[0].ID != ids[2] || all[2].ID != ids[0] {
		t.Fatalf("List = %+v, %v; want newest first", all, err)
	}
	seen, err := s.List(ctx, feedbackdb.StatusSeen, 10)
	if err != nil || len(seen) != 1 || seen[0].ID != ids[1] || seen[0].StatusBy != "op@example.com" {
		t.Fatalf("List(seen) = %+v, %v", seen, err)
	}
	counts, err := s.Counts(ctx)
	if err != nil || counts["new"] != 1 || counts["seen"] != 1 || counts["done"] != 1 {
		t.Fatalf("Counts = %v, %v", counts, err)
	}
	if _, err := s.SetStatus(ctx, ids[0], "archived", "op@example.com"); err == nil {
		t.Fatal("an unknown status was accepted")
	}
	if _, err := s.SetStatus(ctx, 987654321, feedbackdb.StatusSeen, "op@example.com"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("SetStatus of a missing report = %v, want ErrNotFound", err)
	}
}
