package api

import (
	"bytes"
	"encoding/xml"
	"io"
	"regexp"
	"strings"

	"golang.org/x/net/html/charset"
)

const (
	chatSVGNamespace  = "http://www.w3.org/2000/svg"
	chatBPMNNamespace = "http://www.omg.org/spec/BPMN/20100524/MODEL"
)

func isChatXMLType(mime string) bool {
	return mime == "application/xml" || mime == "application/bpmn+xml" || mime == "image/svg+xml"
}

// Classify the full document by its root. Go's decoder never loads schemas or
// external resources. Reject DTDs, processing instructions and active markup
// before the original bytes can enter the storage or send pipeline.
func chatXMLMIME(data []byte) string {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.CharsetReader = charset.NewReaderLabel
	var kind string
	var style strings.Builder
	depth, svgDepth, styleDepth := 0, 0, 0
	for {
		token, err := d.Token()
		if err == io.EOF && depth == 0 {
			return kind
		}
		if err != nil {
			return ""
		}
		switch t := token.(type) {
		case xml.StartElement:
			depth++
			if depth > 256 || len(t.Attr) > 256 || styleDepth != 0 {
				return ""
			}
			local := strings.ToLower(t.Name.Local)
			if depth == 1 {
				if kind != "" {
					return ""
				}
				kind = "application/xml"
				switch {
				case t.Name == (xml.Name{Space: chatSVGNamespace, Local: "svg"}):
					kind = "image/svg+xml"
				case t.Name == (xml.Name{Space: chatBPMNNamespace, Local: "definitions"}):
					kind = "application/bpmn+xml"
				case local == "svg" || t.Name.Space == chatSVGNamespace:
					return ""
				}
			}
			switch t.Name.Space {
			case "http://www.w3.org/1999/xhtml", "http://www.w3.org/1999/XSL/Transform", "http://www.w3.org/2001/XInclude":
				return ""
			case chatSVGNamespace:
				if svgDepth == 0 {
					svgDepth = depth
				}
			}
			if local == "html" || local == "script" {
				return ""
			}
			if svgDepth != 0 {
				if !safeChatSVGElement(t) {
					return ""
				}
				if local == "style" {
					styleDepth = depth
					style.Reset()
				}
			}
		case xml.EndElement:
			if depth == styleDepth {
				if !safeChatSVGCSS(style.String()) {
					return ""
				}
				styleDepth = 0
			}
			if depth == svgDepth {
				svgDepth = 0
			}
			depth--
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(t)) != 0 {
				return ""
			}
			if styleDepth != 0 {
				style.Write(t)
			}
		case xml.Directive:
			return ""
		case xml.ProcInst:
			if t.Target != "xml" || kind != "" {
				return ""
			}
		}
	}
}

func safeChatSVGElement(t xml.StartElement) bool {
	switch strings.ToLower(t.Name.Local) {
	case "foreignobject", "set", "discard", "iframe", "object", "embed", "audio", "video", "handler", "listener",
		"animate", "animatetransform", "animatemotion", "animatecolor":
		return false
	}
	for _, a := range t.Attr {
		name := strings.ToLower(a.Name.Local)
		if a.Name.Space == "xmlns" || name == "xmlns" {
			continue
		}
		if strings.HasPrefix(name, "on") || name == "base" || name == "src" {
			return false
		}
		if name == "href" {
			if !strings.HasPrefix(strings.TrimSpace(a.Value), "#") {
				return false
			}
			continue
		}
		// Presentation attributes accept CSS as well, e.g. fill="url(#id)".
		if name == "style" || strings.ContainsAny(a.Value, "(\\") {
			if !safeChatSVGCSS(a.Value) {
				return false
			}
		}
	}
	return true
}

var chatCSSFunction = regexp.MustCompile(`([-_a-zA-Z0-9]+)\s*\(`)
var chatCSSFragment = regexp.MustCompile(`(?i)^\s*(?:#[\w.:-]+|'#[\w.:-]+'|"#[\w.:-]+")\s*\)`)

func safeChatSVGCSS(css string) bool {
	if strings.ContainsAny(css, "\\@/") {
		return false
	}
	for {
		match := chatCSSFunction.FindStringSubmatchIndex(css)
		if match == nil {
			return true
		}
		switch strings.ToLower(css[match[2]:match[3]]) {
		case "url":
			if !chatCSSFragment.MatchString(css[match[1]:]) {
				return false
			}
		case "rgb", "rgba", "hsl", "hsla", "matrix", "translate", "translatex", "translatey", "rotate", "scale", "scalex", "scaley", "skewx", "skewy", "calc", "var":
		default:
			return false
		}
		css = css[match[1]:]
	}
}
