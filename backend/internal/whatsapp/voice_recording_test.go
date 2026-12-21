package whatsapp

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func requireRecordingTools(t *testing.T) {
	t.Helper()
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required for synthetic browser recordings", tool)
		}
	}
}

// Output to a pipe, as a browser does, so WebM has no seekable duration.
func syntheticRecording(t *testing.T, source string, args ...string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	options := []string{"-v", "error", "-nostdin", "-threads", "1", "-f", "lavfi", "-i", source}
	options = append(options, args...)
	options = append(options, "pipe:1")
	data, err := exec.CommandContext(ctx, "ffmpeg", options...).Output()
	if err != nil {
		t.Fatalf("synthesizing recording: %v", err)
	}
	return data
}

func TestVoiceRecordingBrowserToProvider(t *testing.T) {
	requireRecordingTools(t)
	for _, tc := range []struct{ name, options string }{
		{"chrome-webm", "-c:a libopus -f webm"},
		{"safari-mp4", "-c:a aac -movflags +frag_keyframe+empty_moov+default_base_moof -f mp4"},
		{"firefox-ogg", "-ac 2 -c:a libopus -f ogg"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := syntheticRecording(t, "sine=frequency=608:duration=1.25", strings.Fields("-metadata title=private-browser-title "+tc.options)...)
			output, err := NormalizeVoiceRecording(t.Context(), bytes.NewReader(input), int64(len(input)))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.HasPrefix(output, []byte("OggS")) || bytes.Contains(output, []byte("private-browser-title")) || bytes.Equal(input, output) {
				t.Fatal("normalized recording must contain only the new Ogg stream")
			}
			a, err := prepareOutboundAudio(t.Context(), output, uploadRecording)
			if err != nil {
				t.Fatal(err)
			}
			envelope, err := preparedAudioMessage(&PreUploadedMedia{Audio: a, FileLength: uint64(len(output))}, true, nil)
			if err != nil || !envelope.GetPTT() || envelope.GetSeconds() != 2 || envelope.GetMimetype() != VoiceRecordingMIME {
				t.Fatalf("unexpected voice envelope: %v %+v", err, a)
			}
			retry, err := NormalizeVoiceRecording(t.Context(), bytes.NewReader(input), int64(len(input)))
			if err != nil || !bytes.Equal(retry, output) {
				t.Fatalf("same recording cannot deduplicate on retry: %v", err)
			}
		})
	}
}

func TestVoiceRecordingRejectsInvalidMedia(t *testing.T) {
	requireRecordingTools(t)
	const tone = "sine=frequency=600:duration=0.15"
	for _, tc := range []struct {
		name  string
		input []byte
	}{
		{"fake-ogg", []byte("OggS OpusHead invalid data")},
		{"wrong-codec", syntheticRecording(t, tone, "-c:a", "aac", "-f", "adts")},
		{"two-tracks", syntheticRecording(t, tone, "-map", "0:a", "-map", "0:a", "-c:a", "libopus", "-f", "webm")},
		{"video", syntheticRecording(t, tone, "-f", "lavfi", "-i", "color=c=black:s=32x32:d=0.15", "-c:v", "mpeg4", "-c:a", "aac", "-movflags", "+frag_keyframe+empty_moov", "-f", "mp4")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := NormalizeVoiceRecording(t.Context(), bytes.NewReader(tc.input), int64(len(tc.input)))
			requireAudioCode(t, err, "audio_invalid")
			if len(out) > 0 {
				t.Fatal("returned invalid bytes to storage")
			}
		})
	}
}

func TestVoiceRecordingDurationMeasuredFromSamples(t *testing.T) {
	requireRecordingTools(t)
	for _, tc := range []struct{ duration, code string }{{"600", ""}, {"604", "audio_too_long"}} {
		t.Run(tc.duration, func(t *testing.T) {
			input := syntheticRecording(t, "anullsrc=r=8000:cl=mono", "-t", tc.duration, "-c:a", "libopus", "-compression_level", "0", "-f", "webm")
			out, err := NormalizeVoiceRecording(t.Context(), bytes.NewReader(input), int64(len(input)))
			if tc.code != "" {
				requireAudioCode(t, err, tc.code)
				if len(out) != 0 {
					t.Fatal("oversize recording was clipped and accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			info, err := prepareOutboundAudio(t.Context(), out, uploadRecording)
			if err != nil || info.Seconds < 600 || info.Seconds > MaxVoiceRecordingSeconds {
				t.Fatalf("recording duration changed: %+v %v", info, err)
			}
		})
	}
}

type silentRecording struct{}

func (silentRecording) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func TestVoiceRecordingBoundsAndCleanup(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("PATH", dir)
	_, err := NormalizeVoiceRecording(t.Context(), strings.NewReader(""), 0)
	requireAudioCode(t, err, "audio_invalid")
	_, err = NormalizeVoiceRecording(t.Context(), io.LimitReader(silentRecording{}, MaxVoiceRecordingBytes+1), MaxVoiceRecordingBytes+1)
	requireAudioCode(t, err, "audio_too_large")
	_, err = NormalizeVoiceRecording(t.Context(), strings.NewReader("test"), 4)
	requireAudioCode(t, err, "audio_processor_unavailable")
	if files, err := os.ReadDir(dir); err != nil || len(files) > 0 {
		t.Fatal("abandoned recording after failure", err)
	}
	for i := 0; i < cap(voiceRecordingSlots); i++ {
		voiceRecordingSlots <- struct{}{}
		defer func() { <-voiceRecordingSlots }()
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	_, err = NormalizeVoiceRecording(ctx, strings.NewReader("test"), 4)
	requireAudioCode(t, err, "audio_preparation_timeout")
	if !voiceRecordingQueue.TryAcquire(voiceQueueBytes) {
		t.Fatal("failed conversions retained the memory reservation")
	}
	defer voiceRecordingQueue.Release(voiceQueueBytes)
	_, err = NormalizeVoiceRecording(t.Context(), strings.NewReader("test"), 4)
	requireAudioCode(t, err, "audio_processor_unavailable")
}

func TestVoiceRecordingAdmissionBySize(t *testing.T) {
	if recordingWeight(-1) != MaxVoiceRecordingBytes || recordingWeight(0) != MaxVoiceRecordingBytes {
		t.Fatal("unknown sizes must reserve a whole voice note")
	}
	if cap(voiceRecordingSlots) != 2 {
		t.Fatal("waiting requests must not increase encoder concurrency")
	}
	for i := 0; i < 50; i++ {
		n := recordingWeight(32 << 10)
		if !voiceRecordingQueue.TryAcquire(n) {
			t.Fatalf("short note %d could not wait for an encoder", i+1)
		}
		defer voiceRecordingQueue.Release(n)
	}
	// 50 MiB already reserved. A large recording cannot overcommit the
	// remaining 14 MiB even though the queue could fit more short notes.
	_, err := NormalizeVoiceRecording(t.Context(), strings.NewReader("test"), MaxVoiceRecordingBytes)
	requireAudioCode(t, err, "audio_processor_unavailable")
	if !voiceRecordingQueue.TryAcquire(14 << 20) {
		t.Fatal("short recordings used an unexpected allowance")
	}
	defer voiceRecordingQueue.Release(14 << 20)
	_, err = NormalizeVoiceRecording(t.Context(), strings.NewReader("test"), 1)
	requireAudioCode(t, err, "audio_processor_unavailable")
}
