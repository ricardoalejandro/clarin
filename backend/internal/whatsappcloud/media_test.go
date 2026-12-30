package whatsappcloud

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	mediaToken  = "synthetic-media-token"
	mediaSecret = "synthetic-app-secret"
	mediaPhone  = "106540352242922"
	mediaID     = "103754329154363612"
)

func TestUploadMediaAndSendByID(t *testing.T) {
	const caption = "Sesión de otoño 🍂\nLima, Perú"
	for _, tc := range []struct {
		name, mime, kind, to, address string
	}{
		{"Portada del día.JPG", "image/jpeg", "image", "51999999999", "to"},
		{"portada.png", "image/png", "image", "PE.00ab789", "recipient"},
		{"Resumen 4.pdf", "application/pdf", "document", "US.ENT.00aZ19", "recipient"},
		{"resumen.mp4", "video/mp4", "video", "+16505550101", "to"},
		{"entrevista.mp3", "audio/mpeg", "audio", "PE.ABC789", "recipient"},
	} {
		t.Run(tc.mime, func(t *testing.T) {
			data := []byte("synthetic\x00data\r\nwith binary\xff")
			mac := hmac.New(sha256.New, []byte(mediaSecret))
			mac.Write([]byte(mediaToken))
			proof := hex.EncodeToString(mac.Sum(nil))
			var uploads, sends atomic.Int32
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer "+mediaToken ||
					r.URL.RawQuery != "appsecret_proof="+proof || r.ContentLength <= 0 || len(r.TransferEncoding) != 0 {
					t.Error("wrong method, authentication or transfer format")
				}
				switch r.URL.Path {
				case "/v27.0/" + mediaPhone + "/media":
					uploads.Add(1)
					mr, err := r.MultipartReader()
					if err != nil {
						t.Error("expected multipart form")
						return
					}
					fields := map[string]string{}
					for {
						part, err := mr.NextPart()
						if err == io.EOF {
							break
						}
						if err != nil {
							t.Error("incomplete multipart upload")
							return
						}
						body, err := io.ReadAll(part)
						if _, duplicate := fields[part.FormName()]; duplicate || err != nil {
							t.Error("invalid multipart field")
						}
						if part.FormName() == "file" && (part.FileName() != tc.name || part.Header.Get("Content-Type") != tc.mime) {
							t.Error("wrong filename or MIME")
						}
						fields[part.FormName()] = string(body)
					}
					want := map[string]string{"messaging_product": "whatsapp", "type": tc.mime, "file": string(data)}
					if !reflect.DeepEqual(fields, want) {
						t.Error("unexpected multipart form")
					}
					fmt.Fprintf(w, `{"id":%q}`, mediaID)
				case "/v27.0/" + mediaPhone + "/messages":
					sends.Add(1)
					want := map[string]any{"id": mediaID}
					if tc.kind != "audio" {
						want["caption"] = caption
					}
					if tc.kind == "document" {
						want["filename"] = tc.name
					}
					var got map[string]any
					if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&got) != nil ||
						!reflect.DeepEqual(got, map[string]any{"messaging_product": "whatsapp", "recipient_type": "individual",
							tc.address: tc.to, "type": tc.kind, tc.kind: want}) {
						t.Error("unexpected send payload")
					}
					contact := `{"wa_id":"51999999999"}`
					if strings.Contains(tc.to, ".ENT.") {
						contact = fmt.Sprintf(`{"input":%q}`, tc.to)
					} else if tc.address == "recipient" {
						contact = fmt.Sprintf(`{"input":%q,"user_id":%q}`, tc.to, tc.to)
					}
					fmt.Fprintf(w, `{"contacts":[%s],"messages":[{"id":"wamid.synthetic"}]}`, contact)
				default:
					t.Error("unexpected request")
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			c := NewClient(srv.URL, "v27.0", "app", mediaSecret, srv.Client())
			id, err := c.UploadMedia(t.Context(), mediaToken, mediaPhone, tc.name, tc.mime, data)
			if err != nil || id != mediaID || uploads.Load() != 1 || sends.Load() != 0 {
				t.Fatal("upload must return one exact ID without sending", err)
			}
			media := &OutboundMedia{ID: id, Kind: tc.kind}
			if tc.kind != "audio" {
				media.Caption = caption
			}
			if tc.kind == "document" {
				media.Filename = tc.name
			}
			result, err := c.Send(t.Context(), mediaToken, mediaPhone, SendRequest{To: tc.to, Media: media})
			if err != nil || result == nil || result.MessageID != "wamid.synthetic" ||
				tc.address == "recipient" && result.WAID != "" || uploads.Load() != 1 || sends.Load() != 1 {
				t.Fatal("expected a single send by ID", err)
			}
		})
	}
}

