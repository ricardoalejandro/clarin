package api

import (
	"testing"
	"time"

	"github.com/naperu/clarin/internal/metastudio"
)

func TestMetaMinimumGrantWindow(t *testing.T) {
	const image = "https://cdn.example.com/foto.jpg?name=otra.mp4"
	const video = "https://cdn.example.com/clip.MOV?size=600"
	const private = "asset:9cc3a154-275b-424c-bd21-af277fc546fd.mp4"
	now := time.Date(2026, 7, 1, 8, 0, 0, 0, time.UTC)
	due := now.Add(24 * time.Hour)
	for _, tc := range []struct {
		name string
		post *metastudio.Post
		wait time.Duration
	}{
		{"ads", nil, 0},
		{"facebook photo", &metastudio.Post{Platform: "facebook", Format: "photo", Media: []string{image}}, 0},
		{"facebook reel", &metastudio.Post{Platform: "facebook", Format: "reel", Media: []string{private}}, 31 * time.Second},
		{"instagram photo", &metastudio.Post{Platform: "instagram", Format: "photo", Media: []string{image}}, time.Second},
		{"instagram reel", &metastudio.Post{Platform: "instagram", Format: "reel", Media: []string{video}}, time.Minute},
		{"instagram story", &metastudio.Post{Platform: "instagram", Format: "story", Media: []string{private}}, time.Minute},
		{"mixed carousel and parent", &metastudio.Post{Platform: "instagram", Format: "carousel", Media: []string{image, private, video}}, 122 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			minimum := metaContent{Post: tc.post}.minimumValidity()
			if minimum != time.Minute+tc.wait {
				t.Fatalf("minimum %v, want %v", minimum, time.Minute+tc.wait)
			}
			limit := due.Add(minimum)
			later := limit.Add(time.Second)
			if metaGrantCovers(now, &due, &limit, minimum) || !metaGrantCovers(now, &due, &later, minimum) ||
				!metaGrantCovers(now, &due, nil, minimum) {
				t.Fatal("wrong scheduled expiry boundary")
			}
			// Time in review consumes the validity window of an immediate post.
			if !metaGrantCovers(due, nil, &later, minimum) || metaGrantCovers(due.Add(time.Second), nil, &later, minimum) {
				t.Fatal("approval ignored elapsed review time")
			}
		})
	}
}
