package api

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"os"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	metaImageBytes = 8 << 20
	metaVideoBytes = 50 << 20
)

// Bound concurrent resident file bytes and image decoders. Video probes
// also share the existing ffmpeg budget with the WhatsApp video editor.
var metaUploadSlots = make(chan struct{}, 2)
var errMetaMediaType = errors.New("Elige un archivo JPEG, PNG, MP4 o MOV válido.")
var errMetaMediaSize = errors.New("El límite es de 8 MiB por imagen y 50 MiB por vídeo.")

type metaFormat struct {
	extension, kind, mime string
	limit                 int64
}

func metaFormatFor(ext string) (metaFormat, bool) {
	switch ext {
	case ".jpeg", ".jpg":
		return metaFormat{".jpg", "image", "image/jpeg", metaImageBytes}, true
	case ".png":
		return metaFormat{".png", "image", "image/png", metaImageBytes}, true
	case ".mp4":
		return metaFormat{".mp4", "video", "video/mp4", metaVideoBytes}, true
	case ".mov":
		return metaFormat{".mov", "video", "video/quicktime", metaVideoBytes}, true
	}
	return metaFormat{}, false
}

func readMetaUpload(ctx context.Context, file *multipart.FileHeader, thumbnail *[]byte) (string, metaFormat, []byte, error) {
	name := path.Base(strings.ReplaceAll(strings.TrimSpace(file.Filename), "\\", "/"))
	format, ok := metaFormatFor(strings.ToLower(path.Ext(name)))
	if !ok || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 150 || strings.IndexFunc(name, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Cf)
	}) >= 0 {
		return "", metaFormat{}, nil, errMetaMediaType
	}
	if file.Size <= 0 || file.Size > format.limit {
		return "", metaFormat{}, nil, errMetaMediaSize
	}
	if raw := file.Header.Get("Content-Type"); raw != "" {
		content, _, err := mime.ParseMediaType(raw)
		if err != nil || (content != format.mime && content != "application/octet-stream") {
			return "", metaFormat{}, nil, errMetaMediaType
		}
	}
	stream, err := file.Open()
	if err != nil {
		return "", metaFormat{}, nil, err
	}
	defer stream.Close()
	data := make([]byte, file.Size)
	if _, err = io.ReadFull(stream, data); err != nil {
		return "", metaFormat{}, nil, errMetaMediaType
	}
	if format.kind == "image" {
		err = inspectMetaImage(format, data, thumbnail)
	} else {
		err = inspectMetaVideo(ctx, format, data)
	}
	if err != nil {
		return "", metaFormat{}, nil, err
	}
	return name, format, data, nil
}