func TestMediaUploadStreamsWithoutCopyingTheFile(t *testing.T) {
	data := []byte("before")
	body, err := mediaUploadBody("foto.jpg", "image/jpeg", data)
	if err != nil {
		t.Fatal(err)
	}
	// Before the reader is handed to the HTTP transport, this proves it
	// borrows the file buffer instead of storing a second copy.
	copy(data, []byte("update"))
	raw, err := io.ReadAll(body.reader)
	if err != nil || int64(len(raw)) != body.length {
		t.Fatal("wrong multipart length")
	}
	_, params, err := mime.ParseMediaType(body.contentType)
	if err != nil {
		t.Fatal(err)
	}
	mr := multipart.NewReader(bytes.NewReader(raw), params["boundary"])
	for {
		part, err := mr.NextPart()
		if err != nil {
			t.Fatal("missing file")
		}
		if part.FormName() == "file" {
			got, err := io.ReadAll(part)
			if err != nil || !bytes.Equal(got, data) {
				t.Fatal("file bytes copied or changed")
			}
			break
		}
	}
}

func TestMediaUploadLimits(t *testing.T) {
	buf := make([]byte, (32<<20)+1)
	for _, tc := range []struct {
		filename, mime string
		limit          int
	}{
		{"file.jpeg", "image/jpeg", 5 << 20},
		{"file.png", "image/png", 5 << 20},
		{"file.pdf", "application/pdf", 32 << 20},
		{"file.mp4", "video/mp4", 16 << 20},
		{"file.mp3", "audio/mpeg", 16 << 20},
	} {
		calls := 0
		c := NewClient("https://graph.example", "v27.0", "", "", &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			defer r.Body.Close()
			if r.GetBody != nil || r.ContentLength <= int64(tc.limit) || r.ContentLength > int64(tc.limit)+1024 {
				t.Fatal("unexpected content length or replayable upload")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"123"}`))}, nil
		})})
		id, err := c.UploadMedia(t.Context(), mediaToken, mediaPhone, tc.filename, tc.mime, buf[:tc.limit])
		if err != nil || id != "123" {
			t.Fatal("rejected exact limit", tc.mime, err)
		}
		id, err = c.UploadMedia(t.Context(), mediaToken, mediaPhone, tc.filename, tc.mime, buf[:tc.limit+1])
		if !errors.Is(err, ErrMediaTooLarge) || id != "" || calls != 1 {
			t.Fatal("accepted oversized", tc.mime)
		}
	}
}

func TestOutboundMediaInvalidBeforeTransport(t *testing.T) {
	c := NewClient("https://graph.example", "v27.0", "", mediaSecret, &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid input reached transport")
		return nil, nil
	})})
	data := []byte("synthetic")
	for i, tc := range []struct {
		filename, mime string
		content        []byte
	}{
		{"image.jpg", "image/jpeg", nil},
		{"image.gif", "image/gif", data},
		{"image.jpg", "image/png", data},
		{"image.jpeg", "image/jpeg; charset=UTF-8", data},
		{"document.pdf", "application/octet-stream", data},
		{"document.doc", "application/pdf", data},
		{"music.ogg", "audio/ogg", data},
		{"video.mov", "video/quicktime", data},
		{"image", "image/jpeg", data},
		{".png", "image/png", data},
		{"../file.pdf", "application/pdf", data},
		{"dir\\file.mp3", "audio/mpeg", data},
		{"file\r\nHeader: injected.jpg", "image/jpeg", data},
		{"te\x00st.mp4", "video/mp4", data},
		{"test\u202e.jpg", "image/jpeg", data},
		{"bad\xff.png", "image/png", data},
		{strings.Repeat("a", 252) + ".jpg", "image/jpeg", data},
	} {
		if id, err := c.UploadMedia(t.Context(), mediaToken, mediaPhone, tc.filename, tc.mime, tc.content); id != "" || !errors.Is(err, ErrInvalidMedia) {
			t.Fatalf("accepted invalid upload case %d", i)
		}
	}
	valid := &OutboundMedia{ID: mediaID, Kind: "image"}
	const recipient = "51999999999"
	for i, origin := range [][2]string{{"", mediaPhone}, {"a\r\nb", mediaPhone}, {mediaToken, "0"}, {mediaToken, "phone-id"}, {mediaToken, "22/../1"}, {mediaToken, strings.Repeat("1", 33)}} {
		if id, err := c.UploadMedia(t.Context(), origin[0], origin[1], "test.jpg", "image/jpeg", data); id != "" || !errors.Is(err, ErrInvalidMedia) {
			t.Fatalf("accepted invalid upload origin %d", i)
		}
		if result, err := c.Send(t.Context(), origin[0], origin[1], SendRequest{To: recipient, Media: valid}); result != nil || !errors.Is(err, ErrInvalidMedia) {
			t.Fatalf("accepted invalid send origin %d", i)
		}
	}
	for i, req := range []SendRequest{
		{Media: valid, Text: "incompatible"},
		{Media: valid, Reaction: &ReactionMessage{}},
		{Media: valid, Template: &TemplateMessage{}},
		{Media: &OutboundMedia{Kind: "image"}},
		{Media: &OutboundMedia{ID: "0", Kind: "image"}},
		{Media: &OutboundMedia{ID: "https://example.invalid", Kind: "image"}},
		{Media: &OutboundMedia{ID: strings.Repeat("1", 33), Kind: "image"}},
		{Media: &OutboundMedia{ID: mediaID, Kind: "link"}},
		{Media: &OutboundMedia{ID: mediaID, Kind: "image", Caption: strings.Repeat("📷", 1025)}},
		{Media: &OutboundMedia{ID: mediaID, Kind: "image", Caption: "\xff"}},
		{Media: &OutboundMedia{ID: mediaID, Kind: "video", Caption: "a\x00b"}},
		{Media: &OutboundMedia{ID: mediaID, Kind: "image", Filename: "foto.jpg"}},
		{Media: &OutboundMedia{ID: mediaID, Kind: "video", Filename: "video.mp4"}},
		{Media: &OutboundMedia{ID: mediaID, Kind: "audio", Filename: "voz.mp3"}},
		{Media: &OutboundMedia{ID: mediaID, Kind: "audio", Caption: "voz"}},
		{Media: &OutboundMedia{ID: mediaID, Kind: "document", Filename: "test.png"}},
		{Media: &OutboundMedia{ID: mediaID, Kind: "document", Filename: "../test.pdf"}},
	} {
		req.To = recipient
		if result, err := c.Send(t.Context(), mediaToken, mediaPhone, req); result != nil || !errors.Is(err, ErrInvalidMedia) {
			t.Fatalf("accepted invalid media message %d", i)
		}
	}
	for _, kind := range []string{"image", "document", "video"} {
		if !(OutboundMedia{ID: mediaID, Kind: kind, Caption: strings.Repeat("📷", 1024)}).valid() {
			t.Fatal("rejected caption at the character limit", kind)
		}
	}
}

func TestMediaNoRedirectOrReplay(t *testing.T) {
	for _, status := range []int{301, 302, 303, 307, 308} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != http.MethodPost || r.URL.Host != "graph.example" || r.GetBody != nil {
					t.Fatal("redirect followed or request replayable")
				}
				defer r.Body.Close()
				return &http.Response{StatusCode: status, Header: http.Header{"Location": []string{"https://other.example/redirect"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"code":100}}`))}, nil
			})}
			c := NewClient("https://graph.example", "v27.0", "", mediaSecret, client)
			id, err := c.UploadMedia(t.Context(), mediaToken, mediaPhone, "foto.jpg", "image/jpeg", []byte("synthetic"))
			if id != "" || err == nil || calls != 1 {
				t.Fatal("expected exactly one unsuccessful upload")
			}
			result, err := c.Send(t.Context(), mediaToken, mediaPhone, SendRequest{To: "51999999999", Media: &OutboundMedia{ID: mediaID, Kind: "image"}})
			if result != nil || !errors.Is(err, ErrSendOutcomeUnknown) || calls != 2 || client.CheckRedirect != nil {
				t.Fatal("send replayed, incorrectly classified or caller client mutated")
			}
		})
	}
}

