package auth

import "context"

type profileDownloadKey struct{}

// IsProfileDownload reports whether the render was authorized by a profile
// credential. The flag follows the render into detached provider workers.
func IsProfileDownload(ctx context.Context) bool {
	return ctx.Value(profileDownloadKey{}) != nil
}
