package gitService

import (
	"archive/zip"
	"context"
	"cyrene-launcher/pkg/constant"
	"cyrene-launcher/pkg/models"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

func HumanFormat(bytes float64) string {
	if math.IsNaN(bytes) || math.IsInf(bytes, 0) {
		return fmt.Sprintf("%v", bytes)
	}
	if bytes == 0 {
		return "0B"
	}

	neg := bytes < 0
	if neg {
		bytes = -bytes
	}

	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	i := 0
	for bytes >= 1024 && i < len(units)-1 {
		bytes /= 1024
		i++
	}

	res := fmt.Sprintf("%.1f%s", bytes, units[i])
	if neg {
		res = "-" + res
	}
	return res
}

type WriteCounter struct {
	Total     uint64
	StartTime time.Time
	OnEmit    func(percent float64, speed string)
	TotalSize int64
	mu        sync.Mutex
}

func NewWriteCounter(total int64, onEmit func(percent float64, speed string)) *WriteCounter {
	return &WriteCounter{
		StartTime: time.Now(),
		TotalSize: total,
		OnEmit:    onEmit,
	}
}

func (wc *WriteCounter) Add(n int) {
	wc.mu.Lock()
	defer wc.mu.Unlock()
	wc.Total += uint64(n)
	wc.PrintProgress()
}

func (wc *WriteCounter) PrintProgress() {
	elapsed := time.Since(wc.StartTime).Seconds()
	if elapsed < 0.001 {
		elapsed = 0.001
	}
	speed := float64(wc.Total) / elapsed
	percent := float64(wc.Total) / float64(wc.TotalSize) * 100
	if wc.OnEmit != nil {
		wc.OnEmit(percent, fmt.Sprintf("%s/s", HumanFormat(speed)))
	}
}

func (g *GitService) downloadFileParallel(filePath, url string, numParts int, onEmit func(percent float64, speed string)) (tmpPath string, err error) {
	resp, err := http.Head(url)
	if err != nil {
		return "", fmt.Errorf("failed to get head: %w", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("bad status: %s", resp.Status)
	}

	size := resp.ContentLength
	if size <= 0 || numParts <= 0 {
		return "", fmt.Errorf("invalid download size %d or part count %d", size, numParts)
	}
	if size < int64(numParts) {
		numParts = int(size)
	}

	out, err := os.Create(filePath + ".tmp")
	if err != nil {
		return "", fmt.Errorf("failed to create tmp file: %w", err)
	}
	defer func() {
		if closeErr := out.Close(); err == nil && closeErr != nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(out.Name())
			tmpPath = ""
		}
	}()

	counter := NewWriteCounter(size, onEmit)
	partSize := size / int64(numParts)
	var wg sync.WaitGroup
	var firstFailure sync.Once
	var downloadErr error

	for i := 0; i < numParts; i++ {
		start := int64(i) * partSize
		end := start + partSize - 1
		if i == numParts-1 {
			end = size - 1
		}

		wg.Go(func() {
			writer := downloadWriter{io.NewOffsetWriter(out, start), counter}
			if err := downloadRange(url, start, end, size, writer); err != nil {
				firstFailure.Do(func() {
					downloadErr = fmt.Errorf("download bytes %d-%d: %w", start, end, err)
				})
			}
		})
	}

	wg.Wait()
	return out.Name(), downloadErr
}

type downloadWriter struct {
	io.Writer
	counter *WriteCounter
}

func (w downloadWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	w.counter.Add(n)
	return n, err
}

// A dropped or stalled connection resumes from the last byte written.
var (
	downloadAttempts     = 5
	downloadRetryDelay   = 2 * time.Second
	downloadStallTimeout = 30 * time.Second
)

// downloadRange fetches bytes start-end, resuming after transient failures.
func downloadRange(url string, start, end, size int64, writer io.Writer) error {
	var err error
	for attempt := 0; attempt < downloadAttempts; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * downloadRetryDelay)
		}
		var written int64
		written, err = downloadRangeOnce(url, start, end, size, writer)
		start += written
		if err == nil || start > end {
			return err
		}
	}
	return err
}