func inspectMetaImage(format metaFormat, data []byte, thumbnail *[]byte) error {
	if (format.extension == ".jpg" && !bytes.HasSuffix(data, []byte{0xff, 0xd9})) ||
		(format.extension == ".png" && !bytes.HasSuffix(data, []byte("IEND\xae\x42\x60\x82"))) {
		return errMetaMediaType
	}
	config, decode := jpeg.DecodeConfig, jpeg.Decode
	if format.extension == ".png" {
		config, decode = png.DecodeConfig, png.Decode
	}
	cfg, err := config(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 16_777_216 {
		return errMetaMediaType
	}
	// A valid signature or header alone does not prove the image decodes.
	r := bytes.NewReader(data)
	var pixels image.Image
	if pixels, err = decode(r); err != nil || r.Len() != 0 {
		return errMetaMediaType
	}
	if thumbnail != nil {
		*thumbnail = metaThumbnail(pixels)
	}
	return nil
}

// Validate all top-level ISO BMFF box lengths, a recognized major brand
// and the presence of video data before admitting any native probe.
func metaVideoContainer(data []byte, ext string) bool {
	if len(data) < 16 || string(data[4:8]) != "ftyp" {
		return false
	}
	switch string(data[8:12]) {
	case "qt  ":
		if ext != ".mov" {
			return false
		}
	case "isom", "iso2", "iso3", "iso4", "iso5", "iso6", "iso7", "iso8", "iso9", "mp41", "mp42", "avc1", "M4V ", "MSNV", "dash":
		if ext != ".mp4" {
			return false
		}
	default:
		return false
	}
	var movie, media bool
	for boxes := 0; len(data) > 0; boxes++ {
		if boxes >= 8192 || len(data) < 8 {
			return false
		}
		size := uint64(binary.BigEndian.Uint32(data))
		header := uint64(8)
		switch size {
		case 0:
			size = uint64(len(data))
		case 1:
			if len(data) < 16 {
				return false
			}
			size = binary.BigEndian.Uint64(data[8:])
			header = 16
		}
		if size < header || size > uint64(len(data)) {
			return false
		}
		switch string(data[4:8]) {
		case "ftyp":
			if boxes != 0 || size < header+8 {
				return false
			}
		case "moov":
			movie = true
		case "mdat":
			media = media || size > header
		}
		data = data[size:]
	}
	return movie && media
}

func inspectMetaVideo(parent context.Context, format metaFormat, data []byte) error {
	return inspectMediaTracks(parent, format, data, false)
}

func inspectCloudAV(parent context.Context, format metaFormat, data []byte) error {
	return inspectMediaTracks(parent, format, data, true)
}

// Never probe a playlist, remote URL, arbitrary demuxer or external data
// reference. The chat channel accepts a narrower codec set than publishing.
func inspectMediaTracks(parent context.Context, format metaFormat, data []byte, chat bool) error {
	mp3 := chat && format.extension == ".mp3"
	if mp3 {
		if len(data) < 4 || (!bytes.HasPrefix(data, []byte("ID3")) && !(data[0] == 0xff && data[1]&0xe0 == 0xe0)) {
			return errMetaMediaType
		}
	} else if !metaVideoContainer(data, format.extension) {
		return errMetaMediaType
	}
	select {
	case statusVideoRenderSlots <- struct{}{}:
		defer func() { <-statusVideoRenderSlots }()
	case <-parent.Done():
		return parent.Err()
	default:
		return errStatusVideoProcessorBusy
	}
	ctx, stop := context.WithTimeout(parent, 7*time.Second)
	defer stop()
	// ffprobe must seek to trailing moov atoms. Use an unguessable local
	// 0600 file. No URL, file name or process argument comes from the form.
	tmp, err := os.CreateTemp("", "clarin-meta-probe-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(data)
	closeErr := tmp.Close()
	if writeErr != nil || closeErr != nil {
		return errors.Join(writeErr, closeErr)
	}
	args := []string{"-v", "error", "-max_alloc", "33554432", "-threads", "1", "-max_streams", "8", "-protocol_whitelist", "file"}
	if mp3 {
		args = append(args, "-f", "mp3", "-codec_whitelist", "mp3,mp3float")
	} else {
		args = append(args, "-f", "mov", "-enable_drefs", "0", "-use_absolute_path", "0", "-codec_whitelist", "h264,hevc,aac", "-max_pixels", "16777216")
	}
	args = append(args, "-i", tmp.Name())
	if !chat {
		args = append(args, "-select_streams", "V:0")
	} else if mp3 {
		args = append(args, "-select_streams", "a")
	}
	args = append(args, "-read_intervals", "%+#50", "-count_frames", "-show_entries", "stream=codec_type,codec_name,width,height,nb_read_frames:format=duration", "-of", "json")
	cmd := exec.CommandContext(ctx, "ffprobe", args...)
	cmd.Env = []string{"LC_ALL=C"}
	var out bytes.Buffer
	cmd.Stdout = &out
	if err = cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) || ctx.Err() != nil {
			return err
		}
		return errMetaMediaType
	}
	var info struct {
		Streams []struct {
			Kind          string `json:"codec_type"`
			Codec         string `json:"codec_name"`
			Width, Height int
			Frames        string `json:"nb_read_frames"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if json.Unmarshal(out.Bytes(), &info) != nil {
		return errMetaMediaType
	}
	duration, _ := strconv.ParseFloat(info.Format.Duration, 64)
	if !(duration > 0 && duration <= 21600) {
		return errMetaMediaType
	}
	audio, video := 0, 0
	for _, stream := range info.Streams {
		frames, _ := strconv.ParseInt(stream.Frames, 10, 64)
		switch stream.Kind {
		case "video":
			video++
			if mp3 || (stream.Codec != "h264" && (chat || stream.Codec != "hevc")) || frames <= 0 || stream.Width <= 0 || stream.Height <= 0 || stream.Width > 8192 || stream.Height > 8192 {
				return errMetaMediaType
			}
		case "audio":
			audio++
			if !chat || mp3 && (stream.Codec != "mp3" || frames <= 0) || !mp3 && stream.Codec != "aac" {
				return errMetaMediaType
			}
		default:
			return errMetaMediaType
		}
	}
	if mp3 && audio != 1 || !mp3 && (video != 1 || audio > 1) {
		return errMetaMediaType
	}
	return nil
}
