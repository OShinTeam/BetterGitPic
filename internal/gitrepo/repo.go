package gitrepo

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Settings describes the target repository and how to reach it.
type Settings struct {
	Owner     string
	Repo      string
	Branch    string
	Path      string
	Token     string
	Method    string
	RemoteURL string
	Username  string

	RawTemplate   string
	ProxyPrefix   string
	HTTPProxy     string
	CommitMessage string
}

// Remote returns the git remote URL, deriving it from owner/repo when needed.
func (s Settings) Remote() string {
	if strings.TrimSpace(s.RemoteURL) != "" {
		return strings.TrimSpace(s.RemoteURL)
	}
	if s.Owner == "" || s.Repo == "" {
		return ""
	}
	return "https://github.com/" + s.Owner + "/" + s.Repo + ".git"
}

// File is one file to upload; Path is relative to the repository root.
type File struct {
	Path string
	Data []byte
}

// RemoteFile is an entry returned by List.
type RemoteFile struct {
	Path string
	Size int64
}

// Result reports where an uploaded file now lives.
type Result struct {
	Path string
	URL  string
}

// Client uploads to and reads from a git repository.
type Client struct {
	settings Settings
	http     *http.Client
}

// New creates a client with proxy-aware networking.
func New(s Settings) *Client {
	// Derive owner/repo from the remote URL so a single repository address is
	// enough for the GitHub API as well.
	if s.Owner == "" || s.Repo == "" {
		s.Owner, s.Repo = s.ownerRepo()
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if proxy := strings.TrimSpace(s.HTTPProxy); proxy != "" {
		if u, err := url.Parse(proxy); err == nil {
			transport.Proxy = http.ProxyURL(u)
		}
	}
	return &Client{
		settings: s,
		http:     &http.Client{Timeout: 90 * time.Second, Transport: transport},
	}
}

// Repository describes "owner/repo".
func (s Settings) Repository() string {
	if s.Owner == "" || s.Repo == "" {
		return ""
	}
	return s.Owner + "/" + s.Repo
}

func (c *Client) validate() error {
	if c.settings.Method == "git" {
		if c.settings.Remote() == "" {
			return fmt.Errorf("请先在设置中填写仓库地址")
		}
	} else if c.settings.Owner == "" || c.settings.Repo == "" {
		return fmt.Errorf("请先在设置中填写仓库 owner 和 repo")
	}
	if c.settings.Branch == "" {
		return fmt.Errorf("请先在设置中填写分支")
	}
	return nil
}

// Upload pushes files to the repository. Implementations batch where possible.
func (c *Client) Upload(ctx context.Context, files []File, progress func(done, total int)) ([]Result, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("没有可上传的文件")
	}
	if progress == nil {
		progress = func(int, int) {}
	}
	switch c.settings.Method {
	case "git":
		return c.uploadGit(ctx, files, progress)
	default:
		return c.uploadGitHub(ctx, files, progress)
	}
}

// List returns the files currently in the branch.
func (c *Client) List(ctx context.Context) ([]RemoteFile, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	// Reading a GitHub repository over HTTPS avoids cloning it just to show a
	// gallery, which is slow for image-heavy repositories.
	if c.settings.Method == "git" && !c.isGitHub() {
		return c.listGit(ctx)
	}
	return c.listGitHub(ctx)
}

// Download fetches one file's bytes.
func (c *Client) Download(ctx context.Context, path string) ([]byte, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	if c.settings.Method == "git" && !c.isGitHub() {
		return c.downloadGit(ctx, path)
	}
	return c.downloadGitHub(ctx, path)
}

func (c *Client) isGitHub() bool {
	return strings.Contains(strings.ToLower(c.settings.Remote()), "github.com")
}

// Test checks that the repository and credentials are usable.
func (c *Client) Test(ctx context.Context) error {
	if err := c.validate(); err != nil {
		return err
	}
	if c.settings.Method == "git" {
		return c.testGit(ctx)
	}
	return c.testGitHub(ctx)
}

// RawURL builds the direct repository URL for a file.
func (c *Client) RawURL(path string) string {
	tpl := strings.TrimSpace(c.settings.RawTemplate)
	if tpl == "" {
		tpl = "https://raw.githubusercontent.com/{owner}/{repo}/{branch}/{path}"
	}
	owner, repo := c.settings.ownerRepo()
	r := strings.NewReplacer(
		"{owner}", owner,
		"{repo}", repo,
		"{branch}", c.settings.Branch,
		"{path}", escapePath(strings.TrimPrefix(path, "/")),
	)
	return r.Replace(tpl)
}

// PublicURL prepends the reverse-proxy prefix to the raw file URL.
//
// The prefix is concatenated as-is, so custom domains and proxy services that
// expect the full upstream URL both work. Repositories with their own raw
// domain should leave the prefix empty or point it at that domain.
func (c *Client) PublicURL(path string) string {
	raw := c.RawURL(path)
	proxy := strings.TrimSpace(c.settings.ProxyPrefix)
	if proxy == "" {
		return raw
	}
	return strings.TrimRight(proxy, "/") + "/" + raw
}

// ImageURL returns the address gallery previews should load through the
// reverse proxy. It applies to GitHub API repositories only.
func (c *Client) ImageURL(path string) string {
	if c.settings.Method == "git" || strings.TrimSpace(c.settings.ProxyPrefix) == "" {
		return ""
	}
	return c.PublicURL(path)
}

// Fetch downloads one image, preferring the reverse proxy when configured.
func (c *Client) Fetch(ctx context.Context, path string) ([]byte, error) {
	if u := c.ImageURL(path); u != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err == nil {
			resp, err := c.http.Do(req)
			if err == nil {
				body, readErr := io.ReadAll(resp.Body)
				resp.Body.Close()
				if readErr == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
					return body, nil
				}
			}
		}
	}
	return c.Download(ctx, path)
}

// ownerRepo resolves the repository identity, deriving it from the remote URL
// when the explicit fields are empty.
func (s Settings) ownerRepo() (string, string) {
	if s.Owner != "" && s.Repo != "" {
		return s.Owner, s.Repo
	}
	remote := strings.TrimSuffix(strings.TrimSuffix(s.Remote(), "/"), ".git")
	for _, marker := range []string{"github.com/", "github.com:"} {
		if i := strings.Index(remote, marker); i >= 0 {
			parts := strings.Split(remote[i+len(marker):], "/")
			if len(parts) >= 2 {
				return parts[0], parts[1]
			}
		}
	}
	return s.Owner, s.Repo
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func replaceCount(message string, n int) string {
	return strings.ReplaceAll(message, "{count}", fmt.Sprint(n))
}
