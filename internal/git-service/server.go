package gitService

import (
	"cyrene-launcher/pkg/constant"
	"cyrene-launcher/pkg/models"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/net/html"
	"golang.org/x/sys/windows"
)

var lastServerArchivePath string
var lastServerArchiveSource string // "genshin" | "honey_test" | "honey_prod" — picks the UnzipServer destination

// GetLatestServerVersion resolves the newest downloadable package for a source.
func (g *GitService) GetLatestServerVersion(source string) (bool, string, string) {
	switch source {
	case constant.SourceGenshin:
		asset, ok, err := g.getGenshinRuntimeAsset("")
		if err != nil {
			return false, "", err.Error()
		}
		if !ok {
			return false, "", "no Columbina-GI launcher runtime package found"
		}
		return true, asset.Name, ""
	case constant.SourceHoneyTest:
		return g.latestHoneyServerVersion(isOrdinaryRelease)
	case constant.SourceHoneyProd:
		return g.latestHoneyServerVersion(isHoneyProductionRelease)
	default:
		return false, "", "unknown server source: " + source
	}
}

func (g *GitService) latestHoneyServerVersion(matches func(*models.ReleaseType) bool) (bool, string, string) {
	tag, err := g.getLatestReleaseTagWithAsset(constant.HoneyServerGitUrl, constant.HoneyServerAsset, matches)
	if err != nil {
		return false, "", err.Error()
	}
	return true, tag, ""
}

// honeyServerDir is the install folder of a March7thHoney channel.
func honeyServerDir(source string) string {
	if source == constant.SourceHoneyProd {
		return constant.LocalServerProdDir
	}
	return constant.LocalServerTestDir
}

// serverInUse reports whether the installed server is running: Windows refuses to open a running executable for writing.
func serverInUse(dir string) bool {
	f, err := os.OpenFile(filepath.Join(dir, constant.HoneyServerExeName), os.O_WRONLY, 0)
	if err != nil {
		return errors.Is(err, windows.ERROR_SHARING_VIOLATION)
	}
	f.Close()
	return false
}

func (g *GitService) DownloadServerProgress(source string, version string) (bool, string) {
	switch source {
	case constant.SourceGenshin:
		asset, ok, err := g.getGenshinRuntimeAsset(version)
		if err != nil {
			return false, err.Error()
		}
		if !ok {
			return false, "no Columbina-GI launcher runtime package found"
		}
		downloadURL := asset.BrowserDownloadURL
		if downloadURL == "" {
			downloadURL = fmt.Sprintf(
				"https://github.com/PrliStrxs/ZGN-SR/releases/download/%s/%s",
				constant.GenshinServerReleaseTag,
				asset.Name,
			)
		}
		if err := os.MkdirAll(constant.GenshinServerStorageUrl, 0755); err != nil {
			return false, err.Error()
		}
		saveFile := filepath.Join(constant.GenshinServerStorageUrl, asset.Name)
		os.Remove(saveFile)
		os.Remove(saveFile + ".tmp")
		tmpPath, err := g.downloadFileParallel(saveFile, downloadURL, 4, func(percent float64, speed string) {
			application.Get().Event.Emit("download:server", map[string]interface{}{
				"percent": fmt.Sprintf("%.2f", percent),
				"speed":   speed,
			})
		})
		if err != nil {
			return false, err.Error()
		}
		for i := 0; i < 3; i++ {
			if err := os.Rename(tmpPath, saveFile); err == nil {
				lastServerArchivePath = saveFile
				lastServerArchiveSource = constant.SourceGenshin
				return true, ""
			}
			time.Sleep(300 * time.Millisecond)
		}
		return false, "failed to rename tmp file after retries"
	case constant.SourceHoneyTest, constant.SourceHoneyProd:
		if serverInUse(honeyServerDir(source)) {
			return false, "server_running"
		}
		tag := version
		if tag == "" {
			ok, latest, message := g.GetLatestServerVersion(source)
			if !ok {
				return false, message
			}
			tag = latest
		}
		downloadURL := fmt.Sprintf(constant.HoneyServerDownloadUrl, tag, constant.HoneyServerAsset)
		if err := os.MkdirAll(constant.TempUrl, 0755); err != nil {
			return false, err.Error()
		}
		saveFile := filepath.Join(constant.TempUrl, constant.HoneyServerAsset)
		os.Remove(saveFile)
		os.Remove(saveFile + ".tmp")
		tmpPath, err := g.downloadFileParallel(saveFile, downloadURL, 4, func(percent float64, speed string) {
			application.Get().Event.Emit("download:server", map[string]interface{}{
				"percent": fmt.Sprintf("%.2f", percent),
				"speed":   speed,
			})
		})
		if err != nil {
			return false, err.Error()
		}
		for i := 0; i < 3; i++ {
			if err := os.Rename(tmpPath, saveFile); err == nil {
				lastServerArchivePath = saveFile
				lastServerArchiveSource = source
				return true, ""
			}
			time.Sleep(300 * time.Millisecond)
		}
		return false, "failed to rename tmp file after retries"
	default:
		return false, "unknown server source: " + source
	}
}

