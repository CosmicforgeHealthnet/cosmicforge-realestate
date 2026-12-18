//go:build !unix

package channels

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestUnsupportedCaptureFileFailsClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "capture.jsonl")
	if err := PrepareCaptureFile(path); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("expected unsupported capture: %v", err)
	}
	c := &Capture{ChannelName: "EMAIL", File: path}
	_, err := c.SendEmail(context.Background(), Message{DeliveryID: ids.New(), Destination: "a@example.com", Body: "Private test message"})
	if err == nil || strings.Contains(err.Error(), "Private test message") {
		t.Fatal("capture must refuse without disclosing content")
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("capture file created")
	}
}
