package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/service"
)

func officeChatFixture(t *testing.T, main, subtype string) []byte {
	t.Helper()
	var data bytes.Buffer
	w := zip.NewWriter(&data)
	for _, p := range [][2]string{
		{"[Content_Types].xml", fmt.Sprintf(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/%s" ContentType="application/vnd.openxmlformats-officedocument.%s.main+xml"/></Types>`, main, subtype)},
		{main, "<root/>"},
	} {
		f, err := w.Create(p[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(p[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

// A synthetic CFB with a root directory and one 4096-byte Office stream.
func legacyOfficeChatFixture(stream string) []byte {
	const free, end = uint32(0xffffffff), uint32(0xfffffffe)
	data := make([]byte, 11*512)
	le := binary.LittleEndian
	copy(data, []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"))
	le.PutUint16(data[24:], 0x3e)
	le.PutUint16(data[26:], 3)
	le.PutUint16(data[28:], 0xfffe)
	le.PutUint16(data[30:], 9)
	le.PutUint16(data[32:], 6)
	le.PutUint32(data[44:], 1)
	le.PutUint32(data[48:], 1)
	le.PutUint32(data[56:], 4096)
	le.PutUint32(data[60:], end)
	le.PutUint32(data[68:], end)
	for i := 80; i < 1024; i += 4 {
		le.PutUint32(data[i:], free)
	}
	le.PutUint32(data[512:], 0xfffffffd)
	le.PutUint32(data[516:], end)
	for i := 2; i < 9; i++ {
		le.PutUint32(data[512+i*4:], uint32(i+1))
	}
	le.PutUint32(data[512+9*4:], end)
	entry := func(b []byte, name string, kind byte, child, sector, size uint32) {
		for i, r := range name {
			le.PutUint16(b[2*i:], uint16(r))
		}
		le.PutUint16(b[64:], uint16((len(name)+1)*2))
		b[66] = kind
		b[67] = 1
		le.PutUint32(b[68:], free)
		le.PutUint32(b[72:], free)
		le.PutUint32(b[76:], child)
		le.PutUint32(b[116:], sector)
		le.PutUint32(b[120:], size)
	}
	entry(data[1024:], "Root Entry", 5, 1, end, 0)
	entry(data[1152:], stream, 2, free, 2, 4096)
	return data
}

func TestMCPChatOfficeFormats(t *testing.T) {
	for _, tc := range []struct {
		ext  string
		data []byte
	}{
		{".docx", officeChatFixture(t, "word/document.xml", "wordprocessingml.document")},
		{".xlsx", officeChatFixture(t, "xl/workbook.xml", "spreadsheetml.sheet")},
		{".pptx", officeChatFixture(t, "ppt/presentation.xml", "presentationml.presentation")},
		{".doc", legacyOfficeChatFixture("WordDocument")},
		{".xls", legacyOfficeChatFixture("Workbook")},
		{".ppt", legacyOfficeChatFixture("PowerPoint Document")},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			for _, f := range []domain.MCPChatFile{{}, {Name: "informe" + tc.ext, MIME: "application/octet-stream"}, {Name: "informe" + tc.ext, MIME: domain.ChatAttachmentMIMEForExtension(tc.ext), AsDocument: true}} {
				info, err := validateMCPChatFile(f, tc.data)
				if err != nil || info.MediaType != "document" || info.ContentType != domain.ChatAttachmentMIMEForExtension(tc.ext) {
					t.Fatalf("got %+v; %v", info, err)
				}
			}
		})
	}
	for _, data := range [][]byte{legacyOfficeChatFixture("Unrelated Stream"), officeChatFixture(t, "slides/anything", "custom.type"), officeChatFixture(t, "xl/workbook.xml", "spreadsheetml.sheet")} {
		if _, err := validateMCPChatFile(domain.MCPChatFile{Name: "escrito.docx"}, data); err == nil {
			t.Fatal("wrong container passed as Word")
		}
	}
}

func TestMCPChatAttachmentModesAndLimits(t *testing.T) {
	var gifData bytes.Buffer
	img := image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.Black, color.White})
	if err := gif.Encode(&gifData, img, nil); err != nil {
		t.Fatal(err)
	}
	wav := []byte("RIFF\x26\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x80\x3e\x00\x00\x02\x00\x10\x00data\x02\x00\x00\x00\x00\x00")
	video := []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom")
	for _, tc := range []struct {
		name     string
		data     []byte
		document bool
		kind     string
	}{
		{"clip.gif", gifData.Bytes(), false, "gif"}, {"clip.gif", gifData.Bytes(), true, "document"},
		{"audio.wav", wav, false, "audio"}, {"audio.wav", wav, true, "document"},
		{"clip.mp4", video, false, "video"}, {"clip.mp4", video, true, ""},
		{"tabla.csv", []byte("a,b\n1,2\n"), false, "document"},
		{"informe.txt", []byte("hello"), false, "document"},
		{"ejecutable.exe", []byte("text"), false, ""}, {"texto.txt", []byte("<html><body>page</body></html>"), false, ""},
	} {
		info, err := validateMCPChatFile(domain.MCPChatFile{Name: tc.name, AsDocument: tc.document}, tc.data)
		if (err != nil) != (tc.kind == "") || info.MediaType != tc.kind {
			t.Errorf("%s/%t got %s, %v", tc.name, tc.document, info.MediaType, err)
		}
	}
	large := make([]byte, domain.MCPFileMaxBytes+1)
	copy(large, video)
	if _, err := validateMCPChatFile(domain.MCPChatFile{Name: "video.mp4"}, large[:domain.MCPChatVideoMaxBytes+1]); err == nil {
		t.Fatal("oversized video accepted")
	}
	if _, err := validateMCPChatFile(domain.MCPChatFile{Name: "file.txt"}, large); err == nil {
		t.Fatal("oversized file accepted")
	}
	for _, asDocument := range []bool{false, true} {
		_, err := (&Server{}).stageMCPChatFile(context.Background(), uuid.New(), domain.MCPChatFile{Name: "audio.wav", AsDocument: asDocument}, "unexpected caption", service.MCPFileDownload{Data: wav}, nil)
		if err == nil {
			t.Fatal("audio caption accepted")
		}
	}
}