func TestMediaUploadAndSendErrorBoundaries(t *testing.T) {
	proof := (&Client{appSecret: mediaSecret}).graphProof(mediaToken)
	const receipt = `{"id":"123","messages":[{"id":"wamid.x"}]`
	const rejection = `{"error":{"code":131047,"error_subcode":17,"message":"` + mediaToken + `","type":"` + mediaSecret + `","fbtrace_id":"private"}}`
	for _, tc := range []struct {
		name       string
		status     int
		body       string
		definitive bool
	}{
		{"reset", 0, "", false},
		{"empty", 204, "", false},
		{"invalid", 200, "{", false},
		{"missing", 200, "{}", false},
		{"wrong type", 200, `{"id":123,"messages":[{"id":123}]}`, false},
		{"zero and blank", 200, `{"id":"0","messages":[{"id":" "}]}`, false},
		{"multiple", 200, `{"messages":[{"id":"one"},{"id":"two"}]}`, false},
		{"multiple contacts", 200, `{"messages":[{"id":"wamid.x"}],"contacts":[{},{}]}`, false},
		{"invalid contact", 200, `{"messages":[{"id":"wamid.x"}],"contacts":[{"wa_id":"not a phone"}]}`, false},
		{"url", 200, `{"messages":[{"id":"https://graph.example?access_token=private"}]}`, false},
		{"access token", 200, `{"id":"` + mediaToken + `","messages":[{"id":"wamid.` + mediaToken + `"}]}`, false},
		{"app secret", 200, `{"id":"` + mediaSecret + `","messages":[{"id":"wamid.` + mediaSecret + `"}]}`, false},
		{"proof", 200, `{"messages":[{"id":"wamid.` + proof + `"}]}`, false},
		{"false", 200, receipt + `,"success":false}`, false},
		{"contradictory", 200, receipt + `,"error":{"code":100}}`, false},
		{"contradictory rejection", 400, receipt + `,"error":{"code":100}}`, false},
		{"contradictory success", 400, `{"success":true,"error":{"code":100}}`, false},
		{"confirmed rejection", 400, rejection, true},
		{"transient", 400, `{"error":{"code":131047,"is_transient":true}}`, false},
		{"unknown", 400, `{"error":{"code":999999}}`, false},
		{"throttle", 429, rejection, false},
		{"gateway", 500, rejection, false},
		{"non JSON", 503, mediaToken, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := NewClient("https://graph.example", "v27.0", "", mediaSecret, &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				defer r.Body.Close()
				if tc.status == 0 {
					return nil, errors.New("connection reset: " + r.URL.String() + mediaSecret + mediaToken)
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})})
			id, uploadErr := c.UploadMedia(t.Context(), mediaToken, mediaPhone, "foto.jpg", "image/jpeg", []byte("synthetic"))
			if id != "" || uploadErr == nil || calls != 1 {
				t.Fatal("unexpected upload receipt or retry")
			}
			if tc.status < 300 && !errors.Is(uploadErr, ErrMediaUnavailable) {
				t.Fatal("unexpected upload error classification")
			}
			result, sendErr := c.Send(t.Context(), mediaToken, mediaPhone, SendRequest{To: "51999999999", Media: &OutboundMedia{ID: mediaID, Kind: "image"}})
			if result != nil || sendErr == nil || calls != 2 || errors.Is(sendErr, ErrSendOutcomeUnknown) == tc.definitive {
				t.Fatal("unexpected send receipt, classification or retry")
			}
			for _, err := range []error{uploadErr, sendErr} {
				if IsDefinitiveRejection(err) != tc.definitive {
					t.Fatal("incorrect rejection classification")
				}
				var graph *GraphError
				if errors.As(err, &graph) && (graph.Message != "" || graph.TraceID != "" || graph.Type != "") {
					t.Fatal("provider diagnostics retained")
				}
				if tc.definitive && (graph == nil || graph.Code != 131047 || graph.Subcode != 17) {
					t.Fatal("missing provider codes")
				}
				msg := fmt.Sprintf("%#v %v", err, err)
				for _, sensitive := range []string{mediaToken, mediaSecret, proof, "private"} {
					if strings.Contains(msg, sensitive) {
						t.Fatal("sensitive data returned")
					}
				}
			}
		})
	}
}
