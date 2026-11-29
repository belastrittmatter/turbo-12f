package cloudstate_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/cloudstate"
	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func TestJobsRoundTripAndAJobUnderWayCannotBeClaimedTwice(t *testing.T) {
	s := cloudstate.Open(recordtest.New(t))
	if _, ok, err := s.LoadJob("r-1"); err != nil || ok {
		t.Fatalf("LoadJob of nothing = %v, %v", ok, err)
	}
	first := cloudstate.JobRecord{Key: "r-1", RequestID: "r-1", Action: "ask", Project: "bakery", Status: "queued", StartedAt: 1700000000, Lines: []string{"queued"}}
	if ok, err := s.ClaimJob(first); err != nil || !ok {
		t.Fatalf("first claim = %v, %v", ok, err)
	}
	if ok, err := s.ClaimJob(first); err != nil || ok {
		t.Fatalf("a second claim of a queued job = %v, %v, want refused", ok, err)
	}
	got, ok, err := s.LoadJob("r-1")
	if err != nil || !ok || got.Action != "ask" || got.Status != "queued" || len(got.Lines) != 1 || got.UpdatedAt == 0 || !got.IsRunning() {
		t.Fatalf("LoadJob = %+v, %v, %v", got, ok, err)
	}

	got.Status, got.Conclusion, got.EndedAt = "completed", "success", 1700000100
	if err := s.SaveJob(got); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ClaimJob(first); err != nil || !ok {
		t.Fatalf("claim after the job completed = %v, %v", ok, err)
	}

	// A halted job is not running, so the conversation can be dispatched again.
	halted, _, _ := s.LoadJob("r-1")
	halted.Stopped = &cloudstate.HaltRecord{Job: "ask", By: "op", At: 1}
	if err := s.SaveJob(halted); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ClaimJob(first); err != nil || !ok {
		t.Fatalf("claim after a stop = %v, %v", ok, err)
	}
}

func TestTasksAndTheirImagesAreStagedReadAndCleared(t *testing.T) {
	s := cloudstate.Open(recordtest.New(t))
	src := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(src, []byte("pngdata"), 0o600); err != nil {
		t.Fatal(err)
	}
	paths, err := s.StageImages("r-1", []string{src}, os.ReadFile)
	if err != nil || len(paths) != 1 || paths[0] != "images/01/shot.png" {
		t.Fatalf("StageImages = %v, %v", paths, err)
	}
	if err := s.SaveTask("r-1", cloudstate.AskTask{Kind: "start", RequestID: "r-1", Text: "hello", Images: paths}); err != nil {
		t.Fatal(err)
	}
	task, ok, err := s.LoadTask("r-1")
	if err != nil || !ok || task.Text != "hello" || len(task.Images) != 1 {
		t.Fatalf("LoadTask = %+v, %v, %v", task, ok, err)
	}
	imgs, err := s.ReadImages("r-1", task.Images)
	if err != nil || !bytes.Equal(imgs[paths[0]], []byte("pngdata")) {
		t.Fatalf("ReadImages = %v, %v", imgs, err)
	}

	// Staging again replaces the images of the key.
	if paths, err = s.StageImages("r-1", nil, os.ReadFile); err != nil || len(paths) != 0 {
		t.Fatalf("restaging = %v, %v", paths, err)
	}
	if _, err := s.ReadImages("r-1", []string{"images/01/shot.png"}); err == nil {
		t.Fatal("an image outlived its restaging")
	}

	if err := s.SaveTask("r-2", cloudstate.AskTask{Kind: "answer", RequestID: "r-2"}); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearTask("r-1"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.LoadTask("r-1"); ok {
		t.Fatal("the task was not cleared")
	}
	if _, ok, _ := s.LoadTask("r-2"); !ok {
		t.Fatal("clearing one task removed another")
	}
}

func TestSnapshotsKeepWhatAPartialWriteLeavesOut(t *testing.T) {
	s := cloudstate.Open(recordtest.New(t))
	if _, ok, err := s.ReadSnapshot("bakery"); err != nil || ok {
		t.Fatalf("ReadSnapshot of nothing = %v, %v", ok, err)
	}
	if err := s.WriteSnapshot("bakery", cloudstate.Snapshot{Config: []byte(`{"name":"bakery"}`), Preferences: []byte(`{"a":1}`)}); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteSnapshot("bakery", cloudstate.Snapshot{StagingTree: "abc123"}); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteSnapshot("bakery", cloudstate.Snapshot{Config: []byte("not json at all")}); err != nil {
		t.Fatal(err)
	}
	snap, ok, err := s.ReadSnapshot("bakery")
	if err != nil || !ok || snap.StagingTree != "abc123" {
		t.Fatalf("ReadSnapshot = %+v, %v, %v", snap, ok, err)
	}
	if !bytes.Contains(snap.Config, []byte(`"bakery"`)) || !bytes.Contains(snap.Preferences, []byte(`1`)) {
		t.Fatalf("a partial write dropped the config or preferences: %s %s", snap.Config, snap.Preferences)
	}
}

func TestImportLoadsAnOldHomesJobsTasksImagesAndSnapshots(t *testing.T) {
	h := recordtest.New(t)
	home := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(home, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("cloud/jobs/r-1.json", `{"key":"r-1","request_id":"r-1","action":"run","status":"completed","conclusion":"success","started_at":1700000000,"updated_at":1700000050,"ended_at":1700000050}`)
	write("cloud/tasks/r-2.json", `{"kind":"start","request_id":"r-2","text":"hi","images":["cloud/tasks/r-2-images/01/a.png"]}`)
	write("cloud/tasks/r-2-images/01/a.png", "imgbytes")
	write("projects/bakery/config.json", `{"name":"bakery"}`)
	write("projects/bakery/meta.json", `{"staging_tree":"t1"}`)

	run := func() importer.Report {
		rep, err := importer.Run(context.Background(), h.DB, home, importer.Options{Only: []string{"cloud"}})
		if err != nil || rep.Failed() {
			t.Fatalf("import: %v %+v", err, rep)
		}
		return rep
	}
	run()
	run() // idempotent

	s := cloudstate.Open(h)
	job, ok, err := s.LoadJob("r-1")
	if err != nil || !ok || job.Conclusion != "success" || job.IsRunning() {
		t.Fatalf("job = %+v, %v, %v", job, ok, err)
	}
	task, ok, err := s.LoadTask("r-2")
	if err != nil || !ok || len(task.Images) != 1 || task.Images[0] != "images/01/a.png" {
		t.Fatalf("task = %+v, %v, %v", task, ok, err)
	}
	imgs, err := s.ReadImages("r-2", task.Images)
	if err != nil || string(imgs["images/01/a.png"]) != "imgbytes" {
		t.Fatalf("images = %v, %v", imgs, err)
	}
	snap, ok, err := s.ReadSnapshot("bakery")
	if err != nil || !ok || snap.StagingTree != "t1" || !bytes.Contains(snap.Config, []byte("bakery")) {
		t.Fatalf("snapshot = %+v, %v, %v", snap, ok, err)
	}
}
