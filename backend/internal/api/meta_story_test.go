package api

import (
	"strings"
	"testing"

	"github.com/naperu/clarin/internal/metastudio"
	"github.com/naperu/clarin/internal/repository"
)

func TestMetaReviewInstagramStoryEligibility(t *testing.T) {
	allowed, denied := true, false
	for _, tc := range []struct {
		name, format string
		stories      *bool
		reject       bool
	}{
		{"creator story", "story", &denied, true},
		{"creator photo", "photo", &denied, false},
		{"business story", "story", &allowed, false},
		{"older catalog", "story", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page := metastudio.Page{ID: "123", InstagramID: "456", InstagramUsername: "casa", InstagramStories: tc.stories, Tasks: []string{"CREATE_CONTENT"}}
			src := metaSource{metaCatalog: metaCatalog{Pages: []metastudio.Page{page}}}
			op := repository.MetaOperation{Provider: metastudio.Social, Action: "publish", Mode: "publish"}
			data := metaContent{Post: &metastudio.Post{
				Platform: "instagram", PageID: page.ID, InstagramID: page.InstagramID,
				Format: tc.format, Media: []string{"https://cdn.example.com/imagen.jpg"},
			}}
			err := (&metaStudio{}).verify(t.Context(), &data, op, src)
			if tc.reject {
				if err == nil || !strings.Contains(metastudio.Feedback(err), "cuenta comercial") || data.Destination != "" {
					t.Fatal("ineligible story reached review")
				}
			} else if err != nil || data.Destination != "@casa" {
				t.Fatalf("unexpected review rejection: %v", err)
			}
		})
	}
}
