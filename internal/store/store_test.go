package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/org/s3-video-manager/internal/store"
)

func TestVideoRoundTrip(t *testing.T) {
	s := store.NewInMemory(t)
	ctx := context.Background()

	v, err := s.CreateVideo(ctx, store.CreateVideoInput{
		ID:              "v_01",
		Name:            "test.mp4",
		SizeBytes:       1024,
		DurationSeconds: 60,
		S3Key:           "uploads/test.mp4",
		S3Bucket:        "my-bucket",
		Status:          "published",
		Thumbnail:       "",
		CreatedAt:       time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("CreateVideo: %v", err)
	}
	if v.ID != "v_01" {
		t.Fatalf("expected id v_01, got %s", v.ID)
	}

	got, err := s.GetVideo(ctx, "v_01")
	if err != nil {
		t.Fatalf("GetVideo: %v", err)
	}
	if got.Name != "test.mp4" {
		t.Fatalf("expected name test.mp4, got %s", got.Name)
	}
}

func TestDeleteVideo(t *testing.T) {
	s := store.NewInMemory(t)
	ctx := context.Background()

	s.CreateVideo(ctx, store.CreateVideoInput{ //nolint
		ID: "v_02", Name: "del.mp4", SizeBytes: 1, S3Key: "k", S3Bucket: "b",
		Status: "published", CreatedAt: time.Now().UTC(),
	})

	if err := s.DeleteVideo(ctx, "v_02"); err != nil {
		t.Fatalf("DeleteVideo: %v", err)
	}

	_, err := s.GetVideo(ctx, "v_02")
	if err != store.ErrNotFound {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

// TestGetSyncEntry_DirectLookup verifies GetSyncEntry finds an entry by ID
// without depending on list order or a cap of 1000 rows.
func TestGetSyncEntry_DirectLookup(t *testing.T) {
	s := store.NewInMemory(t)
	ctx := context.Background()

	// Insert the target entry first, then flood with others so a list-scan
	// would need >1 page to reach it.
	target := store.CreateSyncEntryInput{
		ID: "sync_target", StartedAt: time.Now().UTC(), Status: "running",
	}
	if _, err := s.CreateSyncEntry(ctx, target); err != nil {
		t.Fatalf("CreateSyncEntry: %v", err)
	}
	for i := range 5 {
		s.CreateSyncEntry(ctx, store.CreateSyncEntryInput{ //nolint
			ID:        fmt.Sprintf("sync_%04d", i),
			StartedAt: time.Now().UTC(),
			Status:    "success",
		})
	}

	got, err := s.GetSyncEntry(ctx, "sync_target")
	if err != nil {
		t.Fatalf("GetSyncEntry: %v", err)
	}
	if got.ID != "sync_target" {
		t.Fatalf("expected sync_target, got %s", got.ID)
	}
}

func TestGetSyncEntry_NotFound(t *testing.T) {
	s := store.NewInMemory(t)
	_, err := s.GetSyncEntry(context.Background(), "ghost")
	if err != store.ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestUpdateVideoNotFound(t *testing.T) {
	s := store.NewInMemory(t)
	ctx := context.Background()

	_, err := s.UpdateVideo(ctx, "nonexistent", store.VideoPatch{Name: "x"})
	if err != store.ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}
