package whatsapp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/semaphore"
)

// Both upload and manual send enforce these limits. Allow two seconds for
// the last MediaRecorder chunk and codec padding after the 10-minute cutoff.
const (
	MaxVoiceRecordingBytes   = 16 << 20
	MaxVoiceRecordingSeconds = 602
	VoiceRecordingMIME       = "audio/ogg; codecs=opus"
)

// Small voice notes can wait for an encoder without consuming a full
// recording's allowance. Charge at least 1 MiB per request to bound the
// number of waiting handlers, including when the file is only a few KiB.
const voiceQueueBytes = 64 << 20

var (
	voiceRecordingQueue = semaphore.NewWeighted(voiceQueueBytes)
	voiceRecordingSlots = make(chan struct{}, 2)
)

func recordingWeight(bufferedBytes int64) int64 {
	if bufferedBytes <= 0 {
		return MaxVoiceRecordingBytes
	}
	return max(1<<20, bufferedBytes)
}

func recordingInputOptions() []string {
	return []string{
		"-v", "error", "-max_alloc", "16777216", "-threads", "1",
		"-protocol_whitelist", "file", "-format_whitelist", "mov,matroska,ogg",
		"-codec_whitelist", "aac,opus", "-max_streams", "2",
		"-probesize", "1048576", "-analyzeduration", "2000000",
	}
}

// A browser can omit duration and final timestamps, especially in WebM.
// Inspect the actual streams here and measure the decoded recording below.
func recordingFormatAllowed(ctx context.Context, input string) (bool, error) {
	args := append(recordingInputOptions(), "-show_entries",
		"stream=codec_type,codec_name,channels:format=format_name", "-of", "json", input)
	cmd := exec.CommandContext(ctx, "ffprobe", args...)
	var output boundedAudioProbeOutput
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		return false, err
	}
	var probe audioProbeResult
	if json.Unmarshal(output.Bytes(), &probe) != nil || len(probe.Streams) != 1 {
		return false, nil
	}
	stream := probe.Streams[0]
	if stream.CodecType != "audio" || stream.Channels < 1 || stream.Channels > 2 {
		return false, nil
	}
	formats := strings.Split(probe.Format.Name, ",")
	return (stream.CodecName == "opus" && (slices.Contains(formats, "webm") || slices.Contains(formats, "ogg"))) ||
		(stream.CodecName == "aac" && slices.Contains(formats, "mp4")), nil
}

func recordingError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return audioPreparationError("audio_preparation_timeout", "No se pudo preparar la nota de voz a tiempo. Vuelve a intentarlo.")
	}
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return recordingUnavailable()
	}
	return audioPreparationError("audio_invalid", "La grabación no contiene audio válido. Vuelve a grabar la nota de voz.")
}

func recordingUnavailable() error {
	return audioPreparationError("audio_processor_unavailable", "No se pudo preparar la nota de voz. Vuelve a intentarlo.")
}

// NormalizeVoiceRecording returns only validated Ogg Opus. The caller must
// hash, reserve quota and store these bytes, never the original recording.
func NormalizeVoiceRecording(parent context.Context, src io.Reader, bufferedBytes int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	weight := recordingWeight(bufferedBytes)
	if !voiceRecordingQueue.TryAcquire(weight) {
		return nil, audioPreparationError("audio_processor_unavailable", "Estamos procesando otras notas de voz. Vuelve a intentarlo en unos segundos.")
	}
	defer voiceRecordingQueue.Release(weight)
	select {
	case voiceRecordingSlots <- struct{}{}:
		defer func() { <-voiceRecordingSlots }()
	case <-ctx.Done():
		return nil, recordingError(ctx, ctx.Err())
	}
	if ctx.Err() != nil {
		return nil, recordingError(ctx, ctx.Err())
	}
	tmp, err := os.MkdirTemp("", "clarin-voice-*")
	if err != nil {
		return nil, recordingUnavailable()
	}
	defer os.RemoveAll(tmp)
	input, output := filepath.Join(tmp, "input.bin"), filepath.Join(tmp, "voice.ogg")
	f, err := os.OpenFile(input, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, recordingUnavailable()
	}
	size, copyErr := io.Copy(f, io.LimitReader(src, MaxVoiceRecordingBytes+1))
	if err := f.Close(); err != nil || copyErr != nil {
		return nil, recordingUnavailable()
	}
	if size > MaxVoiceRecordingBytes {
		return nil, audioPreparationError("audio_too_large", "La nota de voz supera los 16 MB.")
	}
	if size == 0 {
		return nil, recordingError(ctx, nil)
	}
	if allowed, err := recordingFormatAllowed(ctx, input); err != nil || !allowed {
		return nil, recordingError(ctx, err)
	}

	// Rebuild the timeline from samples, not container timestamps. Stop one
	// second beyond the limit so an overlong input is rejected, never clipped.
	args := append(recordingInputOptions(),
		"-nostdin", "-xerror", "-filter_threads", "1", "-i", input,
		"-map", "0:a:0", "-vn", "-dn", "-sn", "-map_metadata", "-1", "-map_chapters", "-1",
		"-af", "asetpts=N/SR/TB", "-t", strconv.Itoa(MaxVoiceRecordingSeconds+1),
		"-ac", "1", "-ar", "48000", "-c:a", "libopus", "-b:a", "32k", "-application", "voip",
		"-compression_level", "2", "-threads", "1", "-fflags", "+bitexact", "-flags:a", "+bitexact",
		"-f", "ogg", "-fs", strconv.Itoa(MaxVoiceRecordingBytes), output)
	if err := exec.CommandContext(ctx, "ffmpeg", args...).Run(); err != nil {
		return nil, recordingError(ctx, err)
	}
	stat, err := os.Stat(output)
	if err != nil || stat.Size() <= 0 || stat.Size() >= MaxVoiceRecordingBytes {
		return nil, recordingError(ctx, err)
	}
	raw, err := runAudioProbe(ctx, output)
	if err != nil {
		return nil, recordingError(ctx, err)
	}
	verified, err := preparedAudioFromProbe(raw)
	if err != nil || !verified.VoiceCompatible || verified.Mimetype != VoiceRecordingMIME || verified.Channels != 1 {
		return nil, recordingError(ctx, err)
	}
	if verified.Seconds > MaxVoiceRecordingSeconds {
		return nil, audioPreparationError("audio_too_long", "Las notas de voz pueden durar hasta 10 minutos.")
	}
	data, err := os.ReadFile(output)
	if err != nil {
		return nil, recordingUnavailable()
	}
	return data, nil
}