func downloadRangeOnce(url string, start, end, size int64, writer io.Writer) (int64, error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stall := time.AfterFunc(downloadStallTimeout, cancel)
	defer stall.Stop()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusPartialContent {
		return 0, fmt.Errorf("expected partial content, got %s", resp.Status)
	}
	expectedRange := fmt.Sprintf("bytes %d-%d/%d", start, end, size)
	if actualRange := resp.Header.Get("Content-Range"); actualRange != expectedRange {
		return 0, fmt.Errorf("expected Content-Range %q, got %q", expectedRange, actualRange)
	}
	written, err := io.CopyN(writer, stallReader{resp.Body, stall}, end-start+1)
	if err != nil {
		if ctx.Err() != nil {
			err = fmt.Errorf("no data received for %s", downloadStallTimeout)
		}
		return written, err
	}
	var extra [1]byte
	if _, err := io.ReadFull(resp.Body, extra[:]); err != io.EOF {
		if err == nil {
			return written, fmt.Errorf("response exceeded Content-Range %q", expectedRange)
		}
		return written, err
	}
	return written, nil
}

// stallReader postpones the stall timer whenever data arrives.
type stallReader struct {
	io.Reader
	stall *time.Timer
}

func (r stallReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if n > 0 {
		r.stall.Reset(downloadStallTimeout)
	}
	return n, err
}

var apiClient = &http.Client{Timeout: 20 * time.Second}

// getReleases lists the releases of a GitHub API URL.
func getReleases(url string) ([]*models.ReleaseType, error) {
	resp, err := apiClient.Get(url)
	if err != nil {
		return nil, fmt.Errorf("cannot reach GitHub: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusTooManyRequests,
		resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0":
		message := "GitHub API request limit reached for this network"
		if reset, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			message += ", try again after " + time.Unix(reset, 0).Format("15:04")
		}
		return nil, errors.New(message)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("GitHub API returned %s", resp.Status)
	}

	var releases []*models.ReleaseType
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return nil, fmt.Errorf("read GitHub releases: %w", err)
	}
	return releases, nil
}

func (g *GitService) getReleaseAsset(version, url, fileName string) (models.AssetType, error) {
	releases, err := getReleases(url)
	if err != nil {
		return models.AssetType{}, err
	}
	for _, release := range releases {
		if release.TagName != version {
			continue
		}
		for _, asset := range release.Assets {
			if asset.Name == fileName {
				return asset, nil
			}
		}
	}
	return models.AssetType{}, fmt.Errorf("release %s has no %s", version, fileName)
}

// getLatestReleaseTagWithAsset selects the newest matching release with the requested asset.
func (g *GitService) getLatestReleaseTagWithAsset(url, fileName string, matches func(*models.ReleaseType) bool) (string, error) {
	releases, err := getReleases(url)
	if err != nil {
		return "", err
	}
	tag, ok := findLatestReleaseTagWithAsset(releases, fileName, matches)
	if !ok {
		return "", errors.New("no release with " + fileName + " found")
	}
	return tag, nil
}

func findLatestReleaseTagWithAsset(releases []*models.ReleaseType, fileName string, matches func(*models.ReleaseType) bool) (string, bool) {
	for _, release := range releases {
		if !matches(release) {
			continue
		}
		for _, asset := range release.Assets {
			if asset.Name == fileName {
				return release.TagName, true
			}
		}
	}
	return "", false
}

func isOrdinaryRelease(release *models.ReleaseType) bool {
	return !release.Draft && !release.Prerelease
}

func isHoneyProductionRelease(release *models.ReleaseType) bool {
	return !release.Draft && release.Prerelease && strings.HasPrefix(release.TagName, constant.HoneyServerProdTagPrefix)
}

func (g *GitService) unzipParallel(src string, dest string) error {
	numCPU := runtime.NumCPU()

	reserved := 1
	if numCPU > 4 {
		reserved = 2
	}
	maxWorkers := numCPU - reserved
	if maxWorkers < 1 {
		maxWorkers = 1
	}
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()

	err = os.MkdirAll(dest, 0755)
	if err != nil {
		return err
	}

	jobs := make(chan *zip.File)
	var wg sync.WaitGroup
	var firstFailure sync.Once
	var extractErr error

	for i := 0; i < maxWorkers; i++ {
		wg.Go(func() {
			for f := range jobs {
				if err := g.extractFile(f, dest); err != nil {
					firstFailure.Do(func() {
						extractErr = fmt.Errorf("extract %s: %w", f.Name, err)
					})
				}
			}
		})
	}

	for _, f := range r.File {
		jobs <- f
	}
	close(jobs)

	wg.Wait()

	return extractErr
}

func (g *GitService) extractFile(f *zip.File, dest string) error {
	fp := filepath.Join(dest, f.Name)

	if f.FileInfo().IsDir() {
		return os.MkdirAll(fp, f.Mode())
	}

	err := os.MkdirAll(filepath.Dir(fp), 0755)
	if err != nil {
		return err
	}

	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	out, err := os.OpenFile(fp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
	if err != nil {
		return err
	}
	_, err = io.Copy(out, rc)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return err
}
