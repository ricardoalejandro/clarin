package api

import (
	"testing"

	"github.com/google/uuid"
)

func TestLocalPhotoAlbumValidation(t *testing.T) {
	id := "local:" + uuid.NewString()
	zero, last, negative, tooLarge := int32(0), int32(59), int32(-1), int32(60)
	if !validLocalPhotoAlbum(id, &zero) || !validLocalPhotoAlbum(id, &last) {
		t.Fatal("valid batch rejected")
	}
	for _, invalid := range []string{"", "wa:" + uuid.NewString(), "local:" + uuid.Nil.String(), "local:foo", id + "extra"} {
		if validLocalPhotoAlbum(invalid, &zero) {
			t.Fatal("invalid album accepted")
		}
	}
	for _, invalid := range []*int32{nil, &negative, &tooLarge} {
		if validLocalPhotoAlbum(id, invalid) {
			t.Fatal("invalid album position accepted")
		}
	}
}
