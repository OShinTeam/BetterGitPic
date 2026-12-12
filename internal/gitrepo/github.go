package gitrepo

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

const githubAPI = "https://api.github.com"

func (c *Client) ghRequest(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, githubAPI+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "BetterGitPic")
	if c.settings.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.settings.Token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("请求 GitHub 失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg := resp.Status
		var apiErr struct {
			Message string `json:"message"`
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if json.Unmarshal(raw, &apiErr) == nil && apiErr.Message != "" {
			msg = apiErr.Message
		}
		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			msg += "（请检查 Token 是否有 repo/contents 写入权限）"
		}
		return fmt.Errorf("GitHub API %d: %s", resp.StatusCode, msg)
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

type ghRef struct {
	Object struct {
		SHA string `json:"sha"`
	} `json:"object"`
}

type ghCommit struct {
	SHA  string `json:"sha"`
	Tree struct {
		SHA string `json:"sha"`
	} `json:"tree"`
}

type ghBlob struct {
	SHA string `json:"sha"`
}

type ghTreeEntry struct {
	Path string `json:"path"`
	Type string `json:"type"`
	Size int64  `json:"size"`
	SHA  string `json:"sha"`
}

type ghTree struct {
	SHA       string        `json:"sha"`
	Tree      []ghTreeEntry `json:"tree"`
	Truncated bool          `json:"truncated"`
}

func (c *Client) uploadGitHub(ctx context.Context, files []File, progress func(done, total int)) ([]Result, error) {
	var ref ghRef
	if err := c.ghRequest(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/%s/git/ref/heads/%s", c.settings.Owner, c.settings.Repo, c.settings.Branch), nil, &ref); err != nil {
		return nil, fmt.Errorf("读取分支失败（仓库为空或分支不存在）: %w", err)
	}
	var commit ghCommit
	if err := c.ghRequest(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/%s/git/commits/%s", c.settings.Owner, c.settings.Repo, ref.Object.SHA), nil, &commit); err != nil {
		return nil, err
	}

	shas := make([]string, len(files))
	errs := make([]error, len(files))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	for i, f := range files {
		wg.Add(1)
		go func(i int, f File) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			var blob ghBlob
			err := c.ghRequest(ctx, http.MethodPost,
				fmt.Sprintf("/repos/%s/%s/git/blobs", c.settings.Owner, c.settings.Repo),
				map[string]any{"content": base64.StdEncoding.EncodeToString(f.Data), "encoding": "base64"},
				&blob)
			if err != nil {
				errs[i] = err
				return
			}
			shas[i] = blob.SHA
			mu.Lock()
			done++
			progress(done, len(files))
			mu.Unlock()
		}(i, f)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}

	entries := make([]map[string]string, 0, len(files))
	for i, f := range files {
		entries = append(entries, map[string]string{
			"path": f.Path, "mode": "100644", "type": "blob", "sha": shas[i],
		})
	}
	var tree ghTree
	if err := c.ghRequest(ctx, http.MethodPost,
		fmt.Sprintf("/repos/%s/%s/git/trees", c.settings.Owner, c.settings.Repo),
		map[string]any{"base_tree": commit.Tree.SHA, "tree": entries}, &tree); err != nil {
		return nil, fmt.Errorf("创建目录树失败: %w", err)
	}

	message := replaceCount(c.settings.CommitMessage, len(files))
	if strings.TrimSpace(message) == "" {
		message = fmt.Sprintf("chore: upload %d image(s)", len(files))
	}
	var newCommit ghCommit
	if err := c.ghRequest(ctx, http.MethodPost,
		fmt.Sprintf("/repos/%s/%s/git/commits", c.settings.Owner, c.settings.Repo),
		map[string]any{"message": message, "tree": tree.SHA, "parents": []string{ref.Object.SHA}}, &newCommit); err != nil {
		return nil, fmt.Errorf("创建提交失败: %w", err)
	}
	if err := c.ghRequest(ctx, http.MethodPatch,
		fmt.Sprintf("/repos/%s/%s/git/refs/heads/%s", c.settings.Owner, c.settings.Repo, c.settings.Branch),
		map[string]any{"sha": newCommit.SHA, "force": false}, nil); err != nil {
		return nil, fmt.Errorf("更新分支失败: %w", err)
	}

	results := make([]Result, len(files))
	for i, f := range files {
		results[i] = Result{Path: f.Path, URL: c.PublicURL(f.Path)}
	}
	return results, nil
}

func (c *Client) listGitHub(ctx context.Context) ([]RemoteFile, error) {
	var tree ghTree
	path := fmt.Sprintf("/repos/%s/%s/git/trees/%s?recursive=1", c.settings.Owner, c.settings.Repo, c.settings.Branch)
	if err := c.ghRequest(ctx, http.MethodGet, path, nil, &tree); err != nil {
		return nil, err
	}
	files := make([]RemoteFile, 0, len(tree.Tree))
	for _, e := range tree.Tree {
		if e.Type == "blob" {
			files = append(files, RemoteFile{Path: e.Path, Size: e.Size})
		}
	}
	return files, nil
}

func (c *Client) downloadGitHub(ctx context.Context, path string) ([]byte, error) {
	// Prefer the raw CDN: it has no API rate limit and is faster for images.
	if data, err := c.ghRaw(ctx, c.RawURL(path)); err == nil {
		return data, nil
	}
	u := fmt.Sprintf("%s/repos/%s/%s/contents/%s?ref=%s",
		githubAPI, c.settings.Owner, c.settings.Repo, escapePath(strings.TrimPrefix(path, "/")), url.QueryEscape(c.settings.Branch))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github.raw")
	req.Header.Set("User-Agent", "BetterGitPic")
	if c.settings.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.settings.Token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
		return nil, fmt.Errorf("下载文件失败 (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return io.ReadAll(resp.Body)
}

func (c *Client) ghRaw(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "BetterGitPic")
	if c.settings.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.settings.Token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("raw 下载失败 (%d)", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func (c *Client) testGitHub(ctx context.Context) error {
	var info struct {
		FullName    string `json:"full_name"`
		Default     string `json:"default_branch"`
		Permissions struct {
			Push *bool `json:"push"`
		} `json:"permissions"`
	}
	if err := c.ghRequest(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/%s", c.settings.Owner, c.settings.Repo), nil, &info); err != nil {
		return err
	}
	if c.settings.Token != "" && info.Permissions.Push != nil && !*info.Permissions.Push {
		return fmt.Errorf("已连接 %s，但 Token 没有写入权限", info.FullName)
	}
	return nil
}
