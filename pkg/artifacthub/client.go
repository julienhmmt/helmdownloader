// Package artifacthub is a minimal client for the ArtifactHub API, used to
// search Helm charts and list their available versions.
package artifacthub

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/julienhmmt/helmdownloader/pkg/log"
	"github.com/julienhmmt/helmdownloader/pkg/sanitize"
)

const helmKind = "0"

// maxArtifactHubBody caps the size of an ArtifactHub response body before
// decoding, so a runaway or compromised hub response cannot exhaust memory.
// 16 MiB is well above any real search/versions payload.
const maxArtifactHubBody = 16 << 20

// Package is a single Helm chart entry returned by a search.
type Package struct {
	Name                    string
	RepoName                string
	RepoDisplayName         string
	RepoURL                 string
	Version                 string
	AppVersion              string
	Description             string
	Stars                   int
	Official                bool
	Deprecated              bool
	Author                  string // repository.user_alias — the user who owns the repo
	Organization            string // repository.organization_name — the publishing org/company
	OrganizationDisplayName string // repository.organization_display_name
	LastUpdated             int64  // package ts — last publish/update timestamp
}

// IsOCI reports whether the chart is hosted in an OCI registry.
func (p Package) IsOCI() bool {
	return strings.HasPrefix(p.RepoURL, "oci://")
}

// Version is one published revision of a chart.
type Version struct {
	Version    string
	AppVersion string
	Prerelease bool
	Timestamp  int64
}

// Client talks to the ArtifactHub HTTP API.
type Client struct {
	baseURL string
	http    *http.Client
	logger  *log.Logger
}

// New returns a Client targeting baseURL (e.g. "https://artifacthub.io").
// When proxy is non-empty it is used as the HTTP(S) proxy for all requests
// (same config path as helm and registry pulls).
func New(baseURL, proxy string, logger *log.Logger) (*Client, error) {
	httpClient := &http.Client{Timeout: 30 * time.Second}
	if proxy != "" {
		u, err := url.Parse(proxy)
		if err != nil {
			return nil, fmt.Errorf("parse proxy URL %q: %w", proxy, err)
		}
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.Proxy = http.ProxyURL(u)
		httpClient.Transport = tr
	}
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    httpClient,
		logger:  logger,
	}, nil
}

// Search returns Helm charts matching query, capped at limit results.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]Package, error) {
	c.logger.Infof("searching ArtifactHub for %q (limit %d)", query, limit)
	q := url.Values{}
	q.Set("kind", helmKind)
	q.Set("ts_query_web", query)
	q.Set("limit", fmt.Sprintf("%d", limit))
	q.Set("facets", "false")
	endpoint := fmt.Sprintf("%s/api/v1/packages/search?%s", c.baseURL, q.Encode())
	c.logger.Debugf("GET %s", endpoint)
	var payload searchResponse
	if err := c.getJSON(ctx, endpoint, &payload); err != nil {
		return nil, err
	}
	packages := make([]Package, 0, len(payload.Packages))
	for _, raw := range payload.Packages {
		packages = append(packages, raw.toPackage())
	}
	c.logger.Infof("found %d packages", len(packages))
	return packages, nil
}

// Versions returns every published version of the chart identified by
// repoName/name, newest first.
func (c *Client) Versions(ctx context.Context, repoName, name string) ([]Version, error) {
	_, versions, err := c.Detail(ctx, repoName, name)
	return versions, err
}

// Detail fetches the chart identified by repoName/name and returns its Package
// (including the repository URL needed to pull it) together with every published
// version. Package.Version is the latest published version. It powers headless
// resolution where a chart is named but not searched for interactively.
func (c *Client) Detail(ctx context.Context, repoName, name string) (Package, []Version, error) {
	c.logger.Infof("fetching detail for %s/%s", repoName, name)
	endpoint := fmt.Sprintf("%s/api/v1/packages/helm/%s/%s",
		c.baseURL, url.PathEscape(repoName), url.PathEscape(name))
	c.logger.Debugf("GET %s", endpoint)
	var payload detailResponse
	if err := c.getJSON(ctx, endpoint, &payload); err != nil {
		return Package{}, nil, err
	}
	versions := make([]Version, 0, len(payload.AvailableVersions))
	for _, raw := range payload.AvailableVersions {
		versions = append(versions, raw.toVersion())
	}
	c.logger.Infof("found %d versions", len(versions))
	return payload.toPackage(), versions, nil
}

// getJSON performs a GET request and decodes the JSON body into out.
func (c *Client) getJSON(ctx context.Context, endpoint string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("artifacthub: unexpected status %d for %s", resp.StatusCode, endpoint)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxArtifactHubBody)).Decode(out)
}

type searchResponse struct {
	Packages []rawPackage `json:"packages"`
}

type rawRepository struct {
	Name                    string `json:"name"`
	DisplayName             string `json:"display_name"`
	URL                     string `json:"url"`
	Official                bool   `json:"official"`
	UserAlias               string `json:"user_alias"`
	OrganizationName        string `json:"organization_name"`
	OrganizationDisplayName string `json:"organization_display_name"`
}

type rawPackage struct {
	Name        string        `json:"name"`
	Version     string        `json:"version"`
	AppVersion  string        `json:"app_version"`
	Description string        `json:"description"`
	Stars       int           `json:"stars"`
	Deprecated  bool          `json:"deprecated"`
	Timestamp   int64         `json:"ts"`
	Repository  rawRepository `json:"repository"`
}

func (r rawPackage) toPackage() Package {
	return Package{
		Name:                    sanitize.Line(r.Name),
		RepoName:                sanitize.Line(r.Repository.Name),
		RepoDisplayName:         sanitize.Line(r.Repository.DisplayName),
		RepoURL:                 sanitize.Line(r.Repository.URL),
		Version:                 sanitize.Line(r.Version),
		AppVersion:              sanitize.Line(r.AppVersion),
		Description:             sanitize.Line(r.Description),
		Stars:                   r.Stars,
		Official:                r.Repository.Official,
		Deprecated:              r.Deprecated,
		Author:                  sanitize.Line(r.Repository.UserAlias),
		Organization:            sanitize.Line(r.Repository.OrganizationName),
		OrganizationDisplayName: sanitize.Line(r.Repository.OrganizationDisplayName),
		LastUpdated:             r.Timestamp,
	}
}

type detailResponse struct {
	rawPackage
	AvailableVersions []rawVersion `json:"available_versions"`
}

type rawVersion struct {
	Version    string `json:"version"`
	AppVersion string `json:"app_version"`
	Prerelease bool   `json:"prerelease"`
	Timestamp  int64  `json:"ts"`
}

func (r rawVersion) toVersion() Version {
	r.Version = sanitize.Line(r.Version)
	r.AppVersion = sanitize.Line(r.AppVersion)
	return Version(r)
}
