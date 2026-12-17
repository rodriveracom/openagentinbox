package console

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"time"
)

const latestReleaseURL = "https://api.github.com/repos/rodriveracom/openagentinbox/releases/latest"

var releaseTag = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// latestRelease is discovery only. The tag is untrusted until a future helper
// independently verifies the signed release, asset and installation policy.
func latestRelease(ctx context.Context, client *http.Client) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestReleaseURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "openagentinbox-release-discovery")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errors.New("release discovery unavailable")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(b) > 65536 {
		return "", errors.New("invalid release response")
	}
	var release struct {
		Tag        string `json:"tag_name"`
		Draft      *bool  `json:"draft"`
		Prerelease *bool  `json:"prerelease"`
	}
	if json.Unmarshal(b, &release) != nil || release.Draft == nil || *release.Draft || release.Prerelease == nil || *release.Prerelease || len(release.Tag) > 64 || !releaseTag.MatchString(release.Tag) {
		return "", errors.New("invalid release response")
	}
	return release.Tag, nil
}

func discoveryClient() *http.Client {
	return &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (s *server) releaseDiscovery(_ http.ResponseWriter, r *http.Request) (any, error) {
	client := discoveryClient()
	tag, err := latestRelease(r.Context(), client)
	if err != nil {
		return nil, failure{503, "Release check unavailable"}
	}
	return object{"latest": tag}, nil
}

// startUpgrade remains fail-closed until the shared helper can authenticate the
// owner grant and durably bind the attempt to verified release metadata.
func (s *server) startUpgrade(_ http.ResponseWriter, _ *http.Request) (any, error) {
	return nil, failure{503, "Upgrade service unavailable"}
}
