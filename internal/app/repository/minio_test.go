package repository

import (
	"regexp"
	"strings"
	"testing"
)

func TestRandomMediaNameUsesLatinSafeKey(t *testing.T) {
	name, err := randomMediaName("image", ".png")
	if err != nil {
		t.Fatalf("randomMediaName returned error: %v", err)
	}
	if !regexp.MustCompile(`^image-[0-9a-f]{32}\.png$`).MatchString(name) {
		t.Fatalf("unexpected generated key %q", name)
	}
	if strings.ContainsAny(name, "\\/:") {
		t.Fatalf("generated key contains path separators: %q", name)
	}
}

func TestAcceptedMediaExtension(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		kind        string
		want        string
		wantErr     bool
	}{
		{name: "png image", contentType: "image/png", kind: "image", want: ".png"},
		{name: "mp4 video", contentType: "video/mp4", kind: "video", want: ".mp4"},
		{name: "reject image as video", contentType: "image/png", kind: "video", wantErr: true},
		{name: "reject executable", contentType: "application/octet-stream", kind: "image", wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := acceptedMediaExtension(test.contentType, test.kind)
			if (err != nil) != test.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, test.wantErr)
			}
			if err == nil && got != test.want {
				t.Fatalf("extension = %q, want %q", got, test.want)
			}
		})
	}
}

func TestMediaURLUsesStaticRouteForSeedSVG(t *testing.T) {
	repository := &Repository{}
	if got, want := repository.MediaURL("cesarean-animated.svg"), "/static/img/cesarean-animated.svg"; got != want {
		t.Fatalf("MediaURL() = %q, want %q", got, want)
	}
}
