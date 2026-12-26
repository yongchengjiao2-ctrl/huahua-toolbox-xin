package app

import (
	"fmt"
	"testing"

	"yingce/backend/internal/model"
)

// HC-12：采用接口与调度循环同时为同一段补抽尾帧。两者拿到的是同一版本的快照；
// 一方失败先写入 failed+原因、另一方随后成功时，段不能停在「failed 且没有原因」。
func TestHC12ConcurrentTailBackfillFailureThenSuccessEndsReady(t *testing.T) {
	svc, fake := newDramaTestService(t)
	const user = "usr-drama"
	video := fake.resource(user, "video", "video/mp4")
	snapshot := model.DramaSegment{ID: "hc12-seg", ProjectID: "hc12-project", EpisodeID: "hc12-episode", SegmentIndex: 1, Revision: 1, VideoResourceID: video, VideoStatus: model.DramaMediaReady, VideoSeconds: 4}
	if err := fake.db.Create(&snapshot).Error; err != nil {
		t.Fatal(err)
	}

	svc.dramaTailFrameHook = func(string, string, int64) (string, error) { return "", fmt.Errorf("database is locked") }
	if err := svc.backfillDramaSegmentTail(user, snapshot); err != nil {
		t.Fatal(err)
	}
	var mid model.DramaSegment
	fake.db.First(&mid, "id = ?", snapshot.ID)
	if mid.VideoStatus != model.DramaMediaFailed || mid.VideoError == "" {
		t.Fatalf("失败一方应写入 failed 和原因：%q %q", mid.VideoStatus, mid.VideoError)
	}

	frame := fake.resource(user, "image", "image/png")
	svc.dramaTailFrameHook = func(string, string, int64) (string, error) { return frame, nil }
	if err := svc.backfillDramaSegmentTail(user, snapshot); err != nil {
		t.Fatal(err)
	}
	var got model.DramaSegment
	fake.db.First(&got, "id = ?", snapshot.ID)
	if got.VideoStatus != model.DramaMediaReady || got.VideoError != "" || got.TailFrameResourceID != frame {
		t.Fatalf("成功一方写回后应为 ready、无原因、有尾帧：status=%q error=%q tail=%q", got.VideoStatus, got.VideoError, got.TailFrameResourceID)
	}

	// 成功之后再到达的失败结果不能覆盖（尾帧已写，CAS 不命中）。
	svc.dramaTailFrameHook = func(string, string, int64) (string, error) { return "", fmt.Errorf("late failure") }
	if err := svc.backfillDramaSegmentTail(user, snapshot); err != nil {
		t.Fatal(err)
	}
	fake.db.First(&got, "id = ?", snapshot.ID)
	if got.VideoStatus != model.DramaMediaReady || got.TailFrameResourceID != frame {
		t.Fatalf("迟到的失败覆盖了成功结果：%q %q", got.VideoStatus, got.TailFrameResourceID)
	}
}
