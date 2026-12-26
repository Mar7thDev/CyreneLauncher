package gitService

import (
	"crypto"
	"cyrene-launcher/pkg/constant"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/minio/selfupdate"
)

type GitService struct{}

func (g *GitService) GetLatestLauncherVersion() (bool, string, string) {
	tag, err := g.getLatestReleaseTagWithAsset(constant.LauncherGitUrl, constant.LauncherFile, isOrdinaryRelease)
	if err != nil {
		return false, "", err.Error()
	}
	return true, tag, ""
}

func (g *GitService) UpdateLauncherProgress(version string) (bool, string) {
	asset, err := g.getReleaseAsset(version, constant.LauncherGitUrl, constant.LauncherFile)
	if err != nil {
		return false, err.Error()
	}

	resp, err := http.Get(asset.BrowserDownloadURL)
	if err != nil {
		return false, err.Error()
	}
	defer resp.Body.Close()
	// Applying an error page would replace the launcher with it.
	if resp.StatusCode != http.StatusOK {
		return false, "launcher download returned " + resp.Status
	}

	options := selfupdate.Options{}
	if digest, ok := strings.CutPrefix(asset.Digest, "sha256:"); ok {
		if checksum, err := hex.DecodeString(digest); err == nil {
			options.Hash = crypto.SHA256
			options.Checksum = checksum
		}
	}
	if err := selfupdate.Apply(resp.Body, options); err != nil {
		return false, err.Error()
	}
	return true, ""
}
