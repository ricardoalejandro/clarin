package api

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

func TestStatusShareVideoDuration(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " required")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for _, duration := range []string{"1", "60", "61"} {
		data, err := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=size=32x32:rate=1:duration="+duration, "-threads", "1", "-c:v", "mpeg4", "-movflags", "frag_keyframe+empty_moov", "-f", "mp4", "pipe:1").Output()
		if err != nil {
			t.Fatal(err)
		}
		if ok := validateSharedStatusVideo(ctx, data) == nil; ok != (duration != "61") {
			t.Errorf("duration %s accepted=%v", duration, ok)
		}
	}
	if validateSharedStatusVideo(ctx, []byte("invalid")) == nil {
		t.Fatal("invalid mp4")
	}
}
