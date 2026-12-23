package cli

import (
	"context"
	"errors"
	"os"
	"testing"
)

// Tests must never reach a real OVHcloud project or S3 endpoint, whatever config the machine
// running them has, so the real clients are replaced until a test installs its own fake.
func TestMain(m *testing.M) {
	newOVHAPIClient = func(settings) (ovhAPI, error) {
		return nil, errors.New("test tried to build a real OVHcloud API client")
	}
	newS3APIClient = func(context.Context, settings) (s3API, error) {
		return nil, errors.New("test tried to build a real S3 client")
	}
	os.Exit(m.Run())
}
