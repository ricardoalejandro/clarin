package api

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func metaImageFixture(t *testing.T, ext string) []byte {
	t.Helper()
	var out bytes.Buffer
	canvas := image.NewRGBA(image.Rect(0, 0, 48, 32))
	canvas.Set(15, 15, color.RGBA{R: 191, G: 147, B: 32, A: 255})
	var err error
	if ext == ".png" {
		err = png.Encode(&out, canvas)
	} else {
		err = jpeg.Encode(&out, canvas, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestMetaAssetThumbnails(t *testing.T) {
	for _, r := range []image.Rectangle{image.Rect(0, 0, 1400, 700), image.Rect(1, 1, 2, 8193), image.Rect(0, 0, 2700, 1), image.Rect(3, 4, 16, 11)} {
		data := metaThumbnail(image.NewNRGBA(r))
		decoded, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil || len(data) > 24<<10 || max(decoded.Bounds().Dx(), decoded.Bounds().Dy()) != min(224, max(r.Dx(), r.Dy())) {
			t.Fatal("thumbnail dimensions")
		}
		red, _, _, _ := decoded.At(0, 0).RGBA()
		if red < 0xfe00 {
			t.Fatal("transparent pixel rendered on black")
		}
	}
}

func TestMetaAssetFormats(t *testing.T) {
	jpegData, pngData := metaImageFixture(t, ".jpg"), metaImageFixture(t, ".png")
	jpegFormat, _ := metaFormatFor(".jpg")
	pngFormat, _ := metaFormatFor(".png")
	if inspectMetaImage(jpegFormat, jpegData, nil) != nil || inspectMetaImage(pngFormat, pngData, nil) != nil {
		t.Fatal("valid image rejected")
	}
	for _, bad := range [][]byte{pngData, jpegData[:len(jpegData)-2], append(bytes.Clone(jpegData), []byte("<script></script>")...), {0xff, 0xd8, 0xff, 0xd9}} {
		if inspectMetaImage(jpegFormat, bad, nil) == nil {
			t.Fatal("fake or malformed JPEG accepted")
		}
	}
	for _, bad := range [][]byte{jpegData, pngData[:len(pngData)-5], append(bytes.Clone(pngData), []byte("extra")...)} {
		if inspectMetaImage(pngFormat, bad, nil) == nil {
			t.Fatal("fake or malformed PNG accepted")
		}
	}
	for _, bad := range []multipart.FileHeader{
		{Filename: "confuso\u202E.png", Size: 10},
		{Filename: "foto.jpg", Size: metaImageBytes + 1},
		{Filename: "video.mp4", Size: metaVideoBytes + 1},
		{Filename: "video.mkv", Size: 10},
	} {
		if _, _, _, err := readMetaUpload(t.Context(), &bad, nil); err == nil {
			t.Fatal("invalid upload accepted")
		}
	}
	id := uuid.MustParse("30ec3507-8f7f-4666-9ef8-c114b60835ec")
	for _, ext := range []string{".jpg", ".png", ".mp4", ".mov"} {
		got, ok := metaFileID(id.String() + ext)
		if !ok || got != id {
			t.Fatal("canonical reference rejected")
		}
	}
	for _, bad := range []string{"../" + id.String() + ".png", id.String() + ".png.png", id.String() + ".jpeg", uuid.Nil.String() + ".jpg", strings.ToUpper(id.String()) + ".mov", id.String() + ".png?sig=x"} {
		if _, ok := metaFileID(bad); ok {
			t.Fatal("alternate forms must not resolve")
		}
	}
	if metaVideoContainer([]byte("\x00\x00\x00\x18ftypisom\x00\x00\x00\x00moovmdat"), ".mp4") {
		t.Fatal("invalid container accepted")
	}
}

func TestMetaAssetVideoProbe(t *testing.T) {
	for _, binary := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(binary); err != nil {
			t.Skip("ffmpeg and ffprobe required")
		}
	}
	for _, ext := range []string{".mp4", ".mov"} {
		filename := filepath.Join(t.TempDir(), "fixture"+ext)
		cmd := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=black:s=64x64:d=0.3",
			"-an", "-threads", "1", "-c:v", "libx264", "-pix_fmt", "yuv420p", filename)
		if err := cmd.Run(); err != nil {
			t.Fatalf("synthetic video %s failed %v", ext, err)
		}
		data, err := os.ReadFile(filename)
		if err != nil {
			t.Fatal(err)
		}
		format, _ := metaFormatFor(ext)
		if err = inspectMetaVideo(t.Context(), format, data); err != nil {
			t.Fatalf("valid %s rejected %v", ext, err)
		}
		wrong := ".mp4"
		if ext == wrong {
			wrong = ".mov"
		}
		if metaVideoContainer(data, wrong) || metaVideoContainer(data[:len(data)-1], ext) {
			t.Fatal("mislabeled or truncated video accepted")
		}
		corrupt := bytes.Clone(data)
		start := bytes.Index(corrupt, []byte("moov"))
		if start < 0 {
			t.Fatal("invalid fixture")
		}
		clear(corrupt[start+4:])
		if err = inspectMetaVideo(t.Context(), format, corrupt); err == nil {
			t.Fatal("video without decodable tracks accepted")
		}
	}
}
