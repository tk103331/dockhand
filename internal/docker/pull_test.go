package docker

import (
	"context"
	"strings"
	"testing"
)

func TestImagePullStreamsProgressAndDigest(t *testing.T) {
	c, d := newFakeClient(t, "1.56")
	var progress []PullProgress
	res, err := c.ImagePull(context.Background(), "nginx:latest", func(p PullProgress) {
		progress = append(progress, p)
	})
	if err != nil {
		t.Fatalf("ImagePull: %v", err)
	}
	if res.Ref != "nginx:latest" || res.Digest != "sha256:deadbeef" {
		t.Fatalf("ImagePull result = %+v", res)
	}
	if len(progress) != 4 {
		t.Fatalf("progress messages = %d, want 4: %+v", len(progress), progress)
	}
	if progress[0].Status != "Pulling from library/nginx" || progress[0].ID != "latest" {
		t.Errorf("progress[0] = %+v", progress[0])
	}
	if progress[1].Status != "Downloading" || progress[1].ID != "abc" ||
		progress[1].Current != 50 || progress[1].Total != 100 || progress[1].Error != "" {
		t.Errorf("progress[1] = %+v", progress[1])
	}
	if progress[3].Status != "Status: Downloaded newer image for nginx:latest" {
		t.Errorf("progress[3] = %+v", progress[3])
	}
	if !d.hasRequest("POST /v1.56/images/create", "tag=latest") ||
		!d.hasRequest("POST /v1.56/images/create", "fromImage=docker.io%2Flibrary%2Fnginx") {
		t.Errorf("pull query missing fromImage/tag; requests: %v", d.full)
	}
}

func TestImagePullProgressOptional(t *testing.T) {
	c, _ := newFakeClient(t, "1.56")
	res, err := c.ImagePull(context.Background(), "nginx:latest", nil)
	if err != nil {
		t.Fatalf("ImagePull with nil progress: %v", err)
	}
	if res.Digest != "sha256:deadbeef" {
		t.Fatalf("Digest = %q", res.Digest)
	}
}

func TestImagePullStreamErrorReturnsTypedError(t *testing.T) {
	c, _ := newFakeClient(t, "1.56")
	var progress []PullProgress
	_, err := c.ImagePull(context.Background(), "badimg", func(p PullProgress) {
		progress = append(progress, p)
	})
	de, ok := AsError(err)
	if !ok {
		t.Fatalf("ImagePull(badimg) = %T, want *Error", err)
	}
	if de.Op != "ImagePull" || de.Kind == "" {
		t.Fatalf("ImagePull(badimg) = %#v", de)
	}
	if !strings.Contains(de.Message, "pull access denied for badimg") {
		t.Fatalf("ImagePull(badimg) message = %q", de.Message)
	}
	if len(progress) != 2 || progress[1].Error != "pull access denied for badimg" {
		t.Fatalf("progress = %+v, want the error message reported", progress)
	}
}

func TestImagePullHTTPErrorAndInvalidReference(t *testing.T) {
	c, _ := newFakeClient(t, "1.56")
	ctx := context.Background()

	_, err := c.ImagePull(ctx, "missingimg", nil)
	if de, ok := AsError(err); !ok || de.Op != "ImagePull" || de.Kind != KindNotFound {
		t.Fatalf("ImagePull(missingimg) = %#v, want not found", err)
	}

	_, err = c.ImagePull(ctx, "   ", nil)
	if de, ok := AsError(err); !ok || de.Op != "ImagePull" || de.Kind != KindInvalid {
		t.Fatalf("ImagePull(blank) = %#v, want invalid", err)
	}

	_, err = c.ImagePull(ctx, "not a valid ref!!", nil)
	if de, ok := AsError(err); !ok || de.Op != "ImagePull" || de.Kind != KindInvalid {
		t.Fatalf("ImagePull(malformed) = %#v, want invalid", err)
	}
}

func TestImagePullRejectsEmptyAndInterruptedStreams(t *testing.T) {
	c, _ := newFakeClient(t, "1.56")
	for _, ref := range []string{"emptybody", "whitespace", "interrupted"} {
		if _, err := c.ImagePull(context.Background(), ref, nil); err == nil {
			t.Errorf("ImagePull(%s) succeeded, want an error for a stream with no complete pull", ref)
		}
	}
}

func TestImagePullRejectsIncompleteStreams(t *testing.T) {
	c, _ := newFakeClient(t, "1.56")
	// halfdone: EOF right after an incomplete Downloading record.
	// partial: one layer completes, a second is left mid-transfer, then EOF.
	// meaningless: records that carry no completion signal.
	for _, ref := range []string{"halfdone", "partial", "meaningless"} {
		_, err := c.ImagePull(context.Background(), ref, nil)
		if err == nil {
			t.Errorf("ImagePull(%s) succeeded, want an error for an incomplete pull", ref)
			continue
		}
		if de, ok := AsError(err); !ok || de.Op != "ImagePull" {
			t.Errorf("ImagePull(%s) = %#v, want a typed ImagePull error", ref, err)
		}
	}
}