// UnzipServer deploys the last downloaded server package. It reports a failure instead of leaving a partly
// updated folder that looks installed.
func (g *GitService) UnzipServer() (bool, string) {
	if lastServerArchivePath == "" {
		return false, "no downloaded server package"
	}
	dest := constant.GenshinServerStorageUrl
	if lastServerArchiveSource == constant.SourceGenshin {
		os.RemoveAll(constant.GenshinServerBundleDir)
	} else {
		// Overwrite-update keeps each channel's Config/Database and activation.token; just overlay new files.
		dest = honeyServerDir(lastServerArchiveSource)
		// The server may have been started while its package was downloading.
		if serverInUse(dest) {
			return false, "server_running"
		}
	}
	if err := g.unzipParallel(lastServerArchivePath, dest); err != nil {
		return false, err.Error()
	}
	os.Remove(lastServerArchivePath)
	lastServerArchivePath = ""
	return true, ""
}

func (g *GitService) getGenshinRuntimeAsset(assetName string) (models.AssetType, bool, error) {
	resp, err := http.Get(constant.GenshinServerGitUrl)
	if err != nil {
		return g.getGenshinRuntimeAssetFromReleasePage(assetName, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return g.getGenshinRuntimeAssetFromReleasePage(assetName, fmt.Errorf("GitHub releases API returned %s", resp.Status))
	}

	body, _ := io.ReadAll(resp.Body)

	var releases []*models.ReleaseType
	if err := json.Unmarshal(body, &releases); err != nil {
		return g.getGenshinRuntimeAssetFromReleasePage(assetName, err)
	}

	var latest models.AssetType
	found := false
	for _, release := range releases {
		if release.TagName != constant.GenshinServerReleaseTag || release.Draft {
			continue
		}
		for _, asset := range release.Assets {
			if assetName != "" {
				if asset.Name == assetName {
					return asset, true, nil
				}
				continue
			}
			if !strings.HasPrefix(asset.Name, constant.GenshinServerAssetPrefix) ||
				!strings.HasSuffix(asset.Name, constant.GenshinServerAssetSuffix) {
				continue
			}
			if !found || asset.Name > latest.Name {
				latest = asset
				found = true
			}
		}
	}

	if found {
		return latest, true, nil
	}
	return g.getGenshinRuntimeAssetFromReleasePage(assetName, nil)
}

func (g *GitService) getGenshinRuntimeAssetFromReleasePage(assetName string, apiErr error) (models.AssetType, bool, error) {
	resp, err := http.Get(constant.GenshinServerExpandedAssetsUrl)
	if err != nil {
		if apiErr != nil {
			return models.AssetType{}, false, apiErr
		}
		return models.AssetType{}, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if apiErr != nil {
			return models.AssetType{}, false, apiErr
		}
		return models.AssetType{}, false, fmt.Errorf("GitHub release assets page returned %s", resp.Status)
	}

	doc, err := html.Parse(resp.Body)
	if err != nil {
		if apiErr != nil {
			return models.AssetType{}, false, apiErr
		}
		return models.AssetType{}, false, err
	}

	var latest models.AssetType
	found := false
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "a" {
			for _, attr := range n.Attr {
				if attr.Key != "href" {
					continue
				}
				name, downloadURL, ok := parseGenshinRuntimeAssetHref(attr.Val)
				if !ok {
					continue
				}
				if assetName != "" {
					if name == assetName {
						latest = models.AssetType{Name: name, BrowserDownloadURL: downloadURL}
						found = true
					}
					continue
				}
				if !found || name > latest.Name {
					latest = models.AssetType{Name: name, BrowserDownloadURL: downloadURL}
					found = true
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)

	return latest, found, nil
}

func parseGenshinRuntimeAssetHref(href string) (string, string, bool) {
	if !strings.Contains(href, "/releases/download/"+constant.GenshinServerReleaseTag+"/") {
		return "", "", false
	}

	parsed, err := url.Parse(href)
	if err != nil {
		return "", "", false
	}
	name, err := url.PathUnescape(path.Base(parsed.Path))
	if err != nil {
		return "", "", false
	}
	if !strings.HasPrefix(name, constant.GenshinServerAssetPrefix) ||
		!strings.HasSuffix(name, constant.GenshinServerAssetSuffix) {
		return "", "", false
	}

	downloadURL := href
	if strings.HasPrefix(downloadURL, "/") {
		downloadURL = "https://github.com" + downloadURL
	}
	return name, downloadURL, true
}
