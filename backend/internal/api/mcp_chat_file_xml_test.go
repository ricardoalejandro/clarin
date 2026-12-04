package api

import (
	"bytes"
	"crypto/sha256"
	"strings"
	"testing"

	"github.com/naperu/clarin/internal/domain"
)

func TestMCPXMLAndVectorDocuments(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 8 8"><defs><linearGradient id="blue"/></defs><style>.shape{fill:url('#blue')}</style><path class="shape" d="M0 0h4z"/></svg>`
	bpmn := `<?xml version="1.0"?><bpmn:definitions xmlns:bpmn="http://www.omg.org/spec/BPMN/20100524/MODEL" xmlns:camunda="http://camunda.org/schema/1.0/bpmn"><bpmn:process id="prueba"><bpmn:serviceTask id="t" camunda:type="external"/></bpmn:process></bpmn:definitions>`
	for _, tc := range []struct{ name, claimed, body, want string }{
		{"dibujo.SVG", "application/xml", svg, "image/svg+xml"},
		{"", "", svg, "image/svg+xml"},
		{"proceso.bpmn", "application/octet-stream", bpmn, "application/bpmn+xml"},
		{"", "text/xml", bpmn, "application/bpmn+xml"},
		{"proceso.xml", "application/xml", bpmn, "application/xml"},
		{"datos.xml", "text/plain", "\ufeff<datos><nombre>Perú</nombre></datos>", "application/xml"},
		{"datos.xml", "", "<r/><r/>", ""},
		{"datos.xml", "", "<r>", ""},
		{"datos.xml", "", "<r/>extra", ""},
		{"datos.xml", "", "<!DOCTYPE r><r/>", ""},
		{"datos.xml", "", "<?xml-stylesheet type='text/xsl' href='test.xsl'?><r/>", ""},
		{"datos.xml", "", "<r>&indefinida;</r>", ""},
		{"datos.xml", "", "<html><body>texto</body></html>", ""},
		{"dibujo.svg", "", "<svg/>", ""},
		{"proceso.bpmn", "", "<definitions/>", ""},
		{"datos.xml", "image/png", "<datos/>", ""},
		{"dibujo.svg", "", "<datos/>", ""},
		{"datos.xml", "", "<r>" + strings.Repeat("<n>", 260) + strings.Repeat("</n>", 260) + "</r>", ""},
	} {
		data := []byte(tc.body)
		digest := sha256.Sum256(data)
		got, err := validateMCPChatFile(domain.MCPChatFile{Name: tc.name, MIME: tc.claimed}, data)
		if tc.want == "" {
			if err == nil {
				t.Errorf("invalid %s accepted", tc.name)
			}
			continue
		}
		if err != nil || got.ContentType != tc.want || got.MediaType != domain.MessageTypeDocument || (tc.name != "" && got.Filename != tc.name) || digest != sha256.Sum256(data) {
			t.Errorf("document %q got %+v, %v", tc.name, got, err)
		}
	}
	for _, body := range []string{
		"<script/>", `<path onclick="x"/>`, `<g xml:base="https://assets.example/"/>`,
		`<use href="https://assets.example/asset"/>`, `<path style="fill:url(https://assets.example/paint)"/>`,
		`<style>@import 'palette.css';</style>`, `<style>.p{fill:u<![CDATA[rl(https://outside.example/)]]>}</style>`,
		`<foreignObject/>`, `<animate attributeName="href"/>`,
	} {
		content := []byte(`<svg xmlns="http://www.w3.org/2000/svg">` + body + "</svg>")
		for _, name := range []string{"dibujo.svg", "datos.xml", "texto.txt", ""} {
			if _, err := validateMCPChatFile(domain.MCPChatFile{Name: name}, content); err == nil {
				t.Errorf("accepted active SVG as %q", name)
			}
		}
	}
	binaryTail := append(bytes.Repeat([]byte{'a'}, 4000), 0)
	if _, err := validateMCPChatFile(domain.MCPChatFile{Name: "datos.txt"}, binaryTail); err == nil {
		t.Error("accepted binary tail as plain text")
	}
}
